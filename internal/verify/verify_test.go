package verify

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// proofFiles is the smallest folder bundle.Load accepts.
var proofFiles = map[string]string{
	"trees.csv":    "tree;stage;seq;root;leaf_count;closed_at;prev_tree;prev_root;prev_tsa_sha256;tsa_file;tsa_sha256;tsa_provider;tsa_serial;tsa_time;tsa_fallback;stellar_network;stellar_tx;stellar_ledger;stellar_time;status\n",
	"opening.json": `{"kind":"open","prefix":"o","fields":["campaign_id"],"facts":{"campaign_id":"0123456789abcdef"},"leaf_hash":"","tree":{"name":"open-1","stellar_network":"testnet"}}`,
	"preuve.csv":   "ms_id;campaign_id;recipient_email;delivery_status\nL1;0123456789abcdef;a@example.test;delivered\n",
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func makeZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	zw.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOpenProofFolder(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, proofFiles)
	w, err := Open(context.Background(), dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if w.Kind != Proof || w.Bundle == nil || w.Extracted {
		t.Fatalf("kind %q, bundle %v, extracted %v", w.Kind, w.Bundle != nil, w.Extracted)
	}
	if w.Horizon != "https://horizon-testnet.stellar.org" {
		t.Fatalf("horizon %q", w.Horizon)
	}
	s := w.Summary()
	if s.Campaign != "0123456789abcdef" || s.Trees != 1 || s.TreesByStage["open"] != 1 || s.Network != "testnet" {
		t.Fatalf("summary %+v", s)
	}
	hits, n, err := w.FindLines("A@EXAMPLE", 10)
	if err != nil || n != 1 || len(hits) != 1 || hits[0].MsID != "L1" || hits[0].Status != "delivered" || hits[0].Recipient != "a@example.test" {
		t.Fatalf("hits %+v n=%d err=%v", hits, n, err)
	}
}

func TestOpenZipExtractsNextToTheArchiveOrInWorkDir(t *testing.T) {
	root := t.TempDir()
	z := filepath.Join(root, "abcd-preuve.zip")
	makeZip(t, z, proofFiles)
	var events int
	w, err := Open(context.Background(), z, OpenOptions{Progress: func(Event) { events++ }})
	if err != nil {
		t.Fatal(err)
	}
	if !w.Extracted || w.Dir != filepath.Join(root, "abcd-preuve") || w.Kind != Proof || events == 0 {
		t.Fatalf("dir %q extracted %v kind %q events %d", w.Dir, w.Extracted, w.Kind, events)
	}
	// A second open finds the folder already there and refuses to overwrite it.
	if _, err := Open(context.Background(), z, OpenOptions{}); err == nil || !strings.Contains(err.Error(), "existe déjà") {
		t.Fatalf("expected refusal, got %v", err)
	}
	work := t.TempDir()
	w, err = Open(context.Background(), z, OpenOptions{WorkDir: work})
	if err != nil || w.Dir != filepath.Join(work, "abcd-preuve") {
		t.Fatalf("workdir: %v %q", err, w.Dir)
	}
}

func TestOpenZipWithASingleTopFolder(t *testing.T) {
	root := t.TempDir()
	z := filepath.Join(root, "s.zip")
	entries := map[string]string{}
	for k, v := range proofFiles {
		entries["abcd-preuve/"+k] = v
	}
	makeZip(t, z, entries)
	w, err := Open(context.Background(), z, OpenOptions{})
	if err != nil || w.Kind != Proof || filepath.Base(w.Dir) != "abcd-preuve" {
		t.Fatalf("%v %+v", err, w)
	}
}

func TestOpenRefusesAnEntryOutsideTheFolder(t *testing.T) {
	root := t.TempDir()
	z := filepath.Join(root, "evil.zip")
	makeZip(t, z, map[string]string{"../evil.txt": "x", "trees.csv": proofFiles["trees.csv"]})
	_, err := Open(context.Background(), z, OpenOptions{})
	if err == nil || !strings.Contains(err.Error(), "sortirait du dossier") {
		t.Fatalf("expected refusal, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "evil.txt")); statErr == nil {
		t.Fatal("the entry was written outside the folder")
	}
}

func TestOpenRefusesAnArchiveAboveTheCap(t *testing.T) {
	root := t.TempDir()
	z := filepath.Join(root, "big.zip")
	makeZip(t, z, map[string]string{"trees.csv": strings.Repeat("x", 4096)})
	_, err := Open(context.Background(), z, OpenOptions{MaxBytes: 1024})
	if err == nil || !strings.Contains(err.Error(), "plafond") {
		t.Fatalf("expected refusal, got %v", err)
	}
}

func TestOpenRefusesAFileThatIsNotAZip(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "x.bin")
	os.WriteFile(p, []byte("not a zip"), 0o644)
	if _, err := Open(context.Background(), p, OpenOptions{}); err == nil || !strings.Contains(err.Error(), "ni un dossier ni une archive zip") {
		t.Fatalf("expected refusal, got %v", err)
	}
}

func TestOpenSynthesis(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"LISEZ-MOI.pdf": "%PDF", "rapport.pdf": "%PDF-1.4 no seal", "resultat.csv": "Nom,Adresse mail,ms_id,ms_statut\nDupont,d@example.test,L9,Acheminé\n"})
	w, err := Open(context.Background(), dir, OpenOptions{})
	if err != nil || w.Kind != Synthesis || w.Bundle != nil {
		t.Fatalf("%v %+v", err, w)
	}
	if _, err := w.VerifyBundle(context.Background(), Options{}, nil); err != ErrNotProof {
		t.Fatalf("expected ErrNotProof, got %v", err)
	}
	files, err := w.Files()
	if err != nil || len(files) != 3 || files[0].Name != "LISEZ-MOI.pdf" {
		t.Fatalf("%v %+v", err, files)
	}
	hits, n, err := w.FindLines("dupont", 5)
	if err != nil || n != 1 || hits[0].MsID != "L9" || hits[0].Status != "Acheminé" || hits[0].Recipient != "d@example.test" || hits[0].Field != "Nom" || hits[0].Value != "Dupont" {
		t.Fatalf("hits %+v n=%d err=%v", hits, n, err)
	}
	res, err := w.VerifySynthesis(context.Background())
	if err != nil || res.OK || len(res.Problems) == 0 {
		t.Fatalf("an unsealed report must not pass: %v %+v", err, res)
	}
}

func TestOpenRefusesAnUnknownFolder(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x.txt"), []byte("x"), 0o644)
	if _, err := Open(context.Background(), dir, OpenOptions{}); err == nil || !strings.Contains(err.Error(), "ni trees.csv") {
		t.Fatalf("expected refusal, got %v", err)
	}
}
