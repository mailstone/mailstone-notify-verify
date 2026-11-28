package verify

import (
	"io"
	"os"
)

// isZip looks at the signature of the file (a local file header, or the end
// record of an empty archive). The archive is then read in place through
// archive/zip: nothing is written on disk.
func isZip(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var sig [4]byte
	if _, err := io.ReadFull(f, sig[:]); err != nil {
		return false
	}
	return sig == [4]byte{'P', 'K', 3, 4} || sig == [4]byte{'P', 'K', 5, 6}
}
