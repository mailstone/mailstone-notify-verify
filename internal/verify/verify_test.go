package verify

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mailstone/mailstone-notify-verify/internal/fsx"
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
	if w.Kind != Proof || w.Bundle == nil || w.Archive {
		t.Fatalf("kind %q, bundle %v, archive %v", w.Kind, w.Bundle != nil, w.Archive)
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

func TestOpenZipReadsTheArchiveInPlace(t *testing.T) {
	root := t.TempDir()
	z := filepath.Join(root, "abcd-preuve.zip")
	makeZip(t, z, proofFiles)
	w, err := Open(context.Background(), z, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if !w.Archive || w.Dir != z || w.Kind != Proof || len(w.ArchiveSHA256) != 64 || w.Bundle == nil {
		t.Fatalf("dir %q archive %v kind %q sha %q", w.Dir, w.Archive, w.Kind, w.ArchiveSHA256)
	}
	// Nothing is written next to the archive.
	if entries, _ := os.ReadDir(root); len(entries) != 1 {
		t.Fatalf("something was written next to the archive: %v", entries)
	}
	if s := w.Summary(); !s.Archive || s.ArchiveSHA256 != w.ArchiveSHA256 || s.Campaign != "0123456789abcdef" {
		t.Fatalf("summary %+v", s)
	}
	hits, n, err := w.FindLines("a@example", 10)
	if err != nil || n != 1 || hits[0].MsID != "L1" {
		t.Fatalf("hits %+v n=%d err=%v", hits, n, err)
	}
	files, err := w.Files()
	if err != nil || len(files) != 3 {
		t.Fatalf("files %+v %v", files, err)
	}
	// Opening the same archive again collides with nothing on disk.
	w2, err := Open(context.Background(), z, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	w2.Close()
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
	if err != nil || w.Kind != Proof || !w.Archive || w.Bundle == nil {
		t.Fatalf("%v %+v", err, w)
	}
	w.Close()
	// The same layout as a folder: the folder verified is the inner one.
	dir := t.TempDir()
	inner := map[string]string{}
	for k, v := range proofFiles {
		inner["abcd-preuve/"+k] = v
	}
	writeFiles(t, dir, inner)
	w, err = Open(context.Background(), dir, OpenOptions{})
	if err != nil || w.Kind != Proof || w.Dir != filepath.Join(dir, "abcd-preuve") {
		t.Fatalf("%v %+v", err, w)
	}
}

func TestOpenWritesNothingForAnEntryOutsideTheRoot(t *testing.T) {
	root := t.TempDir()
	z := filepath.Join(root, "evil.zip")
	entries := map[string]string{"../evil.txt": "x"}
	for k, v := range proofFiles {
		entries[k] = v
	}
	makeZip(t, z, entries)
	w, err := Open(context.Background(), z, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, statErr := os.Stat(filepath.Join(root, "evil.txt")); statErr == nil {
		t.Fatal("the entry was written outside the archive")
	}
	if left, _ := os.ReadDir(root); len(left) != 1 {
		t.Fatalf("something was written next to the archive: %v", left)
	}
}

func TestOpenRefusesAFileAboveTheCap(t *testing.T) {
	saved := fsx.MaxBytes
	fsx.MaxBytes = 64
	defer func() { fsx.MaxBytes = saved }()
	dir := t.TempDir()
	writeFiles(t, dir, proofFiles) // opening.json is longer than 64 bytes
	_, err := Open(context.Background(), dir, OpenOptions{})
	if err == nil || !strings.Contains(err.Error(), "plafond") {
		t.Fatalf("expected the cap, got %v", err)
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

func TestFormatRulesListTheLeaves(t *testing.T) {
	rules, leaves := FormatRules()
	if rules.Leaf == "" || rules.Tree == "" || rules.Link == "" || rules.Token == "" || rules.Stellar == "" {
		t.Fatal("a rule is empty")
	}
	kinds := map[string]bool{}
	for _, l := range leaves {
		kinds[l.Kind] = true
		if l.Prefix == "" || len(l.Fields) == 0 {
			t.Fatalf("leaf format %q incomplete", l.Kind)
		}
	}
	for _, k := range []string{"open", "emission", "delivery", "link", "close", "secret_deposit", "secret_reading"} {
		if !kinds[k] {
			t.Fatalf("leaf format %q missing", k)
		}
	}
}

func TestDossierNeedsTheProofArchive(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"rapport.pdf": "%PDF", "resultat.csv": "a;b\n"})
	w, err := Open(context.Background(), dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.LineDossier(context.Background(), "x"); err != ErrNotProof {
		t.Fatalf("LineDossier: %v", err)
	}
	if _, err := w.TreesExport(context.Background()); err != ErrNotProof {
		t.Fatalf("TreesExport: %v", err)
	}
}

// TestDossierOnARealBundle runs on a real proof archive named by
// MSNV_REAL_BUNDLE (a folder), skipped otherwise: every leaf of the first
// line must recompute from its pre-image, and the block prepared for
// MailStone Verifier must rebuild the root with that tool's rule (sibling
// LEFT: SHA-256(sibling || current); RIGHT: SHA-256(current || sibling)),
// implemented here again on purpose.
func TestDossierOnARealBundle(t *testing.T) {
	dir := os.Getenv("MSNV_REAL_BUNDLE")
	if dir == "" {
		t.Skip("MSNV_REAL_BUNDLE not set")
	}
	w, err := Open(context.Background(), dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	hits, _, err := w.FindLines("@", 1)
	if err != nil || len(hits) == 0 {
		t.Fatalf("no line: %v", err)
	}
	d, err := w.LineDossier(context.Background(), hits[0].MsID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Leaves) < 2 || d.Guide == "" {
		t.Fatalf("leaves %d guide %q", len(d.Leaves), d.Guide)
	}
	for _, l := range d.Leaves {
		if sum := sha256.Sum256([]byte(l.Preimage)); hex.EncodeToString(sum[:]) != l.Hash || !l.HashOK {
			t.Fatalf("%s: pre-image does not hash to %s", l.Kind, l.Hash)
		}
		if !l.PathOK || l.Verifier == nil || l.Verifier.RootHash != l.Root {
			t.Fatalf("%s: path or verifier block", l.Kind)
		}
		cur, _ := hex.DecodeString(l.Verifier.Leaves[0].LeafHash)
		for _, n := range l.Verifier.Leaves[0].MerklePath {
			sib, _ := hex.DecodeString(n.SiblingHash)
			var sum [32]byte
			if n.Position == "LEFT" {
				sum = sha256.Sum256(append(append([]byte{}, sib...), cur...))
			} else {
				sum = sha256.Sum256(append(append([]byte{}, cur...), sib...))
			}
			cur = sum[:]
		}
		if hex.EncodeToString(cur) != l.Verifier.RootHash {
			t.Fatalf("%s: the Verifier block does not rebuild the root", l.Kind)
		}
		if l.Link != nil {
			if sum := sha256.Sum256([]byte(l.Link.Preimage)); hex.EncodeToString(sum[:]) != l.Link.Hash {
				t.Fatalf("%s: link leaf pre-image", l.Kind)
			}
		}
		if l.Token != nil && (!l.Token.CoversRoot || !l.Token.SignatureOK || !l.Token.ChainOK) {
			t.Fatalf("%s: token %+v", l.Kind, l.Token.Error)
		}
	}
	e, err := w.TreesExport(context.Background())
	if err != nil || len(e.Trees) == 0 {
		t.Fatalf("trees export: %v", err)
	}
	for _, tr := range e.Trees {
		if tr.Error != "" || tr.RootRecomputed != tr.Root || len(tr.Leaves) != tr.LeafCount {
			t.Fatalf("tree %s: %s root %s/%s leaves %d/%d", tr.Name, tr.Error, tr.RootRecomputed, tr.Root, len(tr.Leaves), tr.LeafCount)
		}
	}
}
