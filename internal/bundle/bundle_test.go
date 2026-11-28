package bundle

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileHashes(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "tsa"), 0o755)
	os.WriteFile(filepath.Join(dir, "preuve.csv"), []byte("abc"), 0o644)
	os.WriteFile(filepath.Join(dir, "tsa", "open-1.tsr"), []byte("tok"), 0o644)
	os.WriteFile(filepath.Join(dir, "msn-verify-x.pdf"), []byte("own output, skipped"), 0o644)
	b := &Bundle{FS: os.DirFS(dir), Dir: dir}
	files, err := b.FileHashes()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Name != "preuve.csv" || files[1].Name != "tsa/open-1.tsr" {
		t.Fatalf("files %+v", files)
	}
	if files[0].SHA256 != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" || files[0].Size != 3 {
		t.Fatalf("sha256(abc) = %s", files[0].SHA256)
	}
}
