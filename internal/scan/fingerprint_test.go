package scan

import (
	"bytes"
	"testing"
)

func fpOf(t *testing.T, b []byte) string {
	t.Helper()
	s, err := Fingerprint(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFingerprint(t *testing.T) {
	big := bytes.Repeat([]byte("abcdefgh"), 1<<17) // 1 MiB
	small := []byte("tiny file")
	mod := func(b []byte, i int) []byte { c := bytes.Clone(b); c[i] ^= 0xff; return c }

	tests := []struct {
		name string
		a, b []byte
		same bool
	}{
		{"same content", big, bytes.Clone(big), true},
		{"last byte changed", big, mod(big, len(big)-1), false},
		{"first byte changed", big, mod(big, 0), false},
		{"middle byte changed", big, mod(big, len(big)/2), true},
		{"small file whole", small, mod(small, 4), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := fpOf(t, tc.a) == fpOf(t, tc.b); got != tc.same {
				t.Fatalf("same = %v, want %v", got, tc.same)
			}
		})
	}
}
