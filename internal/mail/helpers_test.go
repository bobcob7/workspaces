package mail

import "crypto/rand"

// cryptoReader reads from crypto/rand.
type cryptoReader struct{}

func (cryptoReader) Read(p []byte) (int, error) { return rand.Read(p) }
