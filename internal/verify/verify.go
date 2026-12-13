// Package verify is the engine shared by the msn-verify command and the
// desktop application. It opens a deliverable (a folder, or the zip archive
// itself: the proof archive or the summary, read in place without
// extraction), verifies it, verifies one line, and prepares the documents
// the tool leaves behind. Nothing here prints or decides where files go:
// the callers do.
package verify

import (
	"archive/zip"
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
	"github.com/mailstone/mailstone-notify-verify/internal/fsx"
	"github.com/mailstone/mailstone-notify-verify/internal/moav"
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
	Step    string // verify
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
	// Messages is the folder of the unzipped messages archive; "" looks in
	// the deliverable itself.
	Messages string
	// Attestations are files of attestations of MOA Network on the
	// verification fingerprints (codes produced by the network); none looks
	// for them in the deliverable and beside it.
	Attestations []string
	// NamedAttestationsOnly: no file is looked for; only those of
	// Attestations are read. The desktop application asks for it: there the
	// operator gives the file, and sees which one was checked.
	NamedAttestationsOnly bool
}

// Workspace is an opened deliverable.
type Workspace struct {
	Path string // what was given
	Dir  string // the folder verified, or the archive read in place
	Kind Kind
	// Archive is true when the deliverable is a zip archive, read in place
	// without extraction; ArchiveSHA256 is then the fingerprint of the file.
	Archive       bool
	ArchiveSHA256 string
	FS            fs.FS          // the files of the deliverable
	Bundle        *bundle.Bundle // the proof bundle (nil for a synthesis)
	Horizon       string         // Horizon server chosen from trees.csv
	closer        io.Closer
}

// ErrNotProof: the operation needs the proof archive.
var ErrNotProof = errors.New("ce dossier est la synthèse de la campagne : la preuve se vérifie sur l'autre archive, <campagne>-preuve.zip")

// Open reads a deliverable: a folder, or a zip archive read in place. The
// workspace holds the archive open until Close.
func Open(ctx context.Context, path string, opts OpenOptions) (*Workspace, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	w := &Workspace{Path: path, Dir: path}
	var fsys fs.FS
	if info.IsDir() {
		fsys = os.DirFS(path)
	} else {
		if !isZip(path) {
			return nil, fmt.Errorf("%s n'est ni un dossier ni une archive zip : donnez l'archive de preuve (<campagne>-preuve.zip), la synthèse (<campagne>-synthese.zip) ou le dossier obtenu en la décompressant", path)
		}
		zr, err := zip.OpenReader(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		w.closer, fsys, w.Archive = zr, zr, true
		if w.ArchiveSHA256, err = hashPath(path); err != nil {
			w.Close()
			return nil, err
		}
	}
	fsys, sub, kind, err := kindOf(fsys)
	if err != nil {
		w.Close()
		return nil, fmt.Errorf("%s %w", path, err)
	}
	w.FS, w.Kind = fsys, kind
	if sub != "" && !w.Archive {
		w.Dir = filepath.Join(path, filepath.FromSlash(sub))
	}
	if w.Kind != Proof {
		return w, nil
	}
	b, err := bundle.Load(fsys, w.Dir)
	if err != nil {
		w.Close()
		return nil, err
	}
	if b.Messages = b.FindMessages(opts.Messages); opts.Messages != "" && b.Messages == nil {
		w.Close()
		return nil, fmt.Errorf("%s holds no messages/ folder", opts.Messages)
	}
	beside := ""
	if w.Archive {
		beside = filepath.Dir(path)
	}
	if len(opts.Attestations) > 0 || !opts.NamedAttestationsOnly {
		if b.Attestations, err = b.FindAttestations(opts.Attestations, beside); err != nil {
			w.Close()
			return nil, err
		}
	}
	for _, t := range b.RecordTrees() {
		b.Trees[t.Name] = t
	}
	w.Bundle = b
	w.Horizon = horizonFor(b)
	return w, nil
}

// Close releases the archive when the deliverable was read from one.
func (w *Workspace) Close() error {
	if w.closer == nil {
		return nil
	}
	err := w.closer.Close()
	w.closer = nil
	return err
}

// kindOf tells which deliverable fsys holds, and returns the file system to
// read it from: an archive zipped with a single top folder is looked into
// once, and that folder's name is returned.
func kindOf(fsys fs.FS) (fs.FS, string, Kind, error) {
	sub := ""
	for pass := 0; pass < 2; pass++ {
		if fsx.Exists(fsys, "trees.csv") {
			return fsys, sub, Proof, nil
		}
		if fsx.Exists(fsys, "rapport.pdf") || fsx.Exists(fsys, "LISEZ-MOI.pdf") || fsx.Exists(fsys, "resultat.csv") {
			return fsys, sub, Synthesis, nil
		}
		entries, err := fs.ReadDir(fsys, ".")
		if err != nil {
			return nil, "", "", err
		}
		if len(entries) != 1 || !entries[0].IsDir() {
			break
		}
		sub = entries[0].Name()
		if fsys, err = fs.Sub(fsys, sub); err != nil {
			return nil, "", "", err
		}
	}
	return nil, "", "", errors.New("ne contient ni trees.csv (archive de preuve) ni rapport.pdf (synthèse)")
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

// AddGroupsFile trusts the keys of groups of a file, in addition to the
// built-in ones (one key per line, see moav.AddGroups).
func AddGroupsFile(path string) error {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("--moa-group-keys: %w", err)
	}
	if err := moav.AddGroups(data); err != nil {
		return fmt.Errorf("--moa-group-keys %s: %w", path, err)
	}
	return nil
}

// Summary is the card of an opened deliverable.
type Summary struct {
	Kind             Kind
	Dir              string
	Archive          bool // read in place from the zip archive
	ArchiveSHA256    string
	Campaign         string
	Opening, Closing *bundle.Record
	Trees            int // every anchored tree, the opening and closing records included (what the verification counts)
	TreesByStage     map[string]int
	Network          string
	MessagesProvided bool
	// SMS: the campaign was sent by SMS (no message file: the text of each
	// SMS is in preuve.csv).
	SMS     bool
	Horizon string
}

// Summary describes the deliverable without verifying anything.
func (w *Workspace) Summary() Summary {
	s := Summary{Kind: w.Kind, Dir: w.Dir, Archive: w.Archive, ArchiveSHA256: w.ArchiveSHA256, TreesByStage: map[string]int{}}
	b := w.Bundle
	if b == nil {
		return s
	}
	s.Campaign, s.Opening, s.Closing, s.MessagesProvided, s.Horizon = b.CampaignID(), b.Opening, b.Closing, b.Messages != nil, w.Horizon
	s.SMS = b.SMS()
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
	err := fs.WalkDir(w.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() || strings.HasPrefix(d.Name(), "msn-verify-") {
			return nil
		}
		sha, n, err := fsx.HashFile(w.FS, p)
		if err != nil {
			return err
		}
		out = append(out, bundle.FileHash{Name: p, Size: n, SHA256: sha})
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

// hashPath streams a file on disk through SHA-256.
func hashPath(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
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
		exeSHA, _ = hashPath(exe)
	})
	return exeSHA
}

// execution gathers the facts of a run for the documents.
func execution(w *Workspace, started, finished time.Time, opts Options, horizon string) pdfv.Execution {
	host, _ := os.Hostname()
	name := "?"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	abs, err := filepath.Abs(w.Dir)
	if err != nil {
		abs = w.Dir
	}
	return pdfv.Execution{Tool: Tool, Version: Version, Host: host, User: name, Dir: abs, Archive: w.ArchiveSHA256, Exe: executableSHA256(),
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
