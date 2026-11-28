// Command msn-verify checks a Notify deliverable independently of whoever
// sent the campaign and whoever operates the service:
// it rebuilds every message (when the messages archive is at hand) and
// compares it with its line, recomputes every leaf from the proof file,
// rebuilds every tree, opens every timestamp token and, on request, checks
// the Stellar transactions.
// Every run writes a PDF (procès-verbal of a bundle, proof document of a
// line) that records when, where, by whom and on which exact files it ran.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/bundle"
	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/merklev"
	"github.com/mailstone/mailstone-notify-verify/internal/pdfv"
	"github.com/mailstone/mailstone-notify-verify/internal/stellarv"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
)

// version is set at build time (-ldflags "-X main.version=…").
var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "bundle":
		os.Exit(runBundle(os.Args[2:]))
	case "line":
		os.Exit(runLine(os.Args[2:]))
	case "version":
		fmt.Println("msn-verify", version)
	default:
		usage()
	}
}

// reorder puts flags before positionals so "line <dir> <id> --out x" works.
func reorder(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if len(a) > 1 && a[0] == '-' {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") && !isBoolFlag(a) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

func isBoolFlag(a string) bool { return strings.TrimLeft(a, "-") == "stellar" }

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  msn-verify bundle <dir> [--messages DIR] [--stellar] [--horizon URL] [--out proces-verbal.pdf]
  msn-verify line <dir> <ms_id> [--messages DIR] [--eml message.eml] [--stellar] [--horizon URL] [--out preuve.pdf]
  msn-verify version

<dir> is the unzipped proof archive (<campaign>-preuve.zip), not the summary
handed to the decision maker. The messages (messages/, pieces/, recu/) are
read from <dir>, or from the folder named by --messages. With them, every
message is rebuilt and its SHA-256 compared with message_hash; "line" also
writes the exact message (msn-verify-<ms_id>-<date>.eml, or the file named
by --eml).

Each run writes a PDF in the current directory (msn-verify-<id>-<date>.pdf)
unless --out names the file.`)
	os.Exit(2)
}

// load opens the proof folder, and says what to give instead when it is
// handed an archive that was not unzipped, or the summary folder.
func load(dir string) (*bundle.Bundle, error) {
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return nil, fmt.Errorf("%s est un fichier : décompressez l'archive de preuve (<campagne>-preuve.zip) et donnez le dossier obtenu", dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "trees.csv")); os.IsNotExist(err) {
		if _, err := os.Stat(filepath.Join(dir, "LISEZ-MOI.pdf")); err == nil {
			return nil, fmt.Errorf("%s est la synthèse de la campagne : la preuve se vérifie sur l'autre archive, <campagne>-preuve.zip, une fois décompressée", dir)
		}
	}
	return bundle.Load(dir)
}

// execution gathers the facts of this run for the PDF.
func execution(dir string, started time.Time, stellar bool, horizon string) pdfv.Execution {
	host, _ := os.Hostname()
	name := "?"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	args := append([]string{filepath.Base(os.Args[0])}, os.Args[1:]...)
	return pdfv.Execution{Tool: "msn-verify", Version: version, Host: host, User: name, Dir: abs,
		Command: strings.Join(args, " "), Started: started, Finished: time.Now(), Stellar: stellar, Horizon: horizon}
}

func outPath(flag, id string, started time.Time) string {
	if flag != "" {
		return flag
	}
	return fmt.Sprintf("msn-verify-%s-%s.pdf", id, started.Format("20060102-150405"))
}

// addAnchors trusts the timestamping authorities of a PEM file given by the
// operator, in addition to the built-in ones.
func addAnchors(path string) error {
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

func runBundle(args []string) int {
	started := time.Now()
	fs := flag.NewFlagSet("bundle", flag.ExitOnError)
	withStellar := fs.Bool("stellar", false, "check the Stellar transactions on Horizon")
	horizon := fs.String("horizon", "", "Horizon server (default: chosen from the network named in trees.csv)")
	out := fs.String("out", "", "where to write the procès-verbal (default: msn-verify-<campaign>-<date>.pdf here)")
	messages := fs.String("messages", "", "folder of the unzipped messages archive (default: the bundle itself, when it holds messages/)")
	tsaAnchors := fs.String("tsa-anchors", "", "PEM file of additional timestamping authorities to trust (the eIDAS-listed Uanataca authorities are built in)")
	fs.Parse(reorder(args))
	if fs.NArg() != 1 {
		usage()
	}
	if err := addAnchors(*tsaAnchors); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	b, err := load(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	if b.MessagesRoot = b.FindMessages(*messages); *messages != "" && b.MessagesRoot != *messages {
		fmt.Fprintln(os.Stderr, "error:", *messages, "holds no messages/ folder")
		return 2
	}
	for _, t := range b.RecordTrees() {
		b.Trees[t.Name] = t
	}
	*horizon = horizonFor(b, *horizon)
	rep, err := b.Verify(context.Background(), *withStellar, *horizon, func(s string) { fmt.Fprintln(os.Stderr, s) })
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	if rep.MessagesChecked {
		fmt.Printf("messages %d reconstitués · %d conformes à leur ligne · %d non conformes · %d absents\n", rep.Messages, rep.MessagesOK, rep.MessagesKO, rep.MessagesAbsent)
	} else {
		fmt.Println("messages non fournis (archive des messages absente du dossier) : les empreintes message_hash sont prises telles quelles")
	}
	if rep.ReceivedChecked {
		state := "conformes à la feuille d'ouverture"
		if !rep.ReceivedOK {
			state = "NON CONFORMES à la feuille d'ouverture"
		}
		fmt.Println("reçus    fichiers de recu/ et pieces.csv", state)
	}
	fmt.Printf("lignes   %d vérifiées · %d conformes · %d non conformes\n", rep.Lines, rep.LinesOK, rep.LinesKO)
	fmt.Printf("arbres   %d · %d racines reconstruites · %d en échec\n", rep.Trees, rep.TreesOK, rep.TreesKO)
	fmt.Printf("jetons   %d · %d valides et couvrant leur racine · %d en échec\n", rep.Tokens, rep.TokensOK, rep.TokensKO)
	if *withStellar {
		fmt.Printf("stellar  %d transactions · %d confirmées avec le bon mémo\n", rep.Stellar, rep.StellarOK)
	}
	if rep.Seal != nil && rep.Seal.Signed {
		state := "valide"
		if !rep.SealOK {
			state = "EN ÉCHEC"
		}
		when := "sans jeton d'horodatage"
		if t := rep.Seal.SignedAt(); !t.IsZero() {
			when = "horodaté le " + t.Format("2006-01-02 15:04:05 UTC")
		}
		fmt.Printf("cachet   rapport.pdf cacheté par « %s » (%s), %s, %d fichiers nommés sous le cachet · %s\n", rep.Seal.Signer, rep.Seal.Issuer, when, rep.SealFiles, state)
	} else if rep.Seal != nil {
		fmt.Println("cachet   rapport.pdf sans cachet électronique")
	}
	for _, n := range rep.Notes {
		fmt.Println("  ·", n)
	}
	for _, p := range rep.Problems {
		fmt.Println("  ✗", p)
	}
	code := 1
	if rep.OK() {
		fmt.Println("VERDICT  conforme")
		code = 0
	} else {
		fmt.Println("VERDICT  NON CONFORME")
	}

	files, err := b.FileHashes()
	if err != nil {
		fmt.Fprintln(os.Stderr, "procès-verbal:", err)
		return 2
	}
	doc := pdfv.BundleDoc{Campaign: b.CampaignID(), Exec: execution(b.Dir, started, *withStellar, *horizon),
		Lines: rep.Lines, LinesOK: rep.LinesOK, LinesKO: rep.LinesKO, Trees: rep.Trees, TreesOK: rep.TreesOK, TreesKO: rep.TreesKO,
		Tokens: rep.Tokens, TokensOK: rep.TokensOK, TokensKO: rep.TokensKO, Stellar: rep.Stellar, StellarOK: rep.StellarOK,
		ClosingChecked: b.Closing != nil, ClosingOK: rep.ClosingOK, Problems: rep.Problems, OK: rep.OK(),
		MessagesChecked: rep.MessagesChecked, Messages: rep.Messages, MessagesOK: rep.MessagesOK, MessagesKO: rep.MessagesKO, MessagesAbsent: rep.MessagesAbsent,
		ReceivedChecked: rep.ReceivedChecked, ReceivedOK: rep.ReceivedOK}
	if rep.Seal != nil && rep.Seal.Signed {
		doc.Seal = pdfv.SealRow{Present: true, OK: rep.SealOK, Signer: rep.Seal.Signer + " (" + rep.Seal.SignerOrg + ")", Issuer: rep.Seal.Issuer,
			SignedAt: "-", FilesNamed: rep.SealFiles, Note: rep.Seal.SignatureNote}
		if t := rep.Seal.SignedAt(); !t.IsZero() {
			doc.Seal.SignedAt = t.Format("2006-01-02 15:04:05")
		}
		if rep.SealOK {
			doc.Seal.Note = "signature vérifiée sur tout le fichier, jeton d'horodatage valide, fichiers nommés conformes"
		}
	}
	for _, t := range rep.TreeResults {
		doc.TreeRows = append(doc.TreeRows, pdfv.TreeRow{Name: t.Name, Leaves: t.Leaves, Root: t.Root, RootOK: t.RootOK,
			TSAProvider: t.TSAProvider, TSASerial: t.TSASerial, TSATime: t.TSATime, TokenNote: t.TokenNote, TokenOK: t.TokenOK, TokenAnchor: t.TokenAnchor,
			StellarTx: t.StellarTx, StellarLedger: t.StellarLedger, StellarNote: t.StellarNote})
	}
	for _, f := range files {
		doc.Files = append(doc.Files, pdfv.FileRow{Name: f.Name, Size: f.Size, SHA256: f.SHA256})
	}
	path := outPath(*out, short8(doc.Campaign), started)
	if err := pdfv.WriteBundle(path, doc); err != nil {
		fmt.Fprintln(os.Stderr, "procès-verbal:", err)
		return 2
	}
	fmt.Println("procès-verbal", path)
	return code
}

func runLine(args []string) int {
	started := time.Now()
	fs := flag.NewFlagSet("line", flag.ExitOnError)
	var out string
	fs.StringVar(&out, "out", "", "where to write the proof document (default: msn-verify-<ms_id>-<date>.pdf here)")
	fs.StringVar(&out, "pdf", "", "same as --out")
	withStellar := fs.Bool("stellar", false, "check the Stellar transactions on Horizon")
	horizon := fs.String("horizon", "", "Horizon server (default: chosen from the network named in trees.csv)")
	messages := fs.String("messages", "", "folder of the unzipped messages archive (default: the bundle itself, when it holds messages/)")
	emlOut := fs.String("eml", "", "where to write the exact message (default: msn-verify-<ms_id>-<date>.eml here)")
	tsaAnchors := fs.String("tsa-anchors", "", "PEM file of additional timestamping authorities to trust (the eIDAS-listed Uanataca authorities are built in)")
	fs.Parse(reorder(args))
	if fs.NArg() != 2 {
		usage()
	}
	if err := addAnchors(*tsaAnchors); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	dir, msID := fs.Arg(0), fs.Arg(1)
	b, err := load(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	if b.MessagesRoot = b.FindMessages(*messages); *messages != "" && b.MessagesRoot != *messages {
		fmt.Fprintln(os.Stderr, "error:", *messages, "holds no messages/ folder")
		return 2
	}
	for _, t := range b.RecordTrees() {
		b.Trees[t.Name] = t
	}
	*horizon = horizonFor(b, *horizon)
	// Collect every row (the trees of this line need all their leaves).
	var target bundle.Row
	err = b.ForEachRow(func(r bundle.Row) error {
		if probs := b.CheckRow(r); len(probs) > 0 && r["ms_id"] == msID {
			for _, p := range probs {
				fmt.Println("  ✗", p)
			}
		}
		if r["ms_id"] == msID {
			target = r
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 2
	}
	if target == nil {
		fmt.Fprintln(os.Stderr, "line", msID, "not found in preuve.csv")
		return 2
	}
	ok := true
	var leaves []pdfv.Leaf
	used := map[string]bool{"preuve.csv": true, "trees.csv": true, "opening.json": true, "closing.json": true}
	msg := lineMessage(b, target, *emlOut, started)
	ok = ok && (msg.OK || !msg.Provided || !msg.Composed)
	check := func(title, prefix string, fields []string, facts map[string]string, hash, tree, index string) {
		l := pdfv.Leaf{Title: title, Fields: fields, Facts: facts, Hash: hash, Tree: tree}
		l.Index, _ = strconv.Atoi(index)
		recomputed := leafv.FromMap(prefix, fields, facts)
		fmt.Printf("%s\n  feuille     %s  recalcul %s\n", title, hash, verdict(recomputed == hash))
		ok = ok && recomputed == hash
		t := b.Trees[tree]
		if t == nil {
			fmt.Println("  arbre       inconnu:", tree)
			ok = false
			leaves = append(leaves, l)
			return
		}
		all, err := b.LeavesOf(t)
		if err != nil {
			fmt.Println("  arbre      ", err)
			ok = false
			leaves = append(leaves, l)
			return
		}
		root, _ := merklev.Root(all)
		path, _ := merklev.Path(all, l.Index)
		l.Path, l.Root = path, t.Root
		l.PathOK = root == t.Root && merklev.Verify(hash, path, t.Root)
		fmt.Printf("  arbre       %s index %d · racine %s · chemin %d frères %s\n", tree, l.Index, t.Root, len(path), verdict(l.PathOK))
		ok = ok && l.PathOK
		used[filepath.ToSlash(t.TSAFile)] = true
		tok, err := os.ReadFile(filepath.Join(dir, t.TSAFile))
		if err == nil {
			res, err := tsav.Verify(tok, t.Root)
			if err == nil {
				l.TSATime, l.TSASerial, l.TSASign, l.TSAOK = res.GenTime.Format(time.RFC3339), res.Serial, res.SignatureNote+" ("+res.Signer+") · "+res.ChainNote, res.CoversHash && res.SignatureOK && res.ChainOK
				fmt.Printf("  horodatage  %s · série %s · %s · couvre la racine %s · autorité %s %s\n", l.TSATime, res.Serial, res.SignatureNote, verdict(res.CoversHash), res.Anchor, verdict(res.ChainOK))
			} else {
				fmt.Println("  horodatage ", err)
				l.TSASign = err.Error()
			}
		} else {
			fmt.Println("  horodatage  jeton absent:", err)
		}
		ok = ok && l.TSAOK
		if t.StellarTx != "" {
			l.Stellar, l.Ledger = t.StellarTx, t.StellarLedger
			if *withStellar {
				r, err := stellarv.Check(context.Background(), *horizon, t.StellarTx, t.Root)
				if err != nil {
					l.StellarOK = "injoignable: " + err.Error()
				} else if r.Successful && r.MemoOK {
					l.StellarOK = "confirmée, mémo = racine, " + r.CreatedAt.Format(time.RFC3339)
				} else {
					l.StellarOK = "transaction trouvée mais mémo ou statut incorrect"
					ok = false
				}
			} else {
				l.StellarOK = "non interrogée (--stellar)"
			}
			fmt.Printf("  stellar     %s ledger %d · %s\n", t.StellarTx, t.StellarLedger, l.StellarOK)
		}
		leaves = append(leaves, l)
	}
	facts := map[string]string(target)
	check("Feuille d'émission", leafv.Emission, leafv.EmissionFields, facts, target["emission_leaf"], target["emission_tree"], target["emission_index"])
	if target["delivery_leaf"] != "" {
		check("Feuille de remise", leafv.Delivery, leafv.DeliveryFields, facts, target["delivery_leaf"], target["delivery_tree"], target["delivery_index"])
	}
	if target["correction_leaf"] != "" {
		m := map[string]string{}
		for k, v := range target {
			m[k] = v
		}
		m["delivery_status"], m["smtp_code"], m["smtp_response"], m["delivered_at"], m["try_count"], m["provider_event_id"] =
			target["correction_status"], target["correction_smtp_code"], target["correction_smtp_response"], target["correction_delivered_at"], target["correction_try_count"], target["correction_event_id"]
		check("Feuille corrective", leafv.Delivery, leafv.DeliveryFields, m, target["correction_leaf"], target["correction_tree"], target["correction_index"])
	}
	v := "Ligne conforme : feuilles recalculées, racines reconstruites, jetons valides"
	if msg.Provided && msg.Composed {
		v = "Ligne conforme : message reconstitué et identique à son empreinte, feuilles recalculées, racines reconstruites, jetons valides"
	}
	if !ok {
		v = "Ligne NON CONFORME"
	}
	fmt.Println("VERDICT ", v)

	files, err := b.FileHashes()
	if err != nil {
		fmt.Fprintln(os.Stderr, "document:", err)
		return 2
	}
	doc := pdfv.LineDoc{MsID: msID, Campaign: target["campaign_id"], Exec: execution(dir, started, *withStellar, *horizon), Message: msg, Leaves: leaves, Verdict: v, OK: ok}
	for _, f := range files {
		if used[f.Name] {
			doc.Files = append(doc.Files, pdfv.FileRow{Name: f.Name, Size: f.Size, SHA256: f.SHA256})
		}
	}
	path := outPath(out, msID, started)
	if err := pdfv.WriteLine(path, doc); err != nil {
		fmt.Fprintln(os.Stderr, "document:", err)
		return 2
	}
	fmt.Println("document", path)
	if ok {
		return 0
	}
	return 1
}

// lineMessage rebuilds the message of a line from the messages archive,
// compares it with the line, writes the exact message and prints what it
// found. Without the archive, message_hash is taken as the proof file has it.
func lineMessage(b *bundle.Bundle, row bundle.Row, emlOut string, started time.Time) pdfv.MessageDoc {
	doc := pdfv.MessageDoc{Provided: b.MessagesRoot != "", Composed: row["message_hash"] != "", Expected: row["message_hash"]}
	fmt.Println("Message")
	switch {
	case !doc.Composed:
		fmt.Println("  aucun message : la ligne a été écartée avant l'envoi")
		return doc
	case !doc.Provided:
		fmt.Println("  non fourni (archive des messages absente du dossier) : message_hash pris tel qu'inscrit")
		return doc
	}
	m, err := b.Message(row)
	if err != nil {
		doc.Problems = []string{err.Error()}
		fmt.Println("  ✗", err)
		return doc
	}
	doc.Source, doc.Size, doc.SHA256, doc.To, doc.OK, doc.Problems = m.Source, len(m.Raw), m.SHA256, m.Info.To, m.OK(), m.Problems
	for _, p := range m.Info.Pieces {
		doc.Pieces = append(doc.Pieces, pdfv.PieceRow{Name: p.Name, Size: p.Size, SHA256: p.SHA256, Inline: p.Inline})
	}
	fmt.Printf("  reconstitué %s · %d octets · %d pièce(s) jointe(s)\n", m.Source, len(m.Raw), len(m.Info.Pieces))
	same := m.SHA256 == row["message_hash"]
	others := len(m.Problems)
	if !same {
		others--
	}
	fmt.Printf("  empreinte   %s  = message_hash %s\n", m.SHA256, verdict(same))
	fmt.Printf("  destinataire %s · identifiants et pièces conformes à la ligne %s\n", m.Info.To, verdict(others == 0))
	for _, p := range m.Problems {
		fmt.Println("  ✗", p)
	}
	if !same {
		// What was rebuilt is not the message the proof names: it is not
		// written out as if it were.
		fmt.Println("  message     non écrit : ce qui a été reconstitué n'est pas le message que la preuve désigne")
		return doc
	}
	path := emlOut
	if path == "" {
		path = fmt.Sprintf("msn-verify-%s-%s.eml", row["ms_id"], started.Format("20060102-150405"))
	}
	if err := os.WriteFile(path, m.Raw, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "message:", err)
	} else {
		doc.Written = path
		fmt.Println("  message     écrit dans", path)
	}
	return doc
}

func verdict(ok bool) string {
	if ok {
		return "✓"
	}
	return "✗"
}

func short8(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	if s == "" {
		return "bundle"
	}
	return s
}

// horizonFor returns the Horizon server to query: the flag when given, else
// the public one, or the testnet one when the trees say "testnet".
func horizonFor(b *bundle.Bundle, flag string) string {
	if flag != "" {
		return flag
	}
	for _, t := range b.Trees {
		if t.StellarNet == "testnet" {
			return "https://horizon-testnet.stellar.org"
		}
	}
	return "https://horizon.stellar.org"
}
