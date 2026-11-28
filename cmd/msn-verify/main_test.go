package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mailstone/mailstone-notify-verify/internal/testbundle"
)

// run executes a command of the program and returns its exit code and output.
func run(t *testing.T, fn func([]string) int, args []string) (int, string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = w
	code := fn(args)
	w.Close()
	os.Stdout = saved
	out, _ := io.ReadAll(r)
	return code, string(out)
}

func TestCommandOnASyntheticBundle(t *testing.T) {
	b, err := testbundle.Build(t.TempDir(), testbundle.Options{Lines: 4, Correction: true, Attachment: true})
	if err != nil {
		t.Fatal(err)
	}
	anchors := filepath.Join(t.TempDir(), "autorite-de-test.pem")
	if err := os.WriteFile(anchors, b.AnchorsPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	pv := filepath.Join(out, "pv.pdf")
	code, text := run(t, runBundle, []string{b.Dir, "--tsa-anchors", anchors, "--out", pv})
	if code != 0 || !strings.Contains(text, "VERDICT  conforme") || !strings.Contains(text, "lignes   4 vérifiées · 4 conformes") || !strings.Contains(text, "résultat 4 lignes · statut et date") || !strings.Contains(text, "ordre    horodatages dans l'ordre") {
		t.Fatalf("code %d\n%s", code, text)
	}
	if _, err := os.Stat(pv); err != nil {
		t.Fatal(err)
	}
	doc, eml := filepath.Join(out, "ligne.pdf"), filepath.Join(out, "ligne.eml")
	code, text = run(t, runLine, []string{b.Dir, b.Lines[1].MsID, "--out", doc, "--eml", eml})
	if code != 0 || !strings.Contains(text, "Feuille corrective") || !strings.Contains(text, "VERDICT  Ligne conforme") {
		t.Fatalf("code %d\n%s", code, text)
	}
	if _, err := os.Stat(eml); err != nil {
		t.Fatal(err)
	}
	// One byte of the proof file: the verdict flips and the exit code says so.
	p := filepath.Join(b.Dir, "preuve.csv")
	data, _ := os.ReadFile(p)
	os.WriteFile(p, bytes.Replace(data, []byte("250 2.0.0 OK;"), []byte("250 2.0.0 KO;"), 1), 0o644)
	code, text = run(t, runBundle, []string{b.Dir, "--out", filepath.Join(out, "pv2.pdf")})
	if code != 1 || !strings.Contains(text, "VERDICT  NON CONFORME") {
		t.Fatalf("code %d\n%s", code, text)
	}
}
