package verify

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/bundle"
	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/merklev"
	"github.com/mailstone/mailstone-notify-verify/internal/pdfv"
	"github.com/mailstone/mailstone-notify-verify/internal/stellarv"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
)

// ErrLineNotFound: no row of preuve.csv carries the identifier.
var ErrLineNotFound = errors.New("line not found in preuve.csv")

// LineOptions of VerifyLine.
type LineOptions struct {
	Options
	// WriteEML writes the exact message when it was rebuilt and matches
	// message_hash, to EMLOut, or to msn-verify-<ms_id>-<date>.eml in the
	// current directory when EMLOut is empty.
	WriteEML bool
	EMLOut   string
}

// LineResult is the outcome of the verification of one line.
type LineResult struct {
	MsID    string
	Row     bundle.Row
	Leaves  []pdfv.Leaf
	Message pdfv.MessageDoc
	// SMS is the text of the line, for a campaign sent by SMS (Message is
	// then empty: an SMS has no message file).
	SMS *pdfv.SMSDoc
	// Link is the account of the confidential link of the line, nil when
	// the campaign carries no code.
	Link     *pdfv.LinkDoc
	OK       bool
	Verdict  string
	Doc      pdfv.LineDoc // the proof document of the line, ready to write
	Started  time.Time
	Finished time.Time
	// Trace is the account of the verification, in order: what the command
	// prints. Warnings are the incidents that did not stop it (a message
	// file that could not be written).
	Trace    []string
	Warnings []string
}

func (r *LineResult) say(format string, a ...any) {
	r.Trace = append(r.Trace, fmt.Sprintf(format, a...))
}

// VerifyLine verifies one line of the proof archive: its message when the
// messages are at hand, each of its leaves (emission, delivery, correction,
// then for a confidential link its deposit, every event of the reading
// journal about it and its renewals), the tree of each leaf, the token of
// each tree and, on request, the Stellar transaction.
func (w *Workspace) VerifyLine(ctx context.Context, msID string, opts LineOptions) (*LineResult, error) {
	if w.Kind != Proof {
		return nil, ErrNotProof
	}
	b := w.Bundle
	res := &LineResult{MsID: msID, Started: time.Now(), OK: true}
	horizon := w.horizon(opts.Options)
	// Every row is read: the trees of this line need all their leaves.
	err := b.ForEachRow(func(r bundle.Row) error {
		if probs := b.CheckRow(r); len(probs) > 0 && r["ms_id"] == msID {
			for _, p := range probs {
				res.say("  ✗ %s", p)
			}
		}
		if r["ms_id"] == msID {
			res.Row = r
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if res.Row == nil {
		return nil, fmt.Errorf("line %s: %w", msID, ErrLineNotFound)
	}
	// The trees also hold the leaves that preuve.csv does not carry.
	if err := b.PlaceExtras(); err != nil {
		return nil, err
	}
	target := res.Row
	used := map[string]bool{"preuve.csv": true, "trees.csv": true, "opening.json": true, "closing.json": true}
	format := b.Format()
	if format.SMS {
		res.SMS = lineSMS(res, b, target)
		res.OK = res.OK && res.SMS.OK
	} else {
		res.Message = w.lineMessage(res, "Message", target, opts.WriteEML, opts.EMLOut)
		res.OK = res.OK && (res.Message.OK || !res.Message.Provided || !res.Message.Composed)
	}
	facts := map[string]string(target)
	w.checkLeaf(ctx, res, used, horizon, opts.Options, "Feuille d'émission", "emission", format.EmissionPrefix, format.EmissionFields, facts, target["emission_leaf"], target["emission_tree"], target["emission_index"])
	if target["delivery_leaf"] != "" {
		w.checkLeaf(ctx, res, used, horizon, opts.Options, "Feuille de remise", "delivery", format.DeliveryPrefix, format.DeliveryFields, facts, target["delivery_leaf"], target["delivery_tree"], target["delivery_index"])
	}
	if target["correction_leaf"] != "" {
		w.checkLeaf(ctx, res, used, horizon, opts.Options, "Feuille corrective", "correction", format.DeliveryPrefix, format.DeliveryFields, format.CorrectionFacts(target), target["correction_leaf"], target["correction_tree"], target["correction_index"])
	}
	if err := w.lineCodes(ctx, res, used, horizon, opts.Options); err != nil {
		return nil, err
	}
	res.Verdict = "Ligne conforme : feuilles recalculées, racines reconstruites, jetons valides"
	if res.Message.Provided && res.Message.Composed {
		res.Verdict = "Ligne conforme : message reconstitué et identique à son empreinte, feuilles recalculées, racines reconstruites, jetons valides"
	}
	if res.SMS != nil && res.SMS.Composed {
		res.Verdict = "Ligne conforme : texte du SMS identique à son empreinte, feuilles recalculées, racines reconstruites, jetons valides"
	}
	if res.Link != nil {
		res.Verdict += ", dépôt et lecture du lien confidentiel vérifiés"
	}
	if !res.OK {
		res.Verdict = "Ligne NON CONFORME"
	}
	res.say("VERDICT  %s", res.Verdict)

	files, err := b.FileHashes()
	if err != nil {
		return res, fmt.Errorf("document: %w", err)
	}
	res.Finished = time.Now()
	res.Doc = pdfv.LineDoc{MsID: msID, Campaign: target["campaign_id"], Exec: execution(w, res.Started, res.Finished, opts.Options, horizon),
		Message: res.Message, SMS: res.SMS, Link: res.Link, Leaves: res.Leaves, Verdict: res.Verdict, OK: res.OK}
	for _, f := range files {
		if used[f.Name] {
			res.Doc.Files = append(res.Doc.Files, pdfv.FileRow{Name: f.Name, Size: f.Size, SHA256: f.SHA256})
		}
	}
	return res, nil
}

// WriteDocument writes the proof document of the line.
func (r *LineResult) WriteDocument(path string) error {
	return pdfv.WriteLine(path, r.Doc)
}

// DefaultDocumentName is the file written when the caller names none.
func (r *LineResult) DefaultDocumentName() string {
	return DefaultOutName(r.MsID, r.Started, "pdf")
}

// checkLeaf recomputes one leaf, places it in its tree, opens the token of
// the tree and, on request, checks the Stellar transaction.
func (w *Workspace) checkLeaf(ctx context.Context, res *LineResult, used map[string]bool, horizon string, opts Options,
	title, kind, prefix string, fields []string, facts map[string]string, hash, tree, index string) {
	b := w.Bundle
	l := pdfv.Leaf{Title: title, Kind: kind, Fields: fields, Facts: facts, Hash: hash, Tree: tree}
	l.Index, _ = strconv.Atoi(index)
	recomputed := leafv.FromMap(prefix, fields, facts)
	l.HashOK = recomputed == hash
	res.say("%s\n  feuille     %s  recalcul %s", title, hash, mark(recomputed == hash))
	res.OK = res.OK && recomputed == hash
	t := b.Trees[tree]
	if t == nil {
		res.say("  arbre       inconnu: %s", tree)
		res.OK = false
		res.Leaves = append(res.Leaves, l)
		return
	}
	all, err := b.LeavesOf(t)
	if err != nil {
		res.say("  arbre       %v", err)
		res.OK = false
		res.Leaves = append(res.Leaves, l)
		return
	}
	root, _ := merklev.Root(all)
	path, _ := merklev.Path(all, l.Index)
	l.Path, l.Root, l.LeafCount = path, t.Root, len(all)
	l.Nodes, _ = merklev.Nodes(all, l.Index)
	l.PathOK = root == t.Root && merklev.Verify(hash, path, t.Root)
	res.say("  arbre       %s index %d · racine %s · chemin %d frères %s", tree, l.Index, t.Root, len(path), mark(l.PathOK))
	res.OK = res.OK && l.PathOK
	used[filepath.ToSlash(t.TSAFile)] = true
	tok, err := b.ReadFile(t.TSAFile)
	if err == nil {
		r, err := tsav.Verify(tok, t.Root)
		if err == nil {
			l.TSATime, l.TSASerial, l.TSASign, l.TSAOK = r.GenTime.Format(time.RFC3339), r.Serial, r.SignatureNote+" ("+r.Signer+") · "+r.ChainNote, r.CoversHash && r.SignatureOK && r.ChainOK
			res.say("  horodatage  %s · série %s · %s · couvre la racine %s · autorité %s %s", l.TSATime, r.Serial, r.SignatureNote, mark(r.CoversHash), r.Anchor, mark(r.ChainOK))
		} else {
			res.say("  horodatage  %v", err)
			l.TSASign = err.Error()
		}
	} else {
		res.say("  horodatage  jeton absent: %v", err)
	}
	res.OK = res.OK && l.TSAOK
	if t.StellarTx != "" {
		l.Stellar, l.Ledger = t.StellarTx, t.StellarLedger
		if opts.Stellar {
			r, err := stellarv.Check(ctx, horizon, t.StellarTx, t.Root)
			if err != nil {
				l.StellarOK = "injoignable: " + err.Error()
			} else if r.Successful && r.MemoOK {
				l.StellarOK = "confirmée, mémo = racine, " + r.CreatedAt.Format(time.RFC3339)
			} else {
				l.StellarOK = "transaction trouvée mais mémo ou statut incorrect"
				res.OK = false
			}
		} else {
			l.StellarOK = "non interrogée (--stellar)"
		}
		res.say("  stellar     %s ledger %d · %s", t.StellarTx, t.StellarLedger, l.StellarOK)
	}
	res.Leaves = append(res.Leaves, l)
}

// lineSMS checks the text of a line sent by SMS against its emission leaf.
func lineSMS(res *LineResult, b *bundle.Bundle, row bundle.Row) *pdfv.SMSDoc {
	t := b.SMSTextOf(row)
	doc := &pdfv.SMSDoc{Composed: t.Composed, Recipient: row["recipient_phone"], Sender: row["sender"], Text: t.Text, SHA256: t.SHA256,
		Expected: t.Expected, Segments: t.Segments, Stated: t.Stated, OK: t.OK(), Problems: t.Problems}
	res.say("Texte du SMS")
	if !t.Composed {
		res.say("  aucun texte : la ligne a été écartée avant l'envoi")
	} else {
		res.say("  texte       %q", t.Text)
		res.say("  empreinte   %s  = text_hash %s", t.SHA256, mark(t.SHA256 == t.Expected))
		res.say("  segments    %d recomptés · %s scellés · émetteur %s", t.Segments, t.Stated, row["sender"])
	}
	for _, p := range t.Problems {
		res.say("  ✗ %s", p)
	}
	return doc
}

// lineMessage rebuilds the message of a line from the messages archive,
// compares it with the line and writes the exact message when asked. It
// serves the message of the line and the one of each renewed link.
// Without the archive, message_hash is taken as the proof file has it.
func (w *Workspace) lineMessage(res *LineResult, title string, row bundle.Row, write bool, emlOut string) pdfv.MessageDoc {
	b := w.Bundle
	doc := pdfv.MessageDoc{Provided: b.Messages != nil, Composed: row["message_hash"] != "", Expected: row["message_hash"]}
	res.say("%s", title)
	switch {
	case !doc.Composed:
		res.say("  aucun message : la ligne a été écartée avant l'envoi")
		return doc
	case !doc.Provided:
		res.say("  non fourni (archive des messages absente du dossier) : message_hash pris tel qu'inscrit")
		return doc
	}
	m, err := b.Message(row)
	if err != nil {
		doc.Problems = []string{err.Error()}
		res.say("  ✗ %v", err)
		return doc
	}
	doc.Source, doc.Size, doc.SHA256, doc.To, doc.OK, doc.Problems = m.Source, len(m.Raw), m.SHA256, m.Info.To, m.OK(), m.Problems
	for _, p := range m.Info.Pieces {
		doc.Pieces = append(doc.Pieces, pdfv.PieceRow{Name: p.Name, Size: p.Size, SHA256: p.SHA256, Inline: p.Inline})
	}
	res.say("  reconstitué %s · %d octets · %d pièce(s) jointe(s)", m.Source, len(m.Raw), len(m.Info.Pieces))
	same := m.SHA256 == row["message_hash"]
	others := len(m.Problems)
	if !same {
		others--
	}
	res.say("  empreinte   %s  = message_hash %s", m.SHA256, mark(same))
	res.say("  destinataire %s · identifiants et pièces conformes à la ligne %s", m.Info.To, mark(others == 0))
	for _, p := range m.Problems {
		res.say("  ✗ %s", p)
	}
	if !same {
		// What was rebuilt is not the message the proof names: it is not
		// written out as if it were.
		res.say("  message     non écrit : ce qui a été reconstitué n'est pas le message que la preuve désigne")
		return doc
	}
	if !write {
		return doc
	}
	path := emlOut
	if path == "" {
		path = DefaultOutName(row["ms_id"], res.Started, "eml")
	}
	if err := os.WriteFile(path, m.Raw, 0o644); err != nil {
		res.Warnings = append(res.Warnings, "message: "+err.Error())
	} else {
		doc.Written = path
		res.say("  message     écrit dans %s", path)
	}
	return doc
}
