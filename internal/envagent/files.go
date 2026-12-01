// Package envagent is the environment agent's side of ADR 0075: the files
// that hold its enrollment, the enrollment client and the status that
// ws env agent status prints.
package envagent

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/bobcob7/workspaces/internal/atomicfile"
	"github.com/bobcob7/workspaces/internal/envproto"
	"github.com/bobcob7/workspaces/internal/lockfile"
	"github.com/bobcob7/workspaces/internal/privfile"
)

// Files on disk, in the agent's environment directory.
const (
	agentFileName = "agent.toml"
	keyFileName   = "key.pem"
	certFileName  = "cert.pem"
	rootsFileName = "ca.pem"
	agentVersion  = 1
	dirMode       = 0o700
	fileMode      = 0o600
	newSuffix     = ".new"
	certLockName  = "cert.lock"
	certLockWait  = 30 * time.Second
	certLockPoll  = 10 * time.Millisecond
)

var (
	// ErrNotEnrolled is returned when this machine has no agent identity.
	ErrNotEnrolled = errors.New("this machine isn't enrolled; run ws env agent enroll <code>")
	// ErrAlreadyEnrolled is returned when enrollment finds an identity already.
	ErrAlreadyEnrolled = errors.New("this machine is already enrolled; run ws env agent unenroll first")
	// ErrPinMismatch is returned when the server's CA doesn't match the code's fingerprint.
	ErrPinMismatch = errors.New("the server's CA doesn't match the code's fingerprint; nothing was sent")
	// ErrEnrollmentUsed is returned when the code was already used.
	ErrEnrollmentUsed = errors.New("that code was already used")
	// ErrEnrollmentFailed is returned when the server refuses the enrollment or answers wrongly.
	ErrEnrollmentFailed = errors.New("enrollment failed")
	// errKeyMismatch is returned when key.pem and cert.pem are not a pair, as after an interrupted renewal.
	errKeyMismatch = errors.New("key.pem doesn't match cert.pem; unenroll and enroll again")
)

// Identity is an enrolled agent.
type Identity struct {
	ID, Name, Broker, ServerName string
	EnrolledAt                   time.Time
	Key                          *ecdsa.PrivateKey
	Cert                         *x509.Certificate
	Roots                        []*x509.Certificate
}

// TLSConfig is the client TLS configuration for the broker: the agent's
// certificate, and the roots that verify the broker's.
func (id *Identity) TLSConfig() *tls.Config {
	pool := x509.NewCertPool()
	for _, root := range id.Roots {
		pool.AddCert(root)
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{{Certificate: [][]byte{id.Cert.Raw}, PrivateKey: id.Key, Leaf: id.Cert}},
		RootCAs:      pool,
		ServerName:   id.ServerName,
	}
}

// Fingerprints lists the roots' fingerprints, current first, for the hello.
func (id *Identity) Fingerprints() []string {
	fingerprints := make([]string, 0, len(id.Roots))
	for _, root := range id.Roots {
		fingerprints = append(fingerprints, envproto.Fingerprint(root))
	}
	return fingerprints
}

// Files is the agent's environment directory (CONFIG_DIR/environment).
type Files struct {
	dir string
	// rename replaces os.Rename in tests that simulate a crash between renames.
	rename func(from, to string) error
	// writeFile replaces writeFileAtomic in SaveCertificate in tests that fail
	// or pause a write.
	writeFile func(path string, data []byte) error
}

// NewFiles returns the files kept in dir.
func NewFiles(dir string) *Files {
	return &Files{dir: dir}
}

// agentFile is agent.toml.
type agentFile struct {
	Version    int    `toml:"version"`
	ID         string `toml:"id"`
	Name       string `toml:"name"`
	Broker     string `toml:"broker"`
	ServerName string `toml:"server_name"`
	EnrolledAt string `toml:"enrolled_at"`
}

// Load reads the enrolled identity. ErrNotEnrolled when agent.toml is missing.
func (f *Files) Load() (Identity, error) {
	id, err := f.loadAgentFile()
	if err != nil {
		return Identity{}, err
	}
	unlock, err := f.lockCertificate()
	if err != nil {
		return Identity{}, err
	}
	defer unlock()
	if err = f.recoverCertificate(); err != nil {
		return Identity{}, fmt.Errorf("recovering an interrupted certificate renewal: %w", err)
	}
	key, err := readKey(f.path(keyFileName))
	if err != nil {
		return Identity{}, err
	}
	cert, err := readCert(f.path(certFileName))
	if err != nil {
		return Identity{}, err
	}
	if !key.PublicKey.Equal(cert.PublicKey) {
		return Identity{}, errKeyMismatch
	}
	roots, err := f.loadRoots()
	if err != nil {
		return Identity{}, err
	}
	id.Key, id.Cert, id.Roots = key, cert, roots
	return id, nil
}

// loadAgentFile reads agent.toml's fields.
func (f *Files) loadAgentFile() (Identity, error) {
	data, err := os.ReadFile(f.path(agentFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return Identity{}, ErrNotEnrolled
	}
	if err != nil {
		return Identity{}, fmt.Errorf("reading %s: %w", agentFileName, err)
	}
	var file agentFile
	meta, err := toml.Decode(string(data), &file)
	if err != nil {
		return Identity{}, fmt.Errorf("parsing %s: %w", agentFileName, err)
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return Identity{}, fmt.Errorf("parsing %s: unknown key %s", agentFileName, undecoded[0])
	}
	if file.Version != agentVersion {
		return Identity{}, fmt.Errorf("parsing %s: version %d isn't %d", agentFileName, file.Version, agentVersion)
	}
	enrolledAt, err := time.Parse(time.RFC3339, file.EnrolledAt)
	if err != nil {
		return Identity{}, fmt.Errorf("parsing %s: enrolled_at: %w", agentFileName, err)
	}
	return Identity{ID: file.ID, Name: file.Name, Broker: file.Broker, ServerName: file.ServerName, EnrolledAt: enrolledAt}, nil
}

// loadRoots reads ca.pem.
func (f *Files) loadRoots() ([]*x509.Certificate, error) {
	data, err := os.ReadFile(f.path(rootsFileName))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", rootsFileName, err)
	}
	roots, err := parseRoots(data)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", rootsFileName, err)
	}
	return roots, nil
}

// Save writes every file of id. agent.toml goes last, so an interrupted
// save doesn't look enrolled.
func (f *Files) Save(id *Identity) error {
	if err := os.MkdirAll(f.dir, dirMode); err != nil {
		return fmt.Errorf("creating %s: %w", f.dir, err)
	}
	if err := os.Chmod(f.dir, dirMode); err != nil { //nolint:gosec // G302: the agent directory is 0700 by design (ADR 0075).
		return fmt.Errorf("setting the mode of %s: %w", f.dir, err)
	}
	if err := privfile.RestrictDir(f.dir); err != nil {
		return fmt.Errorf("protecting %s: %w", f.dir, err)
	}
	if err := f.SaveCertificate(id.Key, id.Cert); err != nil {
		return err
	}
	if err := f.SaveRoots(id.Roots); err != nil {
		return err
	}
	return f.saveAgentFile(id)
}

// saveAgentFile writes agent.toml.
func (f *Files) saveAgentFile(id *Identity) error {
	file := agentFile{
		Version:    agentVersion,
		ID:         id.ID,
		Name:       id.Name,
		Broker:     id.Broker,
		ServerName: id.ServerName,
		EnrolledAt: id.EnrolledAt.UTC().Format(time.RFC3339),
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(file); err != nil {
		return fmt.Errorf("encoding %s: %w", agentFileName, err)
	}
	return writeFileAtomic(f.path(agentFileName), buf.Bytes())
}

// SaveCertificate replaces key.pem and cert.pem. Both are written as *.new
// first, then key.pem and cert.pem are renamed into place, cert last. It holds
// the certificate lock, so a Load in this or another process waits for it
// rather than recovering the *.new files of a save in progress.
//
// After any error the directory holds either the old pair or a *.new pair
// that Load finishes or rolls back: a failed write removes the *.new files
// and keeps the old pair, a failed rename leaves the *.new pair.
func (f *Files) SaveCertificate(key *ecdsa.PrivateKey, cert *x509.Certificate) error {
	keyPEM, err := encodeKey(key)
	if err != nil {
		return err
	}
	unlock, err := f.lockCertificate()
	if err != nil {
		return err
	}
	defer unlock()
	write := f.writeFile
	if write == nil {
		write = writeFileAtomic
	}
	keyNew, certNew := f.path(keyFileName+newSuffix), f.path(certFileName+newSuffix)
	if err := write(keyNew, keyPEM); err != nil {
		return errors.Join(err, removeIfExists(keyNew), removeIfExists(certNew))
	}
	if err := write(certNew, encodeCert(cert)); err != nil {
		// The old pair is still in place; the new key alone is debris.
		return errors.Join(err, removeIfExists(keyNew), removeIfExists(certNew))
	}
	return f.commitCertificate()
}

// lockCertificate takes the lock that serializes SaveCertificate and the
// certificate half of Load, across goroutines and processes.
func (f *Files) lockCertificate() (func(), error) {
	path := f.path(certLockName)
	deadline := time.Now().Add(certLockWait)
	for {
		unlock, ok, err := lockfile.TryExclusive(path)
		if err != nil {
			return nil, fmt.Errorf("locking the certificate files: %w", err)
		}
		if ok {
			return unlock, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("locking the certificate files: %s is held by another process", path)
		}
		time.Sleep(certLockPoll)
	}
}

// commitCertificate renames the *.new files that exist over key.pem and
// cert.pem, key first, and syncs the directory.
func (f *Files) commitCertificate() error {
	rename := f.rename
	if rename == nil {
		rename = os.Rename
	}
	for _, name := range [...]string{keyFileName, certFileName} {
		err := rename(f.path(name+newSuffix), f.path(name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("renaming %s into place: %w", name+newSuffix, err)
		}
	}
	_ = atomicfile.SyncDir(f.dir) // the renames took effect; a failed sync is not a failure.
	return nil
}

// recoverCertificate finishes or rolls back an interrupted SaveCertificate.
// A cert.new that pairs with the key it goes with (key.new, or key.pem when
// that was already renamed) is finished; one that doesn't is removed with its
// key.new. A key.new alone is left: it may be a save in progress, the old
// pair is intact, and the next save or Remove replaces it.
func (f *Files) recoverCertificate() error {
	keyNew, certNew := f.path(keyFileName+newSuffix), f.path(certFileName+newSuffix)
	if _, err := os.Stat(certNew); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	keyPath := keyNew
	if _, err := os.Stat(keyNew); errors.Is(err, fs.ErrNotExist) {
		keyPath = f.path(keyFileName)
	}
	if f.pairs(keyPath, certNew) {
		return f.commitCertificate()
	}
	return errors.Join(removeIfExists(keyNew), removeIfExists(certNew))
}

// pairs reports whether the key and certificate files parse and match.
func (*Files) pairs(keyPath, certPath string) bool {
	key, err := readKey(keyPath)
	if err != nil {
		return false
	}
	cert, err := readCert(certPath)
	if err != nil {
		return false
	}
	return key.PublicKey.Equal(cert.PublicKey)
}

func removeIfExists(path string) error {
	err := os.Remove(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing %s: %w", path, err)
	}
	return nil
}

// SaveRoots replaces ca.pem with roots, which must be one or two CA certificates.
func (f *Files) SaveRoots(roots []*x509.Certificate) error {
	if err := checkRootCount(len(roots)); err != nil {
		return err
	}
	var data []byte
	for _, root := range roots {
		data = append(data, encodeCert(root)...)
	}
	return writeFileAtomic(f.path(rootsFileName), data)
}

// Remove deletes every enrolled file that exists, even when some don't
// parse, and returns the identity they held. ErrNotEnrolled when none of
// them exist. Stray files without agent.toml are deleted and yield an
// empty Identity with no error.
func (f *Files) Remove() (Identity, error) {
	id, loadErr := f.Load()
	removed, err := f.removeFiles()
	if err != nil {
		return Identity{}, err
	}
	if !removed {
		return Identity{}, ErrNotEnrolled
	}
	if loadErr != nil && !errors.Is(loadErr, ErrNotEnrolled) {
		return Identity{}, fmt.Errorf("removed the enrolled files, but the identity they held was unreadable: %w", loadErr)
	}
	return id, nil
}

// removeFiles deletes each enrolled file that exists and reports whether any did.
func (f *Files) removeFiles() (bool, error) {
	names := [...]string{agentFileName, keyFileName, certFileName, rootsFileName, keyFileName + newSuffix, certFileName + newSuffix}
	removed := false
	for _, name := range names {
		err := os.Remove(f.path(name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return removed, fmt.Errorf("removing %s: %w", name, err)
		}
		removed = true
	}
	return removed, nil
}

// path is the file name inside the agent directory.
func (f *Files) path(name string) string {
	return filepath.Join(f.dir, name)
}

// parseRoots decodes one or two PEM CERTIFICATE blocks, each a CA certificate.
func parseRoots(data []byte) ([]*x509.Certificate, error) {
	var roots []*x509.Certificate
	for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
		if block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("a %s block isn't a certificate", block.Type)
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parsing a root: %w", err)
		}
		if !cert.IsCA {
			return nil, errors.New("a root isn't a CA certificate")
		}
		roots = append(roots, cert)
	}
	if err := checkRootCount(len(roots)); err != nil {
		return nil, err
	}
	return roots, nil
}

// checkRootCount allows one root (no rotation) or two (during one).
func checkRootCount(n int) error {
	if n < 1 || n > 2 {
		return fmt.Errorf("need 1 or 2 roots, got %d", n)
	}
	return nil
}

// readCert reads the single certificate in path.
func readCert(path string) (*x509.Certificate, error) {
	der, err := readPEM(path, "CERTIFICATE")
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("parsing certificate %s: %w", path, err)
	}
	return cert, nil
}

// readKey reads the PKCS#8 ECDSA private key in path.
func readKey(path string) (*ecdsa.PrivateKey, error) {
	der, err := readPEM(path, "PRIVATE KEY")
	if err != nil {
		return nil, err
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, fmt.Errorf("parsing private key %s: %w", path, err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("private key %s isn't ECDSA", path)
	}
	return key, nil
}

// readPEM returns the DER of the first PEM block in path, which must be of type blockType.
func readPEM(path, blockType string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != blockType {
		return nil, fmt.Errorf("reading %s: no %s block", path, blockType)
	}
	return block.Bytes, nil
}

// encodeCert is cert as a PEM CERTIFICATE block.
func encodeCert(cert *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
}

// encodeKey is key as a PEM PRIVATE KEY block (PKCS#8).
func encodeKey(key *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("marshaling private key: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

// writeFileAtomic writes data to a temp file in path's directory, syncs it,
// renames it into place and syncs the directory, so a reader sees the old or
// the new file.
func writeFileAtomic(path string, data []byte) error {
	if err := atomicfile.Write(path, data, fileMode); err != nil {
		return err
	}
	if err := privfile.RestrictFile(path); err != nil {
		return fmt.Errorf("protecting %s: %w", path, err)
	}
	return nil
}
