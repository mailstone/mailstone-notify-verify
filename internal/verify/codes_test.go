package verify

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mailstone/mailstone-notify-verify/internal/moav"
	"github.com/mailstone/mailstone-notify-verify/internal/testbundle"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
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

// attestedSummary is what the summary says when every fingerprint deposited is attested.
const attestedSummary = "attestations du réseau : 2 empreintes présentées, 2 attestées par le groupe pour l'identité de leur dépôt ; toutes les empreintes déposées sont couvertes"

// The attestations of the network on the verification fingerprints: without
// the file of the issuer the verifier says they were not checked; with it,
// each signature of the group is verified for the identity of the deposit.
func TestAttestationsOfTheNetwork(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true, Generated: true})
	res := verifySynthetic(t, b.Dir)
	c := res.Report.Codes
	if !res.OK() || c.Generated != 3 || c.Fingerprints != 2 || c.AttestationsChecked || len(c.GroupKey) != 64 {
		t.Fatalf("without the file: %+v %v", c, res.Report.Problems)
	}
	if s := strings.Join(res.Summary, "\n"); !strings.Contains(s, "attestations du réseau : contrôle facultatif non demandé (2 empreintes de vérification déposées") ||
		!strings.Contains(s, "groupe : clé ajoutée par l'opérateur (groupe d'essai), non intégrée à l'outil (SHA-256 de la clé : "+c.GroupKey+")") {
		t.Fatalf("summary without the file:\n%s", s)
	}

	// The file put in the folder is found and checked.
	if err := os.WriteFile(filepath.Join(b.Dir, "attestations-20261209.json"), b.Attestations, 0o644); err != nil {
		t.Fatal(err)
	}
	res = verifySynthetic(t, b.Dir)
	c = res.Report.Codes
	if !res.OK() || !c.AttestationsChecked || c.AttestationFiles != 1 || c.Attestations != 2 || c.AttestationsOK != 2 || c.AttestationsMissing != 0 {
		t.Fatalf("with the file: %+v %v", c, res.Report.Problems)
	}
	if s := strings.Join(res.Summary, "\n"); !strings.Contains(s, attestedSummary) {
		t.Fatalf("summary with the file:\n%s", s)
	}
	if !res.Doc.AttestationsChecked || res.Doc.Attestations != 2 || res.Doc.AttestationsOK != 2 {
		t.Fatalf("procès-verbal: %+v", res.Doc)
	}
	// The same lines in a second file are checked once.
	if err := os.WriteFile(filepath.Join(b.Dir, "attestations-20261210.json"), b.Attestations, 0o644); err != nil {
		t.Fatal(err)
	}
	if res = verifySynthetic(t, b.Dir); !res.OK() || res.Report.Codes.Attestations != 2 || res.Report.Codes.AttestationFiles != 2 {
		t.Fatalf("the same file twice: %+v %v", res.Report.Codes, res.Report.Problems)
	}
}

// The readable file of fingerprints the issuer loads into their system
// carries the link and the signature of the group: the verifier checks it as
// it checks the file of attestations, and refuses a fingerprint that is not
// the one the group signed.
func TestFingerprintsCSVOfTheIssuer(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true, Generated: true})
	var d attestationsDoc
	if err := json.Unmarshal(b.Attestations, &d); err != nil {
		t.Fatal(err)
	}
	write := func(change func(i int, fp string) string) {
		rows := "\xef\xbb\xbfligne;reference;destinataire;empreinte;etat;link_id;attestation\r\n"
		for i, l := range d.Lines {
			rows += fmt.Sprintf("%v;REF-%d;\"x@example.test\";%s;valide;%s;%s\r\n", l["line"], i, change(i, l["fingerprint"].(string)), l["link_id"], l["attestation"])
		}
		if err := os.WriteFile(filepath.Join(b.Dir, "empreintes-campagne.csv"), []byte(rows), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(func(_ int, fp string) string { return fp })
	res := verifySynthetic(t, b.Dir)
	if c := res.Report.Codes; !res.OK() || !c.AttestationsChecked || c.Attestations != 2 || c.AttestationsOK != 2 || c.AttestationsMissing != 0 {
		t.Fatalf("with the file of fingerprints: %+v %v", c, res.Report.Problems)
	}
	write(func(i int, fp string) string {
		if i == 0 {
			return fp + "x"
		}
		return fp
	})
	res = verifySynthetic(t, b.Dir)
	if res.OK() || res.Report.Codes.AttestationsOK != 1 || !strings.Contains(strings.Join(res.Report.Problems, "\n"), "the signature of the group is not valid") {
		t.Fatalf("a fingerprint the group did not sign: %+v %v", res.Report.Codes, res.Report.Problems)
	}
}

// attestations reads the file of attestations of a synthetic bundle.
type attestationsDoc struct {
	Format     string           `json:"format"`
	CampaignID string           `json:"campaign_id"`
	GroupKey   string           `json:"group_key"`
	Lines      []map[string]any `json:"lines"`
}

// What a file of attestations cannot make the verifier accept.
func TestAttestationsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		change func(t *testing.T, b *testbundle.Bundle, d *attestationsDoc)
		want   string
	}{
		"another fingerprint under the same signature": {func(_ *testing.T, _ *testbundle.Bundle, d *attestationsDoc) {
			d.Lines[0]["fingerprint"] = d.Lines[0]["fingerprint"].(string) + "x"
		}, "the signature of the group is not valid"},
		"the attestation of another link": {func(_ *testing.T, _ *testbundle.Bundle, d *attestationsDoc) {
			d.Lines[0]["identity"], d.Lines[0]["attestation"] = d.Lines[1]["identity"], d.Lines[1]["attestation"]
			d.Lines[0]["fingerprint"] = d.Lines[1]["fingerprint"]
		}, "the identity is not the one of the deposit leaf"},
		"an identity the group signed, which is not the one of the deposit": {func(_ *testing.T, b *testbundle.Bundle, d *attestationsDoc) {
			other := strings.Repeat("5a", 32)
			d.Lines[0]["identity"], d.Lines[0]["attestation"] = other, b.GroupSign(other, d.Lines[0]["fingerprint"].(string))
		}, "the identity is not the one of the deposit leaf"},
		"a link of another campaign": {func(_ *testing.T, _ *testbundle.Bundle, d *attestationsDoc) {
			d.Lines[0]["link_id"] = "rAbsentDeLaCampagne0000"
		}, "not a link of this campaign"},
		"a link whose code was never produced": {func(t *testing.T, b *testbundle.Bundle, d *attestationsDoc) {
			// The third link has a deposit and an identity, and no fingerprint in the journal.
			header, rows := codesRows(t, b.Dir)
			link, id := "", ""
			for _, r := range rows {
				if r[col(header, "kind")] == "deposit" && r[col(header, "link_id")] != d.Lines[0]["link_id"] && r[col(header, "link_id")] != d.Lines[1]["link_id"] {
					link, id = r[col(header, "link_id")], r[col(header, "identity")]
				}
			}
			fp := "$2b$10$inventee"
			d.Lines = append(d.Lines, map[string]any{"line": 3, "link_id": link, "identity": id, "fingerprint": fp, "attestation": b.GroupSign(id, fp)})
		}, "the reading journal holds no deposit of a fingerprint"},
		"two fingerprints for one link": {func(_ *testing.T, b *testbundle.Bundle, d *attestationsDoc) {
			id, fp := d.Lines[0]["identity"].(string), "$2b$10$uneautre"
			d.Lines = append(d.Lines, map[string]any{"line": 9, "link_id": d.Lines[0]["link_id"], "identity": id, "fingerprint": fp, "attestation": b.GroupSign(id, fp)})
		}, "another fingerprint was already given"},
		"the file of another campaign": {func(_ *testing.T, _ *testbundle.Bundle, d *attestationsDoc) { d.CampaignID = "une-autre-campagne" }, "it belongs to another campaign"},
		"another key of the group": {func(_ *testing.T, _ *testbundle.Bundle, d *attestationsDoc) {
			d.GroupKey = strings.Repeat("ab", 96)
		}, "its key of the group is not the one of codes.json"},
	} {
		t.Run(name, func(t *testing.T) {
			b := buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true, Generated: true})
			var d attestationsDoc
			if err := json.Unmarshal(b.Attestations, &d); err != nil {
				t.Fatal(err)
			}
			c.change(t, b, &d)
			raw, _ := json.Marshal(d)
			if err := os.WriteFile(filepath.Join(b.Dir, "attestations.json"), raw, 0o644); err != nil {
				t.Fatal(err)
			}
			res := verifySynthetic(t, b.Dir)
			if res.OK() || res.Report.Codes.OK || !strings.Contains(strings.Join(res.Report.Problems, "\n"), c.want) {
				t.Fatalf("problems %v, want %q", res.Report.Problems, c.want)
			}
		})
	}
}

// A file that covers a part of the campaign only is accepted, and the summary
// counts what it leaves out; a file named to the verifier must be one; a file
// given for a campaign without codes of the network is an anomaly.
func TestAttestationsPartialAndNamed(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true, Generated: true})
	var d attestationsDoc
	if err := json.Unmarshal(b.Attestations, &d); err != nil {
		t.Fatal(err)
	}
	d.Lines = d.Lines[:1]
	raw, _ := json.Marshal(d)
	elsewhere := filepath.Join(t.TempDir(), "mes-attestations.json")
	if err := os.WriteFile(elsewhere, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := Open(context.Background(), b.Dir, OpenOptions{Attestations: []string{elsewhere}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.VerifyBundle(context.Background(), Options{}, nil)
	w.Close()
	if err != nil {
		t.Fatal(err)
	}
	if c := res.Report.Codes; !res.OK() || c.Attestations != 1 || c.AttestationsOK != 1 || c.AttestationsMissing != 1 {
		t.Fatalf("a partial file: %+v %v", c, res.Report.Problems)
	}
	if s := strings.Join(res.Summary, "\n"); !strings.Contains(s, "1 empreintes déposées absentes des fichiers fournis") {
		t.Fatalf("summary of a partial file:\n%s", s)
	}
	if _, err := Open(context.Background(), b.Dir, OpenOptions{Attestations: []string{filepath.Join(b.Dir, "codes.json")}}); err == nil {
		t.Fatal("codes.json taken for a file of attestations")
	}

	plain := buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true})
	if err := os.WriteFile(filepath.Join(plain.Dir, "attestations.json"), b.Attestations, 0o644); err != nil {
		t.Fatal(err)
	}
	if res := verifySynthetic(t, plain.Dir); res.OK() || !strings.Contains(strings.Join(res.Report.Problems, "\n"), "no code of this campaign was produced by the network") {
		t.Fatalf("attestations for a campaign without codes of the network: %v", res.Report.Problems)
	}
}

// The deposit leaf of a code the network produces names the identity the
// network signs; any other deposit names none; and codes.json gives the key.
func TestGeneratedDepositIdentity(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true, Generated: true})
	meta := map[string]any{}
	raw, _ := os.ReadFile(filepath.Join(b.Dir, "codes.json"))
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	delete(meta, "moa_group_key")
	raw, _ = json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(b.Dir, "codes.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if res := verifySynthetic(t, b.Dir); res.OK() || !strings.Contains(strings.Join(res.Report.Problems, "\n"), "moa_group_key") {
		t.Fatalf("codes of the network without the key of the group: %v", res.Report.Problems)
	}
}

func col(header []string, name string) int {
	for i, h := range header {
		if h == name {
			return i
		}
	}
	return -1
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
	// By recipient: four have a link, the two first read theirs; one attempt
	// was refused, the link of the second was renewed, none was revoked.
	if c.Recipients != 4 || c.RecipientsRead != 2 || c.Refused != 1 || c.RecipientsRenewed != 1 || c.Revoked != 0 {
		t.Fatalf("by recipient: %+v", c)
	}
	if !strings.Contains(strings.Join(res.Summary, "\n"), "lecture par destinataire : 2 ont lu leur lien, 2 ne l'ont pas lu (sur 4) · 1 tentatives refusées") {
		t.Fatalf("summary without the reading by recipient:\n%s", strings.Join(res.Summary, "\n"))
	}
	if res.Doc.CodeRecipients != 4 || res.Doc.CodeRecipientsRead != 2 {
		t.Fatalf("procès-verbal, by recipient: %+v", res.Doc)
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

// The key of the group must be one the verifier trusts: built in, or given
// by the operator. An archive whose codes another group signed is refused,
// however valid the signatures are.
func TestGroupOfTheNetwork(t *testing.T) {
	// A group nobody told the verifier about.
	b, err := testbundle.Build(t.TempDir(), testbundle.Options{Lines: 3, Codes: true, Generated: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := tsav.AddAnchors(b.AnchorsPEM); err != nil {
		t.Fatal(err)
	}
	res := verifySynthetic(t, b.Dir)
	c := res.Report.Codes
	if res.OK() || c.GroupKnown || !strings.Contains(strings.Join(res.Report.Problems, "\n"), "is not one of MOA Network that this verifier knows") {
		t.Fatalf("unknown group accepted: %+v %v", c, res.Report.Problems)
	}
	if s := strings.Join(res.Summary, "\n"); !strings.Contains(s, "groupe : clé NON RECONNUE") {
		t.Fatalf("summary of an unknown group:\n%s", s)
	}

	// The same key, built in the tool.
	moav.SetGroups(moav.Group{Name: "production", Key: strings.ToUpper(b.GroupKey)})
	t.Cleanup(func() { moav.SetGroups() })
	res = verifySynthetic(t, b.Dir)
	c = res.Report.Codes
	if !res.OK() || !c.GroupKnown || c.GroupAdded || c.GroupName != "production" {
		t.Fatalf("built-in group: %+v %v", c, res.Report.Problems)
	}
	if s := strings.Join(res.Summary, "\n"); !strings.Contains(s, "groupe MOA Network : production, clé intégrée à l'outil (SHA-256 de la clé : "+c.GroupKey+")") {
		t.Fatalf("summary of a built-in group:\n%s", s)
	}
	// Given again by the operator, it stays built in.
	if err := moav.AddGroups([]byte("# essai\n\n" + b.GroupKey + "\n")); err != nil {
		t.Fatal(err)
	}
	if g, ok := moav.Known(b.GroupKey); !ok || g.Added {
		t.Fatalf("a built-in key became an added one: %+v", g)
	}
	for name, data := range map[string]string{"empty": "# rien\n", "not a key": "abcd essai\n"} {
		if err := moav.AddGroups([]byte(data)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
