package verify

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mailstone/mailstone-notify-verify/internal/bundle"
	"github.com/mailstone/mailstone-notify-verify/internal/testbundle"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
)

func buildSMS(t *testing.T, opts testbundle.SMSOptions) *testbundle.Bundle {
	t.Helper()
	b, err := testbundle.BuildSMS(t.TempDir(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := tsav.AddAnchors(b.AnchorsPEM); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSMSBundleIsCompliant(t *testing.T) {
	b := buildSMS(t, testbundle.SMSOptions{Correction: true})
	ctx := context.Background()
	w, err := Open(ctx, b.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if s := w.Summary(); !s.SMS || s.MessagesProvided || s.Trees != 5 {
		t.Fatalf("summary %+v", s)
	}
	res, err := w.VerifyBundle(ctx, Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rep := res.Report
	if !res.OK() {
		t.Fatalf("not compliant: %v\n%s", rep.Problems, strings.Join(res.Summary, "\n"))
	}
	if !rep.SMS || rep.Lines != 6 || rep.LinesOK != 6 || rep.Texts != 5 || rep.TextsOK != 5 || rep.MessagesChecked || rep.Corrections != 1 ||
		!rep.ReceivedChecked || !rep.ReceivedOK || !rep.ResultChecked || !rep.ResultOK || !rep.ClosingOK || rep.Trees != 5 || rep.TokensOK != 5 {
		t.Fatalf("report %+v", rep)
	}
	if !strings.Contains(strings.Join(res.Summary, "\n"), "textes   5 SMS") {
		t.Fatalf("summary:\n%s", strings.Join(res.Summary, "\n"))
	}
	pv := filepath.Join(t.TempDir(), "pv.pdf")
	if err := res.WriteProcesVerbal(pv); err != nil {
		t.Fatal(err)
	}
	for i, l := range b.Lines {
		lr, err := w.VerifyLine(ctx, l.MsID, LineOptions{})
		if err != nil {
			t.Fatal(err)
		}
		want := 2
		if i == 2 {
			want = 3 // emission, no status, then the correction
		}
		if !lr.OK || lr.SMS == nil || len(lr.Leaves) != want || lr.SMS.Composed != (i != 4) || lr.SMS.Recipient != l.Recipient {
			t.Fatalf("line %s: ok=%v leaves=%d sms=%+v\n%s", l.MsID, lr.OK, len(lr.Leaves), lr.SMS, strings.Join(lr.Trace, "\n"))
		}
		if err := lr.WriteDocument(filepath.Join(t.TempDir(), "line.pdf")); err != nil {
			t.Fatal(err)
		}
		d, err := w.LineDossier(ctx, l.MsID)
		if err != nil {
			t.Fatal(err)
		}
		if d.Recipient != l.Recipient || d.SMS == nil || !d.SMS.OK || len(d.Leaves) != want+1 {
			t.Fatalf("dossier %s: %+v", l.MsID, d)
		}
		for _, lf := range d.Leaves {
			if !lf.HashOK || !lf.PathOK {
				t.Fatalf("dossier %s: leaf %s hash=%v path=%v", l.MsID, lf.Kind, lf.HashOK, lf.PathOK)
			}
		}
	}
	if lr, _ := w.VerifyLine(ctx, b.Lines[5].MsID, LineOptions{}); lr.SMS.Segments != 2 {
		t.Fatalf("segments of the long text: %+v", lr.SMS)
	}
	// The statuses: three delivered (one by a correction), no count by mail domain.
	st, err := w.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 6 || st.Delivered != 3 || len(st.ByDomain) != 0 {
		t.Fatalf("stats %+v", st)
	}
	// A search in the result file names the recipient by the sealed number.
	hits, total, err := w.FindLines("D-0002", 10)
	if err != nil || total != 1 || hits[0].Recipient != "+33639980002" || hits[0].Status != "Non remis" {
		t.Fatalf("search: %v %d %+v", err, total, hits)
	}
}

// rewrite replaces a text in a file of the bundle.
func rewrite(t *testing.T, dir, name, old, new string) {
	t.Helper()
	p := filepath.Join(dir, name)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), old) {
		t.Fatalf("%s does not hold %q", name, old)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(data), old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSMSBundleTampered(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name, file, old, new, want string
	}{
		{"text", "preuve.csv", "bonjour Alice", "bonjour Alicia", "text differs from text_hash"},
		{"status", "preuve.csv", ";undelivered;", ";delivered;", "delivery leaf differs"},
		{"number", "preuve.csv", "+33639980001", "+33639980009", "emission leaf differs"},
		{"result", "resultat.csv", "Non remis;", "Remis;", "resultat.csv"},
		{"segments", "resultat.csv", "", "", "segment"},
		{"template", "recu/template.txt", "bonjour", "bonsoir", "recu/template.txt"},
		{"list", "recu/input.csv", "Alice", "Alix", "recu/input.csv"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := buildSMS(t, testbundle.SMSOptions{Unclosed: true})
			if c.name == "segments" {
				// The last line is the one delivered in two segments.
				data, _ := os.ReadFile(filepath.Join(b.Dir, c.file))
				lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
				last := lines[len(lines)-1]
				if !strings.HasSuffix(last, ";2") {
					t.Fatalf("last line %q", last)
				}
				lines[len(lines)-1] = strings.TrimSuffix(last, "2") + "1"
				if err := os.WriteFile(filepath.Join(b.Dir, c.file), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			} else {
				rewrite(t, b.Dir, c.file, c.old, c.new)
			}
			w, err := Open(ctx, b.Dir, OpenOptions{})
			if err != nil {
				t.Fatal(err)
			}
			res, err := w.VerifyBundle(ctx, Options{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if res.OK() || !strings.Contains(strings.Join(res.Report.Problems, "\n"), c.want) {
				t.Fatalf("expected %q among the problems: %v", c.want, res.Report.Problems)
			}
		})
	}
}

// The segments are recounted in the GSM 03.38 alphabet: 160 units in one
// segment, 153 a segment beyond, two units for a character of the extension.
func TestSMSSegments(t *testing.T) {
	for text, want := range map[string]int{"": 0, "abc": 1, strings.Repeat("a", 160): 1, strings.Repeat("a", 161): 2,
		strings.Repeat("€", 80): 1, strings.Repeat("€", 81): 2, strings.Repeat("a", 306): 2, strings.Repeat("a", 307): 3} {
		if n, ok := bundle.SMSSegments(text); !ok || n != want {
			t.Fatalf("%d characters %q…: %d segments, ok=%v, want %d", len([]rune(text)), firstRunes(text), n, ok, want)
		}
	}
	if _, ok := bundle.SMSSegments("fenêtre"); ok {
		t.Fatal("ê is not in the GSM 03.38 alphabet")
	}
}

func firstRunes(s string) string {
	r := []rune(s)
	if len(r) > 3 {
		r = r[:3]
	}
	return string(r)
}

// The lines set aside for opposition are checked three ways: the journal
// tells which list was read, their leaves bear the reason, oppositions.csv
// lists them. A file that says otherwise is refused.
func TestSMSOptOutsAreCheckedAgainstTheJournalAndTheProof(t *testing.T) {
	b := buildSMS(t, testbundle.SMSOptions{OptOuts: true})
	ctx := context.Background()
	verify := func() *BundleResult {
		t.Helper()
		w, err := Open(ctx, b.Dir, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		res, err := w.VerifyBundle(ctx, Options{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := verify()
	o := res.Report.OptOuts
	if !res.OK() || o == nil || !o.OK || !o.Event || !o.Listed || !o.File || o.Stated != 1 || o.Proven != 1 || o.FileRows != 1 || o.Numbers != 2 ||
		o.Carrier != "essai" || len(o.ListSHA256) != 64 || res.Report.JournalEvents != 4 || res.Report.JournalEventsOK != 4 {
		t.Fatalf("opposition %+v, problems %v", o, res.Report.Problems)
	}
	summary := strings.Join(res.Summary, "\n")
	if !strings.Contains(summary, "opposit. 1 lignes écartées pour opposition") || !strings.Contains(summary, "2 numéros, empreinte SHA-256 "+o.ListSHA256) {
		t.Fatalf("summary:\n%s", summary)
	}
	if err := res.WriteProcesVerbal(filepath.Join(t.TempDir(), "pv.pdf")); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(b.Dir, bundle.OptOutsFile)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, forged := range map[string]string{
		"another number":  strings.Replace(string(good), "+33639980007", "+33639980008", 1),
		"a line too many": string(good) + "1;" + b.Lines[0].MsID + ";+33639980001;D-0001;numéro sur la liste d'opposition de l'opérateur\n",
		"no line":         strings.SplitAfter(string(good), "\n")[0],
	} {
		if err := os.WriteFile(path, []byte(forged), 0o644); err != nil {
			t.Fatal(err)
		}
		if res := verify(); res.OK() || res.Report.OptOuts == nil || res.Report.OptOuts.OK {
			t.Errorf("%s: the bundle is still compliant", name)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if res := verify(); res.OK() || !strings.Contains(strings.Join(res.Report.Problems, "\n"), bundle.OptOutsFile+" is missing") {
		t.Errorf("file removed: %v", res.Report.Problems)
	}
}

// A campaign sent by SMS prepared before the journal told of the opposition
// list stays compliant: nothing is asked of it.
func TestSMSBundleWithoutOptOutEventIsUntouched(t *testing.T) {
	b := buildSMS(t, testbundle.SMSOptions{})
	w, err := Open(context.Background(), b.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.VerifyBundle(context.Background(), Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() || res.Report.OptOuts != nil {
		t.Fatalf("opposition %+v, problems %v", res.Report.OptOuts, res.Report.Problems)
	}
}
