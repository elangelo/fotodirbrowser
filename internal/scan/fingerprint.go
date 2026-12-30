package scan

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
)

const chunk = 64 << 10 // 64 KiB

// Fingerprint hashes the first and last 64 KiB of something size bytes long.
// Files of 128 KiB or less are hashed whole.
func Fingerprint(r io.ReaderAt, size int64) (string, error) {
	parts := []*io.SectionReader{io.NewSectionReader(r, 0, size)}
	if size > 2*chunk {
		parts = []*io.SectionReader{
			io.NewSectionReader(r, 0, chunk),
			io.NewSectionReader(r, size-chunk, chunk),
		}
	}
	h := sha256.New()
	for _, p := range parts {
		if _, err := io.Copy(h, p); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
