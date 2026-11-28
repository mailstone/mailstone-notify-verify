// Package verify is the engine shared by the msn-verify command and the
// desktop application. It opens a deliverable (a folder, or the zip archive
// itself: the proof archive or the summary), verifies it, verifies one line,
// and prepares the documents the tool leaves behind. Nothing here prints or
// decides where files go: the callers do.
package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/bundle"
	"github.com/mailstone/mailstone-notify-verify/internal/pdfv"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
)

// Tool is the name recorded in the documents; the desktop application sets
// its own.
var Tool = "msn-verify"

// Version of the tool, set by the program at build time.
var Version = "dev"

// Kind of deliverable.
type Kind string

const (
	// Proof is the proof archive (<campaign>-preuve.zip): trees.csv,
	// preuve.csv, the tokens, the records, the sealed report, the messages.
	Proof Kind = "preuve"
	// Synthesis is the summary handed to the decision maker
	// (<campaign>-synthese.zip): LISEZ-MOI.pdf, rapport.pdf, resultat.csv.
	Synthesis Kind = "synthese"
)

// Event reports progress.
type Event struct {
	Step    string // extract, verify
	Done    int
	Total   int
	Message string
}

// Progress receives events; a nil Progress is allowed.
type Progress func(Event)

func (p Progress) emit(e Event) {
	if p != nil {
		p(e)
	}
}

// Options of a verification.
type Options struct {
	Stellar bool
	Horizon string // "" picks the server from the network named in trees.csv
	Command string // how the run was invoked, recorded in the documents
}

// OpenOptions of Open.
type OpenOptions struct {
	// WorkDir receives the extraction of a zip archive: a folder named after
	// the archive is created in it. Empty: next to the archive.
	WorkDir string
	// Messages is the folder of the unzipped messages archive; "" looks in
	// the deliverable itself.
	Messages string
	// MaxBytes caps the size announced by a zip archive (0: DefaultMaxBytes).
	MaxBytes int64
	Progress Progress
}

// DefaultMaxBytes is the extraction cap when OpenOptions.MaxBytes is 0.
const DefaultMaxBytes = 200 << 30

// Workspace is an opened deliverable.
type Workspace struct {
	Path      string // what was given
	Dir       string // the folder verified
	Kind      Kind
	Extracted bool           // Dir was created by Open from a zip archive
	Bundle    *bundle.Bundle // the proof bundle (nil for a synthesis)
	Horizon   string         // Horizon server chosen from trees.csv
}

// ErrNotProof: the operation needs the proof archive.
var ErrNotProof = errors.New("ce dossier est la synthèse de la campagne : la preuve se vérifie sur l'autre archive, <campagne>-preuve.zip")

// Open reads a deliverable: a folder, or a zip archive extracted first.
func Open(ctx context.Context, path string, opts OpenOptions) (*Workspace, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	w := &Workspace{Path: path, Dir: path}
	if !info.IsDir() {
		if !isZip(path) {
			return nil, fmt.Errorf("%s n'est ni un dossier ni une archive zip : donnez l'archive de preuve (<campagne>-preuve.zip), la synthèse (<campagne>-synthese.zip) ou le dossier obtenu en la décompressant", path)
		}
		dir, err := extractZip(ctx, path, opts)
		if err != nil {
			return nil, err
		}
		w.Dir, w.Extracted = dir, true
	}
	if w.Dir, w.Kind, err = kindOf(w.Dir); err != nil {
		return nil, err
	}
	if w.Kind != Proof {
		return w, nil
	}
	b, err := bundle.Load(w.Dir)
	if err != nil {
		return nil, err
	}
	if b.MessagesRoot = b.FindMessages(opts.Messages); opts.Messages != "" && b.MessagesRoot != opts.Messages {
		return nil, fmt.Errorf("%s holds no messages/ folder", opts.Messages)
	}
	for _, t := range b.RecordTrees() {
		b.Trees[t.Name] = t
	}
	w.Bundle = b
	w.Horizon = horizonFor(b)
	return w, nil
}

// kindOf tells which deliverable a folder holds. An archive unzipped into a
// single folder is looked into once.
func kindOf(dir string) (string, Kind, error) {
	for pass := 0; pass < 2; pass++ {
		if exists(filepath.Join(dir, "trees.csv")) {
			return dir, Proof, nil
		}
		if exists(filepath.Join(dir, "rapport.pdf")) || exists(filepath.Join(dir, "LISEZ-MOI.pdf")) || exists(filepath.Join(dir, "resultat.csv")) {
			return dir, Synthesis, nil
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return "", "", err
		}
		if len(entries) != 1 || !entries[0].IsDir() {
			break
		}
		dir = filepath.Join(dir, entries[0].Name())
	}
	return "", "", fmt.Errorf("%s ne contient ni trees.csv (archive de preuve) ni rapport.pdf (synthèse)", dir)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// AddAnchorsFile trusts the timestamping authorities of a PEM file, in
// addition to the built-in ones.
func AddAnchorsFile(path string) error {
	if path == "" {
		return nil
	}
	pemData, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("--tsa-anchors: %w", err)
	}
	if err := tsav.AddAnchors(pemData); err != nil {
		return fmt.Errorf("--tsa-anchors %s: %w", path, err)
	}
	return nil
}

// Summary is the card of an opened deliverable.
type Summary struct {
	Kind             Kind
	Dir              string
	Extracted        bool
	Campaign         string
	Opening, Closing *bundle.Record
	Trees            int // every anchored tree, the opening and closing records included (what the verification counts)
	TreesByStage     map[string]int
	Network          string
	MessagesProvided bool
	Horizon          string
}

// Summary describes the deliverable without verifying anything.
func (w *Workspace) Summary() Summary {
	s := Summary{Kind: w.Kind, Dir: w.Dir, Extracted: w.Extracted, TreesByStage: map[string]int{}}
	b := w.Bundle
	if b == nil {
		return s
	}
	s.Campaign, s.Opening, s.Closing, s.MessagesProvided, s.Horizon = b.CampaignID(), b.Opening, b.Closing, b.MessagesRoot != "", w.Horizon
	for _, t := range b.Trees {
		if s.Network == "" && t.StellarNet != "" {
			s.Network = t.StellarNet
		}
		s.Trees++
		s.TreesByStage[t.Stage]++
	}
	return s
}

// Files lists every file of the deliverable with its SHA-256 (the messages
// and attachments of a proof archive apart: each is bound to its line by
// message_hash).
func (w *Workspace) Files() ([]bundle.FileHash, error) {
	if w.Bundle != nil {
		return w.Bundle.FileHashes()
	}
	var out []bundle.FileHash
	err := filepath.WalkDir(w.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() || strings.HasPrefix(d.Name(), "msn-verify-") {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		n, err := io.Copy(h, f)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(w.Dir, path)
		out = append(out, bundle.FileHash{Name: filepath.ToSlash(rel), Size: n, SHA256: hex.EncodeToString(h.Sum(nil))})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, err
}

// horizon returns the Horizon server to query: the option when given, else
// the one chosen from the trees.
func (w *Workspace) horizon(opts Options) string {
	if opts.Horizon != "" {
		return opts.Horizon
	}
	return w.Horizon
}

// horizonFor returns the public Horizon server, or the testnet one when the
// trees say "testnet".
func horizonFor(b *bundle.Bundle) string {
	for _, t := range b.Trees {
		if t.StellarNet == "testnet" {
			return "https://horizon-testnet.stellar.org"
		}
	}
	return "https://horizon.stellar.org"
}

var (
	exeOnce sync.Once
	exeSHA  string
)

// executableSHA256 hashes the running executable once: the documents record
// what verified, to compare with the published sums.
func executableSHA256() string {
	exeOnce.Do(func() {
		exe, err := os.Executable()
		if err != nil {
			return
		}
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		f, err := os.Open(exe)
		if err != nil {
			return
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err == nil {
			exeSHA = hex.EncodeToString(h.Sum(nil))
		}
	})
	return exeSHA
}

// execution gathers the facts of a run for the documents.
func execution(dir string, started, finished time.Time, opts Options, horizon string) pdfv.Execution {
	host, _ := os.Hostname()
	name := "?"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	return pdfv.Execution{Tool: Tool, Version: Version, Host: host, User: name, Dir: abs, Exe: executableSHA256(),
		Command: opts.Command, Started: started, Finished: finished, Stellar: opts.Stellar, Horizon: horizon}
}

// DefaultOutName is the document written when the caller names none:
// msn-verify-<id>-<date>.<ext> in the current directory.
func DefaultOutName(id string, started time.Time, ext string) string {
	return fmt.Sprintf("msn-verify-%s-%s.%s", id, started.Format("20060102-150405"), ext)
}

// Short8 shortens a campaign identifier for a file name.
func Short8(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	if s == "" {
		return "bundle"
	}
	return s
}

func mark(ok bool) string {
	if ok {
		return "✓"
	}
	return "✗"
}
