package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/mailstone/mailstone-notify-verify/internal/bundle"
	"github.com/mailstone/mailstone-notify-verify/internal/fsx"
	"github.com/mailstone/mailstone-notify-verify/internal/pdfv"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
	"github.com/mailstone/mailstone-notify-verify/internal/verify"
)

// Version of the application, from wails.json.
var Version = "dev"

// App is what the page talks to. One deliverable is open at a time; the
// results of its last verifications are kept so that the documents can be
// saved afterwards.
type App struct {
	ctx         context.Context
	mu          sync.Mutex
	configDir   string
	cacheDir    string
	startupPath string
	ws          *verify.Workspace
	opened      *Opened
	// attestations are the files of attestations the operator chose for the
	// open archive; those found beside it are read without being named.
	attestations []string
	bundleRes    *verify.BundleResult
	lineRes      *verify.LineResult
}

// Error codes the page translates.
var (
	errNoWorkspace = errors.New("E_NO_WORKSPACE")
	errNoResult    = errors.New("E_NO_RESULT")
	errNotProof    = errors.New("E_NOT_PROOF")
	errNoMessage   = errors.New("E_NO_MESSAGE")
	errCancelled   = errors.New("E_CANCELLED")
	errNoGuide     = errors.New("E_NO_GUIDE")
	errNotAttest   = errors.New("E_NOT_ATTESTATIONS")
)

// NewApp prepares the configuration and cache folders.
func NewApp(startup, version string) (*App, error) {
	Version = version
	verify.Version = version
	verify.Tool = "MailStone Notify Verify"
	cfg, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	a := &App{configDir: filepath.Join(cfg, "mailstone-notify-verify"), cacheDir: filepath.Join(cache, "mailstone-notify-verify"), startupPath: startup}
	if err := os.MkdirAll(a.configDir, 0o755); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if s, err := loadSettings(a.configDir); err == nil && s.TSAAnchors != "" {
		if err := verify.AddAnchorsFile(s.TSAAnchors); err != nil {
			runtime.LogWarningf(ctx, "ancres : %v", err)
		}
	}
	if s, err := loadSettings(a.configDir); err == nil && s.GroupKeys != "" {
		if err := verify.AddGroupsFile(s.GroupKeys); err != nil {
			runtime.LogWarningf(ctx, "clés de groupe : %v", err)
		}
	}
	// Files dropped on the window: the paths are known here only.
	runtime.OnFileDrop(ctx, func(_, _ int, paths []string) {
		if len(paths) > 0 {
			runtime.EventsEmit(ctx, "dropped", paths)
		}
	})
}

// shutdown releases the deliverable open, if any (an archive stays open
// while it is read in place).
func (a *App) shutdown(context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ws != nil {
		a.ws.Close()
		a.ws = nil
	}
}

// ------------------------------------------------------------ information

// AppInfo describes this copy of the application.
type AppInfo struct {
	Version     string `json:"version"`
	OS          string `json:"os"`
	ConfigDir   string `json:"configDir"`
	CacheDir    string `json:"cacheDir"`
	ExePath     string `json:"exePath"`
	ExeSHA256   string `json:"exeSha256"` // to compare with the published SHA256SUMS
	StartupPath string `json:"startupPath"`
}

// GetAppInfo returns the version, the folders and the hash of the executable.
func (a *App) GetAppInfo() AppInfo {
	info := AppInfo{Version: Version, OS: goruntime.GOOS + "/" + goruntime.GOARCH, ConfigDir: a.configDir, CacheDir: a.cacheDir, StartupPath: a.startupPath}
	if exe, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		info.ExePath = exe
		if d, err := hashFile(exe); err == nil {
			info.ExeSHA256 = d.SHA256
		}
	}
	return info
}

// GetSettings returns the preferences.
func (a *App) GetSettings() (Settings, error) { return loadSettings(a.configDir) }

// SaveSettings writes the preferences and trusts the anchors file named.
func (a *App) SaveSettings(s Settings) error {
	if err := saveSettings(a.configDir, s); err != nil {
		return err
	}
	if err := verify.AddAnchorsFile(s.TSAAnchors); err != nil {
		return err
	}
	return verify.AddGroupsFile(s.GroupKeys)
}

// FileDigest is a file and its SHA-256.
type FileDigest struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// HashFile computes the SHA-256 of any file (an archive received, to compare
// with the fingerprint announced by another channel).
func (a *App) HashFile(path string) (*FileDigest, error) { return hashFile(path) }

// HashText computes the SHA-256 of a text, over its UTF-8 bytes exactly as
// given: the hashed text of a leaf pasted from the technical dossier must
// give the leaf's hash back. Size is the number of bytes hashed.
func (a *App) HashText(text string) *FileDigest {
	sum := sha256.Sum256([]byte(text))
	return &FileDigest{Size: int64(len(text)), SHA256: hex.EncodeToString(sum[:])}
}

func hashFile(path string) (*FileDigest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return nil, err
	}
	return &FileDigest{Path: path, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// ---------------------------------------------------------------- dialogs

// ChooseArchive asks for a zip archive.
func (a *App) ChooseArchive(title, filterName string) (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: title, Filters: []runtime.FileFilter{{DisplayName: filterName, Pattern: "*.zip"}}})
}

// ChooseFolder asks for a folder.
func (a *App) ChooseFolder(title string) (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: title})
}

// ChooseFile asks for any file matching pattern ("*.pem", "*").
func (a *App) ChooseFile(title, filterName, pattern string) (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: title, Filters: []runtime.FileFilter{{DisplayName: filterName, Pattern: pattern}}})
}

func (a *App) saveDialog(title, defaultName, filterName, pattern string) (string, error) {
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{Title: title, DefaultFilename: defaultName, Filters: []runtime.FileFilter{{DisplayName: filterName, Pattern: pattern}}})
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", errCancelled
	}
	return path, nil
}

// RevealInFolder opens the file manager on the folder of path.
func (a *App) RevealInFolder(path string) error {
	switch goruntime.GOOS {
	case "windows":
		return exec.Command("explorer", "/select,", path).Start()
	case "darwin":
		return exec.Command("open", "-R", path).Start()
	default:
		return exec.Command("xdg-open", filepath.Dir(path)).Start()
	}
}

// OpenPath opens a file with the application the system associates to it.
func (a *App) OpenPath(path string) error {
	switch goruntime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", path).Start()
	case "darwin":
		return exec.Command("open", path).Start()
	default:
		return exec.Command("xdg-open", path).Start()
	}
}

// ---------------------------------------------------------------- opening

// Opened is the card of the deliverable just opened.
type Opened struct {
	Path      string            `json:"path"`
	Dir       string            `json:"dir"`
	Kind      string            `json:"kind"`  // preuve, synthese
	IsZip     bool              `json:"isZip"` // a zip archive, read in place
	ZipSHA256 string            `json:"zipSha256"`
	ZipSize   int64             `json:"zipSize"`
	Summary   verify.Summary    `json:"summary"`
	Files     []bundle.FileHash `json:"files"`
	HasGuide  bool              `json:"hasGuide"` // GUIDE-TECHNIQUE.md is in the bundle
}

// OpenDeliverable opens a folder or a zip archive (proof or summary). An
// archive is read in place: nothing is extracted. The deliverable open
// before is released.
func (a *App) OpenDeliverable(path string) (*Opened, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	ws, err := verify.Open(a.ctx, path, verify.OpenOptions{NamedAttestationsOnly: true})
	if err != nil {
		return nil, err
	}
	files, err := ws.Files()
	if err != nil {
		ws.Close()
		return nil, err
	}
	o := &Opened{Path: path, Dir: ws.Dir, Kind: string(ws.Kind), IsZip: ws.Archive, Summary: ws.Summary(), Files: files, HasGuide: fsx.Exists(ws.FS, "GUIDE-TECHNIQUE.md")}
	if ws.Archive {
		o.ZipSHA256, o.ZipSize = ws.ArchiveSHA256, info.Size()
	}
	if a.ws != nil {
		a.ws.Close()
	}
	a.ws, a.opened, a.bundleRes, a.lineRes, a.attestations = ws, o, nil, nil, nil
	return o, nil
}

// ChooseAttestations lets the operator name the file of attestations of MOA
// Network the issuer saved from their customer area: an optional control,
// the archive is verified without it. The open archive is read again with
// the file; the page then runs the verification. False when nothing was
// chosen.
func (a *App) ChooseAttestations(title, filterName string) (bool, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: title, Filters: []runtime.FileFilter{{DisplayName: filterName, Pattern: "*.csv;*.json"}}})
	if err != nil || path == "" {
		return false, err
	}
	return a.UseAttestations(path)
}

// UseAttestations takes the file of attestations at path for the open proof
// archive: the one the operator chose, or dropped on the window.
func (a *App) UseAttestations(path string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ws == nil || a.opened == nil {
		return false, errNoWorkspace
	}
	if a.ws.Kind != verify.Proof {
		return false, errNotProof
	}
	if !bundle.IsFingerprintsPath(path) {
		return false, errNotAttest
	}
	ws, err := verify.Open(a.ctx, a.opened.Path, verify.OpenOptions{Attestations: []string{path}, NamedAttestationsOnly: true})
	if err != nil {
		return false, err
	}
	a.ws.Close()
	a.ws, a.bundleRes, a.lineRes, a.attestations = ws, nil, nil, []string{path}
	return true, nil
}

func (a *App) workspace() (*verify.Workspace, Settings, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ws == nil {
		return nil, Settings{}, errNoWorkspace
	}
	s, _ := loadSettings(a.configDir)
	return a.ws, s, nil
}

// chosenAttestations are the files of attestations named for the open archive.
func (a *App) chosenAttestations() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.attestations...)
}

// cliCommand is the msn-verify command equivalent to what the page asked:
// recorded in the documents, shown in the advanced mode.
func cliCommand(sub, path, arg string, s Settings) string {
	parts := []string{"msn-verify", sub, quote(path)}
	if arg != "" {
		parts = append(parts, arg)
	}
	if s.Stellar {
		parts = append(parts, "--stellar")
	}
	if s.Horizon != "" {
		parts = append(parts, "--horizon", s.Horizon)
	}
	if s.TSAAnchors != "" {
		parts = append(parts, "--tsa-anchors", quote(s.TSAAnchors))
	}
	if s.GroupKeys != "" && sub == "bundle" {
		parts = append(parts, "--moa-group-keys", quote(s.GroupKeys))
	}
	return strings.Join(parts, " ")
}

func quote(s string) string {
	if strings.ContainsAny(s, " \t\"'") {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}

// Timeline lists the anchored trees in the order of their tokens.
func (a *App) Timeline() ([]verify.TimelineItem, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return nil, err
	}
	return ws.Timeline(), nil
}

// ------------------------------------------------------------ verification

// BundleOutcome is the result of the verification of a proof archive.
type BundleOutcome struct {
	OK          bool           `json:"ok"`
	Summary     []string       `json:"summary"`
	Report      *bundle.Report `json:"report"`
	Started     time.Time      `json:"started"`
	Finished    time.Time      `json:"finished"`
	DurationMs  int64          `json:"durationMs"`
	Stellar     bool           `json:"stellar"`
	Horizon     string         `json:"horizon"`
	Command     string         `json:"command"`
	DefaultName string         `json:"defaultName"`
}

// VerifyBundle verifies the open proof archive. Progress goes through the
// "log" event.
func (a *App) VerifyBundle() (*BundleOutcome, error) {
	ws, s, err := a.workspace()
	if err != nil {
		return nil, err
	}
	if ws.Kind != verify.Proof {
		return nil, errNotProof
	}
	command := cliCommand("bundle", ws.Path, "", s)
	for _, p := range a.chosenAttestations() {
		command += " --attestations " + quote(p)
	}
	opts := verify.Options{Stellar: s.Stellar, Horizon: s.Horizon, Command: command}
	res, err := ws.VerifyBundle(a.ctx, opts, func(e verify.Event) { runtime.EventsEmit(a.ctx, "log", e.Message) })
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.bundleRes = res
	a.mu.Unlock()
	return &BundleOutcome{OK: res.OK(), Summary: res.Summary, Report: res.Report, Started: res.Started, Finished: res.Finished,
		DurationMs: res.Finished.Sub(res.Started).Milliseconds(), Stellar: s.Stellar, Horizon: res.Doc.Exec.Horizon, Command: opts.Command,
		DefaultName: res.DefaultProcesVerbalName()}, nil
}

// SaveProcesVerbal writes the procès-verbal of the last verification where
// the operator chooses.
func (a *App) SaveProcesVerbal(title, filterName string) (string, error) {
	a.mu.Lock()
	res := a.bundleRes
	a.mu.Unlock()
	if res == nil {
		return "", errNoResult
	}
	path, err := a.saveDialog(title, res.DefaultProcesVerbalName(), filterName, "*.pdf")
	if err != nil {
		return "", err
	}
	return path, res.WriteProcesVerbal(path)
}

// VerifySynthesis checks what the summary archive proves on its own.
func (a *App) VerifySynthesis() (*verify.SynthesisResult, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return nil, err
	}
	return ws.VerifySynthesis(a.ctx)
}

// ------------------------------------------------------------------ lines

// Search is the outcome of FindLines.
type Search struct {
	Hits  []verify.Hit `json:"hits"`
	Total int          `json:"total"`
}

// FindLines searches the lines for a text.
func (a *App) FindLines(query string, limit int) (*Search, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return nil, err
	}
	hits, total, err := ws.FindLines(query, limit)
	if err != nil {
		return nil, err
	}
	return &Search{Hits: hits, Total: total}, nil
}

// LineOutcome is the result of the verification of one line.
type LineOutcome struct {
	MsID        string            `json:"msId"`
	OK          bool              `json:"ok"`
	Verdict     string            `json:"verdict"`
	Trace       []string          `json:"trace"`
	Leaves      []pdfv.Leaf       `json:"leaves"`
	Message     pdfv.MessageDoc   `json:"message"`
	SMS         *pdfv.SMSDoc      `json:"sms"`  // the text of the line, null unless the campaign was sent by SMS
	Link        *pdfv.LinkDoc     `json:"link"` // the confidential link of the line, null without codes
	Row         map[string]string `json:"row"`
	Started     time.Time         `json:"started"`
	DurationMs  int64             `json:"durationMs"`
	Command     string            `json:"command"`
	DefaultName string            `json:"defaultName"`
}

// VerifyLine verifies one line of the open proof archive.
func (a *App) VerifyLine(msID string) (*LineOutcome, error) {
	ws, s, err := a.workspace()
	if err != nil {
		return nil, err
	}
	if ws.Kind != verify.Proof {
		return nil, errNotProof
	}
	opts := verify.LineOptions{Options: verify.Options{Stellar: s.Stellar, Horizon: s.Horizon, Command: cliCommand("line", ws.Path, msID, s)}}
	res, err := ws.VerifyLine(a.ctx, msID, opts)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.lineRes = res
	a.mu.Unlock()
	return &LineOutcome{MsID: msID, OK: res.OK, Verdict: res.Verdict, Trace: res.Trace, Leaves: res.Leaves, Message: res.Message, SMS: res.SMS, Link: res.Link, Row: res.Row,
		Started: res.Started, DurationMs: res.Finished.Sub(res.Started).Milliseconds(), Command: opts.Command, DefaultName: res.DefaultDocumentName()}, nil
}

// SaveLineDocument writes the proof document of the last verified line.
func (a *App) SaveLineDocument(title, filterName string) (string, error) {
	a.mu.Lock()
	res := a.lineRes
	a.mu.Unlock()
	if res == nil {
		return "", errNoResult
	}
	path, err := a.saveDialog(title, res.DefaultDocumentName(), filterName, "*.pdf")
	if err != nil {
		return "", err
	}
	return path, res.WriteDocument(path)
}

// SaveMessage writes the exact message of the last verified line, once
// rebuilt and matched with message_hash.
func (a *App) SaveMessage(title, filterName string) (string, error) {
	a.mu.Lock()
	ws, res := a.ws, a.lineRes
	a.mu.Unlock()
	if ws == nil || ws.Bundle == nil || res == nil {
		return "", errNoResult
	}
	if ws.Bundle.Messages == nil || res.Row["message_hash"] == "" {
		return "", errNoMessage
	}
	m, err := ws.Bundle.Message(res.Row)
	if err != nil {
		return "", err
	}
	if m.SHA256 != res.Row["message_hash"] {
		return "", errNoMessage
	}
	path, err := a.saveDialog(title, verify.DefaultOutName(res.MsID, res.Started, "eml"), filterName, "*.eml")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, m.Raw, 0o644)
}

// SaveText writes a text the page built (the journal) where the operator
// chooses.
func (a *App) SaveText(title, defaultName, filterName, pattern, content string) (string, error) {
	path, err := a.saveDialog(title, defaultName, filterName, pattern)
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, []byte(content), 0o644)
}

// Describe is a short text about the open deliverable, for the journal.
func (a *App) Describe() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.opened == nil {
		return ""
	}
	return fmt.Sprintf("%s (%s)", a.opened.Path, a.opened.Kind)
}

// -------------------------------------------------------- expert extracts

// LineDossier assembles the technical dossier of a line (the facts of the
// bundle side by side with what the rules produce from them), for an expert
// who redoes the proof by hand or with another tool.
func (a *App) LineDossier(msID string) (*verify.LineDossier, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return nil, err
	}
	return ws.LineDossier(a.ctx, msID)
}

// SaveLineDossier writes the technical dossier of a line as JSON.
func (a *App) SaveLineDossier(msID, title, filterName string) (string, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return "", err
	}
	d, err := ws.LineDossier(a.ctx, msID)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return "", err
	}
	path, err := a.saveDialog(title, "msn-verify-"+msID+"-dossier-technique.json", filterName, "*.json")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o644)
}

// SaveTreesExport writes every tree of the campaign (leaves, root, token,
// anchor) as JSON.
func (a *App) SaveTreesExport(title, filterName string) (string, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return "", err
	}
	e, err := ws.TreesExport(a.ctx)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return "", err
	}
	path, err := a.saveDialog(title, "msn-verify-"+verify.Short8(e.Campaign)+"-arbres.json", filterName, "*.json")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o644)
}

// OpenGuide opens the technical guide written in the proof archive with
// the system's viewer. From an archive read in place, a copy is written in
// the cache folder first: the viewer needs a file.
func (a *App) OpenGuide() error {
	ws, _, err := a.workspace()
	if err != nil {
		return err
	}
	const guide = "GUIDE-TECHNIQUE.md"
	if !fsx.Exists(ws.FS, guide) {
		return errNoGuide
	}
	if !ws.Archive {
		return a.OpenPath(filepath.Join(ws.Dir, guide))
	}
	data, err := fsx.ReadFile(ws.FS, guide)
	if err != nil {
		return err
	}
	dir := filepath.Join(a.cacheDir, "guides", verify.Short8(ws.Summary().Campaign))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	p := filepath.Join(dir, guide)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return err
	}
	return a.OpenPath(p)
}

// Formats is what GetFormats returns: the rules and the five leaf formats.
type Formats struct {
	Rules  verify.Rules        `json:"rules"`
	Leaves []verify.LeafFormat `json:"leaves"`
}

// GetFormats returns the rules of the proof and the leaf formats.
func (a *App) GetFormats() Formats {
	r, l := verify.FormatRules()
	return Formats{Rules: r, Leaves: l}
}

// ------------------------------------------------------------ token tool

// TokenCheck is the reading of one timestamp token file (.tsr, a response,
// or a bare token), as the Merkle and timestamp tabs of MailStone Verifier
// do: the authority, the time, the imprint it covers, the signature and
// the chain, and whether it covers an expected hash when one is given.
type TokenCheck struct {
	Path           string `json:"path"`
	Size           int64  `json:"size"`
	SHA256         string `json:"sha256"`
	Serial         string `json:"serial"`
	Time           string `json:"time"`
	Signer         string `json:"signer"`
	Issuer         string `json:"issuer"`
	HashAlgo       string `json:"hashAlgo"`
	Imprint        string `json:"imprint"`
	ExpectedHash   string `json:"expectedHash"`
	CoversExpected bool   `json:"coversExpected"`
	SignatureOK    bool   `json:"signatureOk"`
	SignatureNote  string `json:"signatureNote"`
	ChainOK        bool   `json:"chainOk"`
	ChainNote      string `json:"chainNote"`
	Anchor         string `json:"anchor"`
}

// CheckToken reads and verifies a timestamp token file. expectedHash may
// be empty: the token is then read for what it is, without coverage check.
func (a *App) CheckToken(path, expectedHash string) (*TokenCheck, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	expected := strings.ToLower(strings.TrimSpace(expectedHash))
	r, err := tsav.Verify(data, expected)
	if err != nil {
		if r2, err2 := tsav.VerifyToken(data, expected); err2 == nil {
			r = r2
		} else {
			return nil, err
		}
	}
	d, _ := hashFile(path)
	c := &TokenCheck{Path: path, Serial: r.Serial, Time: r.GenTime.UTC().Format(time.RFC3339), Signer: r.Signer, Issuer: r.Issuer, HashAlgo: r.HashAlgo, Imprint: r.Imprint,
		ExpectedHash: expected, CoversExpected: expected != "" && r.CoversHash, SignatureOK: r.SignatureOK, SignatureNote: r.SignatureNote, ChainOK: r.ChainOK, ChainNote: r.ChainNote, Anchor: r.Anchor}
	if d != nil {
		c.Size, c.SHA256 = d.Size, d.SHA256
	}
	return c, nil
}

// ------------------------------------------- statuses, original, message

// Stats counts the lines of the campaign by status and by domain.
func (a *App) Stats() (*verify.Stats, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return nil, err
	}
	return ws.Stats()
}

// NotDeliveredSaved is the outcome of SaveNotDelivered.
type NotDeliveredSaved struct {
	Path  string `json:"path"`
	Lines int    `json:"lines"`
}

// SaveNotDelivered writes the recipients that were not delivered, in the
// format of the result file, where the operator chooses.
func (a *App) SaveNotDelivered(title, filterName string) (*NotDeliveredSaved, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return nil, err
	}
	name := "non-remis.csv"
	if c := ws.Summary().Campaign; c != "" {
		name = verify.Short8(c) + "-non-remis.csv"
	}
	path, err := a.saveDialog(title, name, filterName, "*.csv")
	if err != nil {
		return nil, err
	}
	n, err := ws.WriteNotDelivered(path)
	if err != nil {
		return nil, err
	}
	return &NotDeliveredSaved{Path: path, Lines: n}, nil
}

// MessagePreview returns the headers and the text of the exact message of a line.
func (a *App) MessagePreview(msID string) (*verify.Preview, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return nil, err
	}
	p, err := ws.MessagePreview(a.ctx, msID)
	if err != nil && err.Error() == "E_NO_MESSAGE" {
		return nil, errNoMessage
	}
	return p, err
}

// SavePiece writes an attachment of the message of a line under its
// original name, where the operator chooses.
func (a *App) SavePiece(msID, sha, title, filterName string) (string, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return "", err
	}
	name, data, err := ws.PieceData(a.ctx, msID, sha)
	if err != nil {
		return "", err
	}
	path, err := a.saveDialog(title, name, filterName, "*")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o644)
}

// BundleTokens reads and verifies every timestamp token of the open archive.
func (a *App) BundleTokens() ([]verify.TokenReport, error) {
	ws, _, err := a.workspace()
	if err != nil {
		return nil, err
	}
	return ws.Tokens(a.ctx)
}
