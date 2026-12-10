package verify

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mailstone/mailstone-notify-verify/internal/testbundle"
)

// The verification of one line of a campaign of codes also proves what
// happened to its link: the deposit, each event of the reading journal, the
// renewal and the message of the new link.
func TestLineOfCodesProvesTheReading(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 4, Codes: true, Renewal: true})
	w, err := Open(context.Background(), b.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	kinds := func(lr *LineResult) string {
		var k []string
		for _, l := range lr.Leaves {
			k = append(k, l.Kind)
		}
		return strings.Join(k, " ")
	}
	// The first line was read once.
	lr, err := w.VerifyLine(context.Background(), b.Lines[0].MsID, LineOptions{})
	if err != nil || !lr.OK {
		t.Fatalf("line 1: %v\n%s", err, strings.Join(lr.Trace, "\n"))
	}
	if l := lr.Link; l == nil || !l.OK || l.Reads != 1 || l.FirstRead == "" || l.Refused != 0 || l.Renewals != 0 || l.Revoked || l.Content != "both" || l.MaxReads != 1 || l.JournalKey == "" {
		t.Fatalf("line 1, link %+v", lr.Link)
	}
	if got := kinds(lr); got != "emission delivery secret_deposit secret_reading secret_reading" {
		t.Fatalf("line 1, leaves %q", got)
	}
	for _, l := range lr.Leaves {
		if l.Kind == "secret_reading" && (!l.JournalOK || l.Journal == "") {
			t.Fatalf("reading leaf without its journal event: %+v", l)
		}
	}
	if !strings.Contains(lr.Verdict, "dépôt et lecture du lien confidentiel vérifiés") {
		t.Fatalf("verdict %q", lr.Verdict)
	}
	// The second: read, then an attempt refused, then its link renewed.
	lr, err = w.VerifyLine(context.Background(), b.Lines[1].MsID, LineOptions{})
	if err != nil || !lr.OK {
		t.Fatalf("line 2: %v\n%s", err, strings.Join(lr.Trace, "\n"))
	}
	if l := lr.Link; l == nil || !l.OK || l.Reads != 1 || l.Refused != 1 || l.Renewals != 1 || l.Revoked {
		t.Fatalf("line 2, link %+v", lr.Link)
	}
	got := kinds(lr)
	for _, k := range []string{"secret_renewal", "renewal_emission", "renewal_delivery"} {
		if !strings.Contains(got, k) {
			t.Fatalf("line 2, leaves %q without %s", got, k)
		}
	}
	if m := lr.Link.Messages; len(m) != 1 || !m[0].Provided || !m[0].OK || m[0].MsID == "" || m[0].MsID == b.Lines[1].MsID || m[0].SHA256 != m[0].Expected {
		t.Fatalf("line 2: the message of the new link is rebuilt and compared: %+v", m)
	}
	if strings.Count(got, "secret_deposit") != 2 {
		t.Fatalf("line 2, leaves %q: the deposit of the line and the one of the new link", got)
	}
	for i := 1; i < len(lr.Link.Events); i++ {
		if instant(lr.Link.Events[i].At).Before(instant(lr.Link.Events[i-1].At)) {
			t.Fatalf("events out of the order of time: %+v", lr.Link.Events)
		}
	}
	// Its proof document carries the account of the link.
	out := filepath.Join(t.TempDir(), "ligne.pdf")
	if err := lr.WriteDocument(out); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(out); err != nil || st.Size() < 2000 {
		t.Fatalf("proof document: %v", err)
	}
	// The third was never read: compliant, and said unread.
	lr, err = w.VerifyLine(context.Background(), b.Lines[2].MsID, LineOptions{})
	if err != nil || !lr.OK || lr.Link == nil || lr.Link.Reads != 0 || lr.Link.FirstRead != "" || !lr.Link.OK {
		t.Fatalf("line 3: %v %+v", err, lr.Link)
	}
	if got := kinds(lr); got != "emission delivery secret_deposit" {
		t.Fatalf("line 3, leaves %q", got)
	}
	// The technical dossier names the same facts, the journal event with them.
	d, err := w.LineDossier(context.Background(), b.Lines[1].MsID)
	if err != nil {
		t.Fatal(err)
	}
	journal := 0
	for _, l := range d.Leaves {
		if l.Error != "" || !l.HashOK || !l.PathOK {
			t.Fatalf("dossier leaf %s: %+v", l.Kind, l)
		}
		if l.Journal != nil {
			if !l.Journal.OK {
				t.Fatalf("dossier journal event: %+v", l.Journal)
			}
			journal++
		}
	}
	if journal != 3 {
		t.Fatalf("dossier: %d journal events for 3 readings", journal)
	}
	if len(d.RenewalMessages) != 1 || !d.RenewalMessages[0].Rebuilt || !d.RenewalMessages[0].OK {
		t.Fatalf("dossier: message of the new link %+v", d.RenewalMessages)
	}
	// The search says which links were read: the three first lines by their
	// address, read, read (and renewed), never read.
	for i, want := range []string{"read", "read", "unread"} {
		hits, _, err := w.FindLines(b.Lines[i].MsID, 10)
		if err != nil || len(hits) != 1 || hits[0].Link != want {
			t.Fatalf("search of line %d: %v %+v, want %s", i+1, err, hits, want)
		}
	}
	if hits, _, _ := pwSearch(t, 2); hits[0].Link != "" {
		t.Fatalf("a line without a link is said %q", hits[0].Link)
	}
	// A line of a campaign without codes has no link.
	plain := buildSynthetic(t, testbundle.Options{Lines: 2})
	pw, err := Open(context.Background(), plain.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if lr, err := pw.VerifyLine(context.Background(), plain.Lines[0].MsID, LineOptions{}); err != nil || !lr.OK || lr.Link != nil {
		t.Fatalf("plain line: %v %+v", err, lr)
	}
}

// A reading whose journal event was altered fails the line.
func TestLineOfCodesRefusesATamperedEvent(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 3, Codes: true})
	header, rows := codesRows(t, b.Dir)
	sig := col(header, "journal_sig")
	done := false
	for _, r := range rows {
		if r[col(header, "kind")] == "reading" && r[col(header, "ms_id")] == b.Lines[0].MsID && !done {
			flip := byte('0')
			if r[sig][0] == '0' {
				flip = '1'
			}
			r[sig] = string(flip) + r[sig][1:]
			done = true
		}
	}
	if !done {
		t.Fatal("no reading of the first line")
	}
	writeCodes(t, b.Dir, header, rows)
	w, err := Open(context.Background(), b.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	lr, err := w.VerifyLine(context.Background(), b.Lines[0].MsID, LineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if lr.OK || lr.Link == nil || lr.Link.OK || !strings.Contains(strings.Join(lr.Trace, "\n"), "journal event signature is not valid") {
		t.Fatalf("a forged journal signature was accepted:\n%s", strings.Join(lr.Trace, "\n"))
	}
}

// pwSearch searches the first line of a campaign without codes.
func pwSearch(t *testing.T, lines int) ([]Hit, int, error) {
	t.Helper()
	b := buildSynthetic(t, testbundle.Options{Lines: lines})
	w, err := Open(context.Background(), b.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return w.FindLines(b.Lines[0].MsID, 10)
}
