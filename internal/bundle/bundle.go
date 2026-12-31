// Package bundle reads a MailStone Notify deliverable (a folder, or the zip
// archive itself read in place) and verifies it: every leaf recomputed from
// its row, every tree rebuilt and chained, every token opened and matched
// to its root, the opening and closing records, and optionally the Stellar
// transactions.
package bundle

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mailstone/mailstone-notify-verify/internal/fsx"
	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/merklev"
	"github.com/mailstone/mailstone-notify-verify/internal/msgv"
	"github.com/mailstone/mailstone-notify-verify/internal/sealv"
	"github.com/mailstone/mailstone-notify-verify/internal/stellarv"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
)

// Tree is a row of trees.csv. TSASHA (column tsa_sha256, present since the
// sealed report) is the SHA-256 the bundle claims for the token file.
type Tree struct {
	Name, Stage, Root, PrevTree, PrevRoot, PrevTSASHA, TSAFile, TSASHA, TSAProvider, TSASerial, TSATime, StellarTx, StellarNet, Status string
	// ClosedAt and StellarTime are the times the bundle states (closed_at,
	// stellar_time); TSATime is the one the token itself carries.
	ClosedAt, StellarTime string
	Seq, LeafCount        int
	StellarLedger         int64
}

// Record is opening.json or closing.json.
type Record struct {
	Kind     string            `json:"kind"`
	Prefix   string            `json:"prefix"`
	Fields   []string          `json:"fields"`
	Facts    map[string]string `json:"facts"`
	LeafHash string            `json:"leaf_hash"`
	Tree     struct {
		Name          string `json:"name"`
		Root          string `json:"root"`
		TSAFile       string `json:"tsa_file"`
		TSAProvider   string `json:"tsa_provider"`
		TSASerial     string `json:"tsa_serial"`
		TSATime       string `json:"tsa_time"`
		StellarTime   string `json:"stellar_time"`
		StellarTx     string `json:"stellar_tx"`
		StellarNet    string `json:"stellar_network"`
		StellarLedger int64  `json:"stellar_ledger"`
		Status        string `json:"status"`
	} `json:"tree"`
}

// Row is one line of preuve.csv.
type Row map[string]string

// Bundle is a loaded deliverable.
type Bundle struct {
	// FS holds the files of the deliverable: a folder, or the zip archive
	// read in place. Dir is where it is, as the operator gave it.
	FS      fs.FS
	Dir     string
	Trees   map[string]*Tree
	Opening *Record
	Closing *Record
	// Messages holds messages/, pieces/ and recu/ (the messages archive):
	// the deliverable itself when they are in it, another folder when the
	// operator names one, nil when the messages are not at hand, in which
	// case message_hash is taken as the proof file states it.
	Messages fs.FS
	// Attestations are the files of attestations given with the deliverable
	// (FindAttestations): the signatures of MOA Network on the verification
	// fingerprints of the codes it produced.
	Attestations []AttestationsSource
	// leaves per tree name: index → hash (collected from the proof file)
	leaves map[string]map[int]string
	pieces *msgv.Pieces
}

// Report accumulates the verification outcome.
type Report struct {
	Lines, LinesOK, LinesKO    int
	Trees, TreesOK, TreesKO    int
	Tokens, TokensOK, TokensKO int
	// TokensUntrusted counts, among TokensKO, the tokens whose signature
	// holds but whose signer is not issued under a timestamping authority the
	// verifier trusts; UntrustedSigners names those signers, once each.
	TokensUntrusted    int
	UntrustedSigners   []string
	Stellar, StellarOK int
	// Messages counts the lines that carry a message_hash, when the messages
	// archive is at hand: rebuilt and matching, not matching, absent.
	MessagesChecked                                  bool
	Messages, MessagesOK, MessagesKO, MessagesAbsent int
	// ReceivedOK is true when the files of recu/ and pieces.csv are the ones
	// the opening leaf sealed (meaningful when ReceivedChecked).
	ReceivedChecked, ReceivedOK bool
	// OriginalSHA256 is the fingerprint of the customer's original file,
	// when the opening leaf seals one (opening leaf of version 2); it is
	// stated, not checked: the original file is not part of the bundle.
	OriginalSHA256 string
	// OpeningFormat is the prefix of the opening leaf as read.
	OpeningFormat string
	Problems      []string
	Notes         []string
	// ClosingOK is true when opening.json, closing.json and the hashes of
	// the delivered files all checked (meaningful when a closing exists).
	ClosingOK   bool
	TreeResults []*TreeResult
	// Seal is the electronic seal of rapport.pdf (nil: no report in the
	// bundle). SealFiles counts the files named under the seal that were
	// compared to the bundle; SealOK is false on any seal or file problem.
	Seal      *sealv.Result
	SealFiles int
	SealOK    bool
	// SMS says the campaign was sent by SMS: no message file, the text of
	// each SMS is in preuve.csv. Texts counts the lines that carry a text,
	// TextsOK those whose text is the one the emission leaf seals, in the
	// segments it states.
	SMS            bool
	Texts, TextsOK int
	// OptOuts is what the verification of the opposition found, for a
	// campaign sent by SMS (nil: nothing tells of an opposition list).
	OptOuts *OptOutReport
	// Corrections counts the lines whose outcome was corrected by a later
	// event (a refusal then a delivery, both sealed).
	Corrections int
	// RenewalLines counts the messages that carry a renewed link
	// (preuve-renouvellements.csv), RenewalLinesOK those whose leaves verify.
	RenewalLines, RenewalLinesOK int
	// JournalEvents counts the events of the journal of the campaign
	// (journal-campagne.csv), with or without codes.
	JournalEvents, JournalEventsOK int
	// ResultChecked says resultat.csv was compared with the proven facts
	// (status and date of every line, no line missing on either side, the
	// line count the opening leaf announced); ResultOK says it agreed.
	ResultChecked bool
	ResultRows    int
	ResultOK      bool
	// TokenOrderOK says the tokens follow the order of the trees.
	TokenOrderOK bool
	// Codes is what the verification of codes.csv found (nil: the campaign
	// is not one of confidential codes).
	Codes *CodesReport
}

// TreeResult is what was found for one tree, for the procès-verbal.
type TreeResult struct {
	Name, Stage                     string
	Seq, Leaves                     int
	Root                            string
	RootOK                          bool
	TSAProvider, TSASerial, TSATime string
	TokenNote                       string
	TokenOK                         bool
	// TokenAnchor names the trust anchor the token's certificate chain was
	// verified up to, when TokenOK.
	TokenAnchor   string
	StellarTx     string
	StellarLedger int64
	StellarNote   string
}

// FileHash is a file of the bundle and its SHA-256.
type FileHash struct {
	Name   string // slash-separated path relative to the bundle directory
	Size   int64
	SHA256 string
}

func (r *Report) problem(format string, a ...any) {
	r.Problems = append(r.Problems, fmt.Sprintf(format, a...))
}

// OK reports whether nothing failed.
func (r *Report) OK() bool {
	return r.LinesKO == 0 && r.TreesKO == 0 && r.TokensKO == 0 && r.MessagesKO == 0 && r.MessagesAbsent == 0 && len(r.Problems) == 0
}

// Load reads trees.csv, opening.json and closing.json from fsys; dir names
// the deliverable for the documents.
func Load(fsys fs.FS, dir string) (*Bundle, error) {
	b := &Bundle{FS: fsys, Dir: dir, Trees: map[string]*Tree{}, leaves: map[string]map[int]string{}}
	f, err := fsys.Open("trees.csv")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = ';'
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("trees.csv: %w", err)
	}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("trees.csv: %w", err)
		}
		m := map[string]string{}
		for i, h := range head {
			if i < len(rec) {
				m[h] = rec[i]
			}
		}
		t := &Tree{Name: m["tree"], Stage: m["stage"], Root: m["root"], PrevTree: m["prev_tree"], PrevRoot: m["prev_root"],
			PrevTSASHA: m["prev_tsa_sha256"], TSAFile: m["tsa_file"], TSASHA: m["tsa_sha256"], TSAProvider: m["tsa_provider"], TSASerial: m["tsa_serial"],
			TSATime: m["tsa_time"], StellarTx: m["stellar_tx"], StellarNet: m["stellar_network"], Status: m["status"],
			ClosedAt: m["closed_at"], StellarTime: m["stellar_time"]}
		t.Seq, _ = strconv.Atoi(m["seq"])
		t.LeafCount, _ = strconv.Atoi(m["leaf_count"])
		t.StellarLedger, _ = strconv.ParseInt(m["stellar_ledger"], 10, 64)
		b.Trees[t.Name] = t
	}
	if b.Opening, err = loadRecord(fsys, "opening.json"); err != nil {
		return nil, err
	}
	if fsx.Exists(fsys, "closing.json") {
		if b.Closing, err = loadRecord(fsys, "closing.json"); err != nil {
			return nil, err
		}
	}
	return b, nil
}

func loadRecord(fsys fs.FS, name string) (*Record, error) {
	data, err := fsx.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}
	var r Record
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &r, nil
}

// ReadFile reads a file of the deliverable whole (a token, the report), by
// the name the bundle states, under fsx.MaxBytes.
func (b *Bundle) ReadFile(name string) ([]byte, error) { return fsx.ReadFile(b.FS, name) }

// ForEachRow streams preuve.csv.
func (b *Bundle) ForEachRow(fn func(Row) error) error { return b.forEachRowOf("preuve.csv", fn) }

// forEachRowOf streams a file of the format of preuve.csv.
func (b *Bundle) forEachRowOf(name string, fn func(Row) error) error {
	f, err := b.FS.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = ';'
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return err
	}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		row := Row{}
		for i, h := range head {
			if i < len(rec) {
				row[h] = rec[i]
			}
		}
		if err := fn(row); err != nil {
			return err
		}
	}
}

// CheckRow recomputes the leaves of a row and records their positions.
// It returns the problems found (none when the row is consistent).
func (b *Bundle) CheckRow(row Row) []string {
	var probs []string
	f := b.Format()
	em := leafv.FromMap(f.EmissionPrefix, f.EmissionFields, row)
	if em != row["emission_leaf"] {
		probs = append(probs, "emission leaf differs from the recomputation")
	}
	b.place(row["emission_tree"], row["emission_index"], row["emission_leaf"], &probs)
	if row["delivery_leaf"] != "" {
		de := leafv.FromMap(f.DeliveryPrefix, f.DeliveryFields, row)
		if de != row["delivery_leaf"] {
			probs = append(probs, "delivery leaf differs from the recomputation")
		}
		b.place(row["delivery_tree"], row["delivery_index"], row["delivery_leaf"], &probs)
	}
	if row["correction_leaf"] != "" {
		co := leafv.FromMap(f.DeliveryPrefix, f.DeliveryFields, f.CorrectionFacts(row))
		if co != row["correction_leaf"] {
			probs = append(probs, "correction leaf differs from the recomputation")
		}
		b.place(row["correction_tree"], row["correction_index"], row["correction_leaf"], &probs)
	}
	if f.SMS {
		probs = append(probs, b.SMSTextOf(row).Problems...)
	}
	return probs
}

// correctionFacts returns the row of a campaign sent by email with the
// correction's outcome in place of the first delivery's, under the names the
// delivery leaf hashes (see leafv.DeliveryFields: only delivery_status
// carries the "delivery_" prefix; smtp_code, smtp_response, delivered_at,
// try_count and provider_event_id do not). Until 12/11/2026 the copy used
// "delivery_"+name for all of them, so the recomputation silently kept the
// first delivery's values: it only matched when the correction repeated
// them, and failed on the first correction whose code, response or time
// differed.
func correctionFacts(row Row) Row { return emailFormat.CorrectionFacts(row) }

func (b *Bundle) place(tree, index, hash string, probs *[]string) {
	if tree == "" {
		*probs = append(*probs, "leaf "+short(hash)+" is not in any tree")
		return
	}
	i, err := strconv.Atoi(index)
	if err != nil {
		*probs = append(*probs, "bad leaf index "+index)
		return
	}
	if b.leaves[tree] == nil {
		b.leaves[tree] = map[int]string{}
	}
	if prev, ok := b.leaves[tree][i]; ok && prev != hash {
		*probs = append(*probs, fmt.Sprintf("two different leaves claim %s index %d", tree, i))
	}
	b.leaves[tree][i] = hash
}

// LeavesOf rebuilds the ordered leaves of a tree from what the proof file
// claimed, with the link leaf (or the opening/closing leaf) at index 0.
func (b *Bundle) LeavesOf(t *Tree) ([]string, error) {
	switch t.Stage {
	case "open":
		return []string{leafv.FromMap(b.Opening.Prefix, b.Opening.Fields, b.Opening.Facts)}, nil
	case "close":
		if b.Closing == nil {
			return nil, fmt.Errorf("closing.json missing")
		}
		return []string{leafv.FromMap(b.Closing.Prefix, b.Closing.Fields, b.Closing.Facts)}, nil
	}
	prev := b.Trees[t.PrevTree]
	if prev == nil && t.PrevTree == b.Opening.Tree.Name {
		prev = &Tree{Name: b.Opening.Tree.Name, Seq: 1, Root: b.Opening.Tree.Root, TSAFile: b.Opening.Tree.TSAFile}
	}
	if prev == nil {
		return nil, fmt.Errorf("%s: previous tree %q unknown", t.Name, t.PrevTree)
	}
	if prev.Root != t.PrevRoot {
		return nil, fmt.Errorf("%s: prev_root does not match the root of %s", t.Name, prev.Name)
	}
	tok, err := b.ReadFile(prev.TSAFile)
	if err != nil {
		return nil, fmt.Errorf("%s: token of previous tree: %w", t.Name, err)
	}
	if leafv.SHA256Hex(tok) != t.PrevTSASHA {
		return nil, fmt.Errorf("%s: prev_tsa_sha256 does not match the token file of %s", t.Name, prev.Name)
	}
	leaves := []string{leafv.Hash(leafv.Link, []string{strconv.Itoa(prev.Seq), t.PrevRoot, t.PrevTSASHA})}
	got := b.leaves[t.Name]
	for i := 1; i < t.LeafCount; i++ {
		h, ok := got[i]
		if !ok {
			return nil, fmt.Errorf("%s: leaf %d missing from the proof file", t.Name, i)
		}
		leaves = append(leaves, h)
	}
	if len(got) != t.LeafCount-1 {
		return nil, fmt.Errorf("%s: %d leaves claimed for %d expected", t.Name, len(got), t.LeafCount-1)
	}
	return leaves, nil
}

// Verify runs every check and returns the report.
func (b *Bundle) Verify(ctx context.Context, withStellar bool, horizon string, progress func(string)) (*Report, error) {
	format := b.Format()
	rep := &Report{MessagesChecked: b.Messages != nil && !format.SMS, SMS: format.SMS}
	facts := map[string]provenFact{}
	withCodes := fsx.Exists(b.FS, CodesFile)
	messageHash := map[string]string{}
	// checkMessage compares the message kept for a row with its leaves.
	checkMessage := func(row Row) {
		if rep.MessagesChecked && row["message_hash"] != "" {
			rep.Messages++
			m, err := b.Message(row)
			switch {
			case err == ErrNoMessage:
				rep.MessagesAbsent++
				if len(rep.Problems) < 50 {
					rep.problem("line %s: %v", row["ms_id"], err)
				}
			case err != nil:
				rep.MessagesKO++
				if len(rep.Problems) < 50 {
					rep.problem("line %s: message: %v", row["ms_id"], err)
				}
			case !m.OK():
				rep.MessagesKO++
				if len(rep.Problems) < 50 {
					rep.problem("line %s: message: %s", row["ms_id"], strings.Join(m.Problems, "; "))
				}
			default:
				rep.MessagesOK++
			}
		}
	}
	err := b.ForEachRow(func(row Row) error {
		rep.Lines++
		facts[row["ms_id"]] = format.factOf(row)
		if format.SMS && row["text_hash"] != "" {
			rep.Texts++
			if b.SMSTextOf(row).OK() {
				rep.TextsOK++
			}
		}
		if withCodes {
			messageHash[row["ms_id"]] = row["message_hash"]
		}
		if row["correction_leaf"] != "" {
			rep.Corrections++
		}
		if probs := b.CheckRow(row); len(probs) > 0 {
			rep.LinesKO++
			if len(rep.Problems) < 50 {
				rep.problem("line %s: %s", row["ms_id"], strings.Join(probs, "; "))
			}
		} else {
			rep.LinesOK++
		}
		checkMessage(row)
		if rep.Lines%100000 == 0 && progress != nil {
			progress(fmt.Sprintf("%d lines checked", rep.Lines))
		}
		return nil
	})
	if err != nil {
		return rep, err
	}
	// The leaves of the codes take their place in their trees before the
	// trees are rebuilt.
	// The messages that carry a renewed link are lines added to the campaign
	// after those of the customer's file: their proof has its own file, of
	// the format of preuve.csv, and their leaves sit in the same trees.
	renewalHash := map[string]string{}
	if withCodes && fsx.Exists(b.FS, RenewalsProofFile) {
		err := b.forEachRowOf(RenewalsProofFile, func(row Row) error {
			rep.RenewalLines++
			if _, twice := messageHash[row["ms_id"]]; twice {
				rep.problem("%s: line %s is also a line of preuve.csv", RenewalsProofFile, row["ms_id"])
			}
			renewalHash[row["ms_id"]] = row["message_hash"]
			if probs := b.CheckRow(row); len(probs) > 0 {
				if len(rep.Problems) < 50 {
					rep.problem("%s: line %s: %s", RenewalsProofFile, row["ms_id"], strings.Join(probs, "; "))
				}
			} else {
				rep.RenewalLinesOK++
			}
			checkMessage(row)
			return nil
		})
		if err != nil {
			return rep, err
		}
	}
	b.checkCodes(rep, messageHash, renewalHash)
	b.checkCampaignJournal(rep)
	b.checkOptOuts(rep)
	names := make([]string, 0, len(b.Trees))
	for n := range b.Trees {
		names = append(names, n)
	}
	rank := map[string]int{"open": 0, "emission": 1, "delivery": 2, "secret": 3, "journal": 4, "close": 5}
	sort.Slice(names, func(i, j int) bool {
		a, c := b.Trees[names[i]], b.Trees[names[j]]
		if a.Stage != c.Stage {
			return rank[a.Stage] < rank[c.Stage]
		}
		return a.Seq < c.Seq
	})
	for _, n := range names {
		t := b.Trees[n]
		rep.Trees++
		tr := &TreeResult{Name: t.Name, Stage: t.Stage, Seq: t.Seq, Leaves: t.LeafCount, Root: t.Root, TSAProvider: t.TSAProvider,
			TSASerial: t.TSASerial, StellarTx: t.StellarTx, StellarLedger: t.StellarLedger, TokenNote: "non vérifié", StellarNote: "non interrogée"}
		rep.TreeResults = append(rep.TreeResults, tr)
		leaves, err := b.LeavesOf(t)
		if err != nil {
			rep.TreesKO++
			rep.problem("%v", err)
			continue
		}
		root, err := merklev.Root(leaves)
		if err != nil || root != t.Root {
			rep.TreesKO++
			rep.problem("%s: rebuilt root %s differs from %s", t.Name, short(root), short(t.Root))
			continue
		}
		rep.TreesOK++
		tr.RootOK = true
		b.checkToken(ctx, t, tr, rep, withStellar, horizon)
	}
	b.checkTokenOrder(rep)
	b.checkFormats(rep)
	if b.Closing != nil {
		before := len(rep.Problems)
		b.checkClosing(rep)
		rep.ClosingOK = len(rep.Problems) == before
	}
	b.checkResult(rep, facts)
	if fsx.Exists(b.FS, "rapport.pdf") {
		b.checkSeal(rep)
	}
	switch {
	case format.SMS:
		b.checkReceivedSMS(rep)
	case b.Messages != nil:
		b.checkReceived(rep)
	}
	return rep, nil
}

func (b *Bundle) checkToken(ctx context.Context, t *Tree, tr *TreeResult, rep *Report, withStellar bool, horizon string) {
	if t.TSAFile == "" {
		rep.problem("%s: no token", t.Name)
		tr.TokenNote = "absent"
		return
	}
	rep.Tokens++
	tok, err := b.ReadFile(t.TSAFile)
	if err != nil {
		rep.TokensKO++
		rep.problem("%s: %v", t.Name, err)
		tr.TokenNote = "illisible"
		return
	}
	// trees.csv names the token file with its hash; the sealed report names
	// trees.csv with its hash: this check closes the chain from the seal to
	// the token bytes.
	if t.TSASHA != "" && leafv.SHA256Hex(tok) != t.TSASHA {
		rep.TokensKO++
		rep.problem("%s: tsa_sha256 does not match the token file %s", t.Name, t.TSAFile)
		tr.TokenNote = "empreinte différente de trees.csv"
		return
	}
	res, err := tsav.Verify(tok, t.Root)
	if err == nil {
		tr.TSASerial, tr.TSATime = res.Serial, res.GenTime.UTC().Format("2006-01-02T15:04:05Z")
	}
	switch {
	case err != nil:
		rep.TokensKO++
		rep.problem("%s: token: %v", t.Name, err)
		tr.TokenNote = err.Error()
	case !res.CoversHash:
		rep.TokensKO++
		rep.problem("%s: token covers %s, not the root %s", t.Name, short(res.Imprint), short(t.Root))
		tr.TokenNote = "ne couvre pas la racine"
	case !res.SignatureOK:
		rep.TokensKO++
		rep.problem("%s: token %s", t.Name, res.SignatureNote)
		tr.TokenNote = res.SignatureNote
	case !res.ChainOK:
		// The signature holds, but the signer is not issued under a known
		// timestamping authority: the token proves nothing to a third party.
		rep.TokensKO++
		rep.TokensUntrusted++
		if !slices.Contains(rep.UntrustedSigners, res.Signer) {
			rep.UntrustedSigners = append(rep.UntrustedSigners, res.Signer)
		}
		rep.problem("%s: token signer %q: %s", t.Name, res.Signer, res.ChainNote)
		tr.TokenNote = "autorité non reconnue : " + res.ChainNote
	default:
		rep.TokensOK++
		tr.TokenOK, tr.TokenNote, tr.TokenAnchor = true, "valide, "+res.ChainNote, res.Anchor
	}
	if withStellar && t.StellarTx != "" {
		rep.Stellar++
		r, err := stellarv.Check(ctx, horizon, t.StellarTx, t.Root)
		if err != nil || !r.Successful || !r.MemoOK {
			rep.problem("%s: stellar %s: %v successful=%v memo_ok=%v", t.Name, short(t.StellarTx), err, r != nil && r.Successful, r != nil && r.MemoOK)
			tr.StellarNote = "✗ NON confirmée"
		} else {
			rep.StellarOK++
			tr.StellarNote = "confirmée"
		}
	}
}

// checkSeal verifies the electronic seal of rapport.pdf and the files it
// names in its metadata. A report without a seal is noted, not refused:
// the proof of the bundle does not depend on it. A seal that is present but
// broken, or that names a file whose hash differs, is a problem.
func (b *Bundle) checkSeal(rep *Report) {
	data, err := b.ReadFile("rapport.pdf")
	if err != nil {
		rep.problem("rapport.pdf: %v", err)
		return
	}
	res, err := sealv.Verify(data)
	rep.Seal = res
	if err != nil {
		rep.problem("rapport.pdf: seal: %v", err)
		return
	}
	if !res.Signed {
		rep.Notes = append(rep.Notes, "rapport.pdf : pas de cachet électronique (relevé antérieur au cachet, ou service de cachet absent à la clôture)")
		return
	}
	ok := true
	if !res.SignatureOK {
		rep.problem("rapport.pdf: seal %s", res.SignatureNote)
		ok = false
	}
	if !res.CoversWhole {
		rep.problem("rapport.pdf: the seal does not cover the whole file")
		ok = false
	}
	if res.Timestamp != nil && !res.TimestampOK {
		rep.problem("rapport.pdf: the timestamp token of the seal does not verify (%s)", res.Timestamp.SignatureNote)
		ok = false
	}
	for name, want := range res.Files {
		rep.SealFiles++
		got, _, err := fsx.HashFile(b.FS, name)
		if err != nil {
			rep.problem("rapport.pdf names %s, which is missing from the bundle", name)
			ok = false
			continue
		}
		if got != want {
			rep.problem("rapport.pdf names %s with another hash: the file has changed since the report was sealed", name)
			ok = false
		}
	}
	rep.SealOK = ok
}

// checkFormats refuses an opening or closing record whose prefix is not a
// published one, or whose fields are not the published ones in their order,
// and reads what the opening leaf of version 2 adds.
func (b *Bundle) checkFormats(rep *Report) {
	check := func(file string, r *Record, kinds ...string) bool {
		want, known := leafv.KnownFormat(r.Prefix)
		okKind := false
		for _, k := range kinds {
			okKind = okKind || r.Prefix == k
		}
		switch {
		case !known || !okKind:
			rep.problem("%s: leaf format %q is not one this verifier knows (a more recent version of the verifier may read it)", file, r.Prefix)
			return false
		case !leafv.SameFields(r.Fields, want):
			rep.problem("%s: the fields listed are not those of %s, in their order", file, r.Prefix)
			return false
		}
		return true
	}
	if b.Opening != nil {
		rep.OpeningFormat = b.Opening.Prefix
		if check("opening.json", b.Opening, leafv.Open, leafv.OpenV2, leafv.SMSOpen) && b.Opening.Prefix != leafv.Open {
			orig := b.Opening.Facts["original_sha256"]
			switch {
			case orig == "":
				// A campaign whose original file was not handed in: the field is sealed empty.
			case len(orig) != 64 || strings.Trim(orig, "0123456789abcdef") != "":
				rep.problem("opening.json: original_sha256 is not a SHA-256 in lowercase hexadecimal")
			default:
				rep.OriginalSHA256 = orig
			}
		}
	}
	if b.Closing != nil {
		check("closing.json", b.Closing, leafv.Close)
	}
}

func (b *Bundle) checkClosing(rep *Report) {
	for file, key := range map[string]string{"resultat.csv": "result_sha256", "preuve.csv": "proof_sha256", "trees.csv": "trees_sha256", "rapport.pdf": "report_sha256"} {
		got, _, err := fsx.HashFile(b.FS, file)
		if err != nil {
			rep.problem("closing: %s: %v", file, err)
			continue
		}
		if got != b.Closing.Facts[key] {
			rep.problem("closing: %s has changed since the closing leaf was anchored", file)
		}
	}
	if leafv.FromMap(b.Closing.Prefix, b.Closing.Fields, b.Closing.Facts) != b.Closing.LeafHash {
		rep.problem("closing leaf differs from the recomputation")
	}
	if leafv.FromMap(b.Opening.Prefix, b.Opening.Fields, b.Opening.Facts) != b.Opening.LeafHash {
		rep.problem("opening leaf differs from the recomputation")
	}
}

// CampaignID returns the campaign identifier from the opening record, or "".
func (b *Bundle) CampaignID() string {
	if b.Opening != nil {
		return b.Opening.Facts["campaign_id"]
	}
	if b.Closing != nil {
		return b.Closing.Facts["campaign_id"]
	}
	return ""
}

// FileHashes returns every regular file of the deliverable with its
// SHA-256, sorted by path, skipping the documents msn-verify itself writes
// and the messages and attachments of the messages archive: there may be
// hundreds of thousands, and each is bound to its line by message_hash.
func (b *Bundle) FileHashes() ([]FileHash, error) {
	var out []FileHash
	err := fs.WalkDir(b.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p == MessagesDir || p == PiecesDir {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), "msn-verify-") {
			return nil
		}
		sha, n, err := fsx.HashFile(b.FS, p)
		if err != nil {
			return err
		}
		out = append(out, FileHash{Name: p, Size: n, SHA256: sha})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, err
}

// Tree records (open/close) are not in trees.csv: expose them as trees.
func (b *Bundle) RecordTrees() []*Tree {
	var out []*Tree
	for _, r := range []*Record{b.Opening, b.Closing} {
		if r == nil {
			continue
		}
		out = append(out, &Tree{Name: r.Tree.Name, Stage: r.Kind, Seq: 1, Root: r.Tree.Root, TSAFile: r.Tree.TSAFile,
			TSAProvider: r.Tree.TSAProvider, TSASerial: r.Tree.TSASerial, TSATime: r.Tree.TSATime, StellarTime: r.Tree.StellarTime,
			StellarTx: r.Tree.StellarTx, StellarNet: r.Tree.StellarNet, StellarLedger: r.Tree.StellarLedger, Status: r.Tree.Status, LeafCount: 1})
	}
	return out
}

func short(s string) string {
	if len(s) > 16 {
		return s[:16] + "…"
	}
	return s
}
