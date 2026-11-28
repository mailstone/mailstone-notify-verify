package fsx

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNameExistsReadAndHashOnAFolderAndAnArchive(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "tsa"), 0o755)
	os.WriteFile(filepath.Join(dir, "tsa", "open-1.tsr"), []byte("tok"), 0o644)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("tsa/open-1.tsr")
	w.Write([]byte("tok"))
	zw.Close()
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tsa/open-1.tsr", `tsa\open-1.tsr`, "./tsa/open-1.tsr", "/tsa/open-1.tsr"} {
		if Name(name) != "tsa/open-1.tsr" {
			t.Fatalf("Name(%q) = %q", name, Name(name))
		}
	}
	for _, fsys := range []fs.FS{os.DirFS(dir), zr} {
		if !Exists(fsys, `tsa\open-1.tsr`) || !Exists(fsys, "./tsa/open-1.tsr") || Exists(fsys, "tsa/none.tsr") {
			t.Fatal("Exists")
		}
		d, err := ReadFile(fsys, "tsa/open-1.tsr")
		if err != nil || string(d) != "tok" {
			t.Fatalf("ReadFile: %v %q", err, d)
		}
		sha, n, err := HashFile(fsys, "tsa/open-1.tsr")
		if err != nil || n != 3 || sha != "1a7674eb4ee78df7e1ac439a93c3fa8e3c945784d4dec9fd8e3011738b2f1d62" {
			t.Fatalf("HashFile: %v %d %s", err, n, sha)
		}
		if _, err := ReadFile(fsys, "../evil"); err == nil {
			t.Fatal("a name that escapes the root must be refused")
		}
	}
}

func TestReadFileRefusesAboveTheCap(t *testing.T) {
	saved := MaxBytes
	MaxBytes = 8
	defer func() { MaxBytes = saved }()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "big"), bytes.Repeat([]byte("x"), 9), 0o644)
	os.WriteFile(filepath.Join(dir, "small"), bytes.Repeat([]byte("x"), 8), 0o644)
	if _, err := ReadFile(os.DirFS(dir), "big"); err == nil || !strings.Contains(err.Error(), "plafond") {
		t.Fatalf("expected the cap, got %v", err)
	}
	if d, err := ReadFile(os.DirFS(dir), "small"); err != nil || len(d) != 8 {
		t.Fatalf("under the cap: %v", err)
	}
}
