package verify

import (
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mailstone/mailstone-notify-verify/internal/testbundle"
)

// A campaign of confidential codes: every deposit and every reading event is
// recomputed, placed in its tree, and the events are checked against the key
// of the reading journal.
func TestCodesBundleIsCompliant(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 4, Codes: true})
	res := verifySynthetic(t, b.Dir)
	rep := res.Report
	if !res.OK() {
		t.Fatalf("not compliant: %v\n%s", rep.Problems, strings.Join(res.Summary, "\n"))
	}
	c := rep.Codes
	if c == nil || !c.OK || c.Deposits != 4 || c.DepositsOK != 4 || c.Readings != 5 || c.ReadingsOK != 5 || c.LinksRead != 2 ||
		c.ByEvent["read"] != 2 || c.ByEvent["dropped"] != 2 || c.ByEvent["refused_consumed"] != 1 || len(c.JournalKey) != 64 {
		t.Fatalf("codes %+v", c)
	}
	if rep.Trees != 6 || rep.TreesOK != 6 || rep.Tokens != 6 || rep.TokensOK != 6 {
		t.Fatalf("trees %d/%d tokens %d/%d", rep.TreesOK, rep.Trees, rep.TokensOK, rep.Tokens)
	}
	if !res.Doc.CodesChecked || !res.Doc.CodesOK || res.Doc.CodeDeposits != 4 || res.Doc.CodeReadings != 5 || res.Doc.CodeLinksRead != 2 {
		t.Fatalf("procès-verbal %+v", res.Doc)
	}
	if c.ByContent["code"] != 3 || c.ByContent["both"] != 1 {
		t.Fatalf("contents %v", c.ByContent)
	}
	if s := strings.Join(res.Summary, "\n"); !strings.Contains(s, "codes    4 dépôts · 5 événements de lecture · 2 liens lus") ||
		!strings.Contains(s, "3 code seul, 0 document seul, 1 code et document") {
		t.Fatalf("summary without the codes:\n%s", s)
	}
	// A bundle without codes says nothing about them.
	plain := verifySynthetic(t, buildSynthetic(t, testbundle.Options{Lines: 3}).Dir)
	if !plain.OK() || plain.Report.Codes != nil || plain.Doc.CodesChecked || strings.Contains(strings.Join(plain.Summary, "\n"), "codes") {
		t.Fatalf("an ordinary bundle speaks of codes: %+v\n%s", plain.Report.Codes, strings.Join(plain.Summary, "\n"))
	}
}

// Links whose code is produced at the reading: their deposits hold no code
// and no document, and the summary says so.
func TestGeneratedCodes(t *testing.T) {
	res := verifySynthetic(t, buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true, Generated: true}).Dir)
	if !res.OK() {
		t.Fatalf("not compliant: %v\n%s", res.Report.Problems, strings.Join(res.Summary, "\n"))
	}
	if c := res.Report.Codes; c == nil || c.ByContent["generated"] != 3 || len(c.ByContent) != 1 {
		t.Fatalf("contents %+v", c)
	}
	if s := strings.Join(res.Summary, "\n"); !strings.Contains(s, "3 liens dont le code est créé à la lecture") {
		t.Fatalf("summary without the generated codes:\n%s", s)
	}
}

// codesRows reads codes.csv as its header and its rows.
func codesRows(t *testing.T, dir string) (header []string, rows [][]string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "codes.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	header = strings.Split(lines[0], ";")
	for _, l := range lines[1:] {
		rows = append(rows, strings.Split(l, ";"))
	}
	return header, rows
}

func writeCodes(t *testing.T, dir string, header []string, rows [][]string) {
	t.Helper()
	out := strings.Join(header, ";") + "\n"
	for _, r := range rows {
		out += strings.Join(r, ";") + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "codes.csv"), []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCodesBundleTamperedIsRefused(t *testing.T) {
	col := func(header []string, name string) int {
		for i, h := range header {
			if h == name {
				return i
			}
		}
		t.Fatalf("no column %s", name)
		return -1
	}
	// edit changes one cell of the first row of a kind.
	edit := func(kind, column string, change func(string) string) func(*testbundle.Bundle) {
		return func(b *testbundle.Bundle) {
			header, rows := codesRows(t, b.Dir)
			k, c := col(header, "kind"), col(header, column)
			for _, r := range rows {
				if r[k] == kind {
					r[c] = change(r[c])
					break
				}
			}
			writeCodes(t, b.Dir, header, rows)
		}
	}
	flip := func(s string) string {
		if s[0] == '0' {
			return "1" + s[1:]
		}
		return "0" + s[1:]
	}
	cases := []struct {
		name   string
		alter  func(b *testbundle.Bundle)
		expect string
	}{
		{"l'empreinte du code scellé d'un dépôt", edit("deposit", "sealed_sha256", flip), "leaf"},
		{"ce que porte un lien", edit("deposit", "content", func(string) string { return "document" }), "leaf"},
		{"l'empreinte du document remis", edit("deposit", "document_sha256", flip), "leaf"},
		{"la taille du chiffré déposé", edit("deposit", "sealed_size", func(string) string { return "12" }), "leaf"},
		{"le destinataire d'un dépôt", edit("deposit", "recipient_email", func(string) string { return "autre@dest.example.test" }), "leaf"},
		{"la nature d'un événement", edit("reading", "event_kind", func(string) string { return "refused_consumed" }), "leaf"},
		{"la signature d'un événement", edit("reading", "journal_sig", flip), "signature"},
		{"un événement forgé avec une autre clé", func(b *testbundle.Bundle) {
			_, other, _ := ed25519.GenerateKey(nil)
			header, rows := codesRows(t, b.Dir)
			k, h, s := col(header, "kind"), col(header, "journal_event_hash"), col(header, "journal_sig")
			for _, r := range rows {
				if r[k] == "reading" {
					sum, _ := hex.DecodeString(r[h])
					r[s] = hex.EncodeToString(ed25519.Sign(other, sum))
					break
				}
			}
			writeCodes(t, b.Dir, header, rows)
		}, "signature"},
		{"une lecture retirée", func(b *testbundle.Bundle) {
			header, rows := codesRows(t, b.Dir)
			k := col(header, "kind")
			for i, r := range rows {
				if r[k] == "reading" {
					rows = append(rows[:i], rows[i+1:]...)
					break
				}
			}
			writeCodes(t, b.Dir, header, rows)
		}, "secret-2"},
		{"un dépôt retiré", func(b *testbundle.Bundle) {
			header, rows := codesRows(t, b.Dir)
			writeCodes(t, b.Dir, header, rows[:len(rows)-6])
		}, "without a deposit"},
		{"une lecture de trop", func(b *testbundle.Bundle) {
			header, rows := codesRows(t, b.Dir)
			k, e := col(header, "kind"), col(header, "event_kind")
			for _, r := range rows {
				if r[k] == "reading" && r[e] == "read" {
					rows = append(rows, append([]string(nil), r...))
					break
				}
			}
			writeCodes(t, b.Dir, header, rows)
		}, "codes.csv"},
		{"la clé du journal remplacée", func(b *testbundle.Bundle) {
			pub, _, _ := ed25519.GenerateKey(nil)
			tamper(t, filepath.Join(b.Dir, "codes.json"), func(d []byte) []byte {
				return []byte(strings.Replace(string(d), hex.EncodeToString(b.JournalKey.Public().(ed25519.PublicKey)), hex.EncodeToString(pub), 1))
			})
		}, "journal_key"},
		{"codes.csv retiré", func(b *testbundle.Bundle) { os.Remove(filepath.Join(b.Dir, "codes.csv")) }, "secret-1"},
		{"codes.json retiré", func(b *testbundle.Bundle) { os.Remove(filepath.Join(b.Dir, "codes.json")) }, "codes.json"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true})
			c.alter(b)
			res := verifySynthetic(t, b.Dir)
			if res.OK() {
				t.Fatalf("tampered bundle accepted")
			}
			if !strings.Contains(strings.Join(res.Report.Problems, "\n"), c.expect) {
				t.Fatalf("problems %v do not mention %q", res.Report.Problems, c.expect)
			}
		})
	}
}

// A link was renewed: the order of the renewal, the deposit of the new link
// and the message that carries it are verified, and the journal of the
// campaign is a chain found in the trees of the codes.
func TestRenewalAndCampaignJournalAreVerified(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 4, Codes: true, Renewal: true})
	res := verifySynthetic(t, b.Dir)
	rep := res.Report
	if !res.OK() {
		t.Fatalf("not compliant: %v\n%s", rep.Problems, strings.Join(res.Summary, "\n"))
	}
	c := rep.Codes
	if c == nil || !c.OK || c.Deposits != 5 || c.DepositsOK != 5 || c.Renewals != 1 || c.RenewalsOK != 1 || c.Events != 5 || c.EventsOK != 5 ||
		rep.RenewalLines != 1 || rep.RenewalLinesOK != 1 || rep.Lines != 4 {
		t.Fatalf("codes %+v, renewal lines %d/%d, lines %d", c, rep.RenewalLinesOK, rep.RenewalLines, rep.Lines)
	}
	if rep.Messages != 5 || rep.MessagesOK != 5 {
		t.Fatalf("messages %d/%d: the message of the renewed link is one of them", rep.MessagesOK, rep.Messages)
	}
	if rep.Trees != 8 || rep.TreesOK != 8 {
		t.Fatalf("trees %d/%d", rep.TreesOK, rep.Trees)
	}
	if s := strings.Join(res.Summary, "\n"); !strings.Contains(s, "liens renouvelés : 1 ordres de renouvellement, 1 conformes ; 1 messages de nouveau lien, 1 conformes") ||
		!strings.Contains(s, "journal  5 événements de campagne chaînés · 5 conformes") {
		t.Fatalf("summary without the renewal or the journal:\n%s", s)
	}
	if res.Doc.CodeRenewals != 1 || res.Doc.CodeRenewalLinesOK != 1 || res.Doc.CampaignEvents != 5 || res.Doc.CampaignEventsOK != 5 {
		t.Fatalf("procès-verbal %+v", res.Doc)
	}
	// Without a renewal the journal is still there, and nothing speaks of renewals.
	plain := verifySynthetic(t, buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true}).Dir)
	if !plain.OK() || plain.Report.Codes.Events != 3 || plain.Report.Codes.Renewals != 0 || strings.Contains(strings.Join(plain.Summary, "\n"), "renouvel") {
		t.Fatalf("bundle without a renewal: %+v\n%s", plain.Report.Codes, strings.Join(plain.Summary, "\n"))
	}
}

func TestRenewalOrJournalTamperedIsRefused(t *testing.T) {
	// rewrite changes the rows of a file of the bundle (header kept).
	rewrite := func(file string, change func(header []string, rows [][]string) [][]string) func(*testbundle.Bundle) {
		return func(b *testbundle.Bundle) {
			path := filepath.Join(b.Dir, file)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
			header := strings.Split(lines[0], ";")
			var rows [][]string
			for _, l := range lines[1:] {
				rows = append(rows, strings.Split(l, ";"))
			}
			out := lines[0] + "\n"
			for _, r := range change(header, rows) {
				out += strings.Join(r, ";") + "\n"
			}
			if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	col := func(header []string, name string) int {
		for i, h := range header {
			if h == name {
				return i
			}
		}
		t.Fatalf("no column %s", name)
		return -1
	}
	// set changes one cell of the first row whose column where holds is.
	set := func(file, where, is, column, value string) func(*testbundle.Bundle) {
		return rewrite(file, func(header []string, rows [][]string) [][]string {
			for _, r := range rows {
				if r[col(header, where)] == is {
					r[col(header, column)] = value
					break
				}
			}
			return rows
		})
	}
	cases := []struct {
		name   string
		alter  func(b *testbundle.Bundle)
		expect string
	}{
		{"l'auteur d'un renouvellement", set("codes.csv", "kind", "renewal", "requested_by", "mallory"), "renewal leaf"},
		{"l'avis au destinataire", set("codes.csv", "kind", "renewal", "notice", "sms"), "renewal leaf"},
		{"l'ordre de renouvellement retiré", rewrite("codes.csv", func(h []string, rows [][]string) [][]string {
			var out [][]string
			for _, r := range rows {
				if r[col(h, "kind")] != "renewal" {
					out = append(out, r)
				}
			}
			return out
		}), "secret-2"},
		{"la preuve du message du nouveau lien retirée", func(b *testbundle.Bundle) { os.Remove(filepath.Join(b.Dir, "preuve-renouvellements.csv")) }, "emission-2"},
		{"le message du nouveau lien modifié", set("preuve-renouvellements.csv", "relay", "tem", "recipient_email", "autre@dest.example.test"), "preuve-renouvellements.csv"},
		{"l'auteur d'un événement du journal", set("journal-campagne.csv", "event", "start", "actor", "mallory"), "journal-campagne.csv"},
		{"un refus effacé du journal", rewrite("journal-campagne.csv", func(h []string, rows [][]string) [][]string {
			var out [][]string
			for _, r := range rows {
				if r[col(h, "outcome")] != "failed" {
					out = append(out, r)
				}
			}
			return out
		}), "does not chain"},
		{"un refus maquillé en succès", set("journal-campagne.csv", "outcome", "failed", "outcome", "done"), "journal-campagne.csv"},
		{"deux événements intervertis", rewrite("journal-campagne.csv", func(h []string, rows [][]string) [][]string {
			rows[0], rows[1] = rows[1], rows[0]
			return rows
		}), "does not chain"},
		{"le journal retiré", func(b *testbundle.Bundle) { os.Remove(filepath.Join(b.Dir, "journal-campagne.csv")) }, "secret-1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true, Renewal: true})
			c.alter(b)
			res := verifySynthetic(t, b.Dir)
			if res.OK() {
				t.Fatalf("tampered bundle accepted")
			}
			if !strings.Contains(strings.Join(res.Report.Problems, "\n"), c.expect) {
				t.Fatalf("problems %v do not mention %q", res.Report.Problems, c.expect)
			}
		})
	}
}

// A campaign without codes has its journal too: its events are leaves of
// trees of the stage "journal", recomputed and chained. An event removed
// breaks the chain and its tree.
func TestCampaignJournalWithoutCodes(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 3, Journal: true})
	res := verifySynthetic(t, b.Dir)
	if !res.OK() {
		t.Fatalf("not compliant: %v\n%s", res.Report.Problems, strings.Join(res.Summary, "\n"))
	}
	if res.Report.Codes != nil || res.Report.JournalEvents != 5 || res.Report.JournalEventsOK != 5 {
		t.Fatalf("journal: %d events, %d compliant, codes %+v", res.Report.JournalEvents, res.Report.JournalEventsOK, res.Report.Codes)
	}
	if s := strings.Join(res.Summary, "\n"); !strings.Contains(s, "5 événements de campagne chaînés") {
		t.Fatalf("summary without the journal:\n%s", s)
	}

	path := filepath.Join(b.Dir, "journal-campagne.csv")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	// The closing asked by the client disappears from the journal.
	cut := append(append([]string{}, lines[:4]...), lines[5:]...)
	if err := os.WriteFile(path, []byte(strings.Join(cut, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = verifySynthetic(t, b.Dir)
	probs := strings.Join(res.Report.Problems, "\n")
	if res.OK() || !strings.Contains(probs, "does not chain to the event before it") || !strings.Contains(probs, "journal-1") {
		t.Fatalf("an event removed from the journal was accepted:\n%s", probs)
	}
}
