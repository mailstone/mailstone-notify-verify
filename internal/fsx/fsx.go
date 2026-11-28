// Package fsx reads a deliverable through fs.FS, whether it is a folder or
// the zip archive itself read in place: whole reads are capped, hashes are
// streamed, and the names the bundle states are turned into fs names.
package fsx

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
)

// MaxBytes caps a file read whole into memory (a token, a record, the
// report, a message, an attachment): an archive that announces more for one
// of them is refused rather than loaded. The proof and result files are
// streamed and never fall under it.
var MaxBytes int64 = 256 << 20

// Name turns a path as the bundle states it (tsa/open-1.tsr, possibly with
// backslashes or a leading ./) into the name fs.FS expects.
func Name(p string) string {
	p = path.Clean(strings.ReplaceAll(p, "\\", "/"))
	return strings.TrimPrefix(p, "/")
}

// Exists reports whether fsys holds name.
func Exists(fsys fs.FS, name string) bool {
	_, err := fs.Stat(fsys, Name(name))
	return err == nil
}

// ReadFile reads name whole, under MaxBytes.
func ReadFile(fsys fs.FS, name string) ([]byte, error) {
	name = Name(name)
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > MaxBytes {
		return nil, fmt.Errorf("%s: %d octets annoncés, au-delà du plafond de %d octets d'un fichier lu en entier", name, info.Size(), MaxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if int64(len(data)) > MaxBytes {
		return nil, fmt.Errorf("%s: plus long que le plafond de %d octets d'un fichier lu en entier", name, MaxBytes)
	}
	return data, nil
}

// HashFile streams name through SHA-256 and returns the hash and the size.
func HashFile(fsys fs.FS, name string) (sha string, size int64, err error) {
	f, err := fsys.Open(Name(name))
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, fmt.Errorf("%s: %w", name, err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
