// Package hashx is the single home for the sha256 hex helpers that used to
// exist as seven byte-for-byte copies across bundle/conflict/session/export/
// cas/skillpipe (audit 07 B1). It deliberately contains exactly two
// functions; it must not grow into a util package.
package hashx

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// Hex returns the hex sha256 of b.
func Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// File returns the hex sha256 and size of the file at path (streamed; no
// full-file buffering).
func File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
