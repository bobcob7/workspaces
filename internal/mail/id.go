package mail

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"time"
)

// crockford is Crockford's base32 alphabet: no I, L, O or U.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// idChars is the number of base32 characters after the "m-" prefix.
const idChars = 26

// NewID returns a message id: "m-" and 26 Crockford base32 characters
// holding 48 bits of milliseconds then 80 random bits read from rnd. Ids sort
// by time as strings. It fails when now does not fit 48 bits of milliseconds
// since the epoch, or when rnd gives fewer than 10 bytes.
func NewID(now time.Time, rnd io.Reader) (string, error) {
	ms := now.UnixMilli()
	if ms < 0 || ms >= 1<<48 {
		return "", fmt.Errorf("making a message id: time %s does not fit 48 bits of milliseconds", now.UTC().Format(time.RFC3339))
	}
	var raw [16]byte
	var be [8]byte
	binary.BigEndian.PutUint64(be[:], uint64(ms))
	copy(raw[:6], be[2:])
	if _, err := io.ReadFull(rnd, raw[6:]); err != nil {
		return "", fmt.Errorf("reading random bytes for a message id: %w", err)
	}
	// 128 bits, left-padded with two zero bits to 130, in 26 groups of 5.
	out := make([]byte, idChars)
	var acc uint16
	bits := 0
	pos := idChars - 1
	for i := len(raw) - 1; i >= 0; i-- {
		acc |= uint16(raw[i]) << bits
		bits += 8
		for bits >= 5 {
			out[pos] = crockford[acc&0x1f]
			pos--
			acc >>= 5
			bits -= 5
		}
	}
	if bits > 0 {
		out[pos] = crockford[acc&0x1f]
	}
	return "m-" + string(out), nil
}

// UUIDFor returns the RFC 9562 version 8 uuid derived from id: the first 16
// bytes of its SHA-256, with the version and variant bits set. It is the
// "uuid" of a stream-json line, so Claude Code's replay echo names the
// message.
func UUIDFor(id string) string {
	sum := sha256.Sum256([]byte(id))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x80
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
