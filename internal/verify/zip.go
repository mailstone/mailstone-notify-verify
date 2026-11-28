package verify

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// isZip looks at the signature of the file (a local file header, or the end
// record of an empty archive).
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

// extractZip unpacks the archive into a folder named after it, in WorkDir or
// next to the archive, and returns that folder. It refuses an entry that
// would land outside the folder, a symbolic link, an archive whose announced
// size exceeds the cap, and an entry whose content exceeds its announced
// size.
func extractZip(ctx context.Context, path string, opts OpenOptions) (string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	defer zr.Close()
	parent := opts.WorkDir
	if parent == "" {
		parent = filepath.Dir(path)
	}
	dir := filepath.Join(parent, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return "", fmt.Errorf("%s existe déjà et n'est pas vide : donnez ce dossier à la place de l'archive, ou supprimez-le", dir)
	}
	max := opts.MaxBytes
	if max <= 0 {
		max = DefaultMaxBytes
	}
	var announced uint64
	for _, f := range zr.File {
		announced += f.UncompressedSize64
	}
	if announced > uint64(max) {
		return "", fmt.Errorf("%s annonce %d octets une fois décompressée, au-delà du plafond de %d octets", path, announced, max)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for i, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		opts.Progress.emit(Event{Step: "extract", Done: i, Total: len(zr.File), Message: f.Name})
		name := strings.ReplaceAll(f.Name, "\\", "/")
		target := filepath.Join(root, filepath.FromSlash(name))
		if target != root && !strings.HasPrefix(target, root+string(os.PathSeparator)) {
			return "", fmt.Errorf("%s refusée : l'entrée %q sortirait du dossier d'extraction", path, f.Name)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%s refusée : l'entrée %q est un lien symbolique", path, f.Name)
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		if err := extractFile(f, target); err != nil {
			return "", fmt.Errorf("%s: %s: %w", path, f.Name, err)
		}
	}
	opts.Progress.emit(Event{Step: "extract", Done: len(zr.File), Total: len(zr.File)})
	return dir, nil
}

func extractFile(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if uint64(n) != f.UncompressedSize64 {
		return fmt.Errorf("contenu de %d octets pour %d annoncés", n, f.UncompressedSize64)
	}
	return nil
}
