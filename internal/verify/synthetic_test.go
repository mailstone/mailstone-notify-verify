package verify

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/moav"
	"github.com/mailstone/mailstone-notify-verify/internal/testbundle"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
)

// buildSynthetic writes a synthetic bundle and trusts its throwaway
// authority for this test process only.
func buildSynthetic(t *testing.T, opts testbundle.Options) *testbundle.Bundle {
	t.Helper()
	b, err := testbundle.Build(t.TempDir(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := tsav.AddAnchors(b.AnchorsPEM); err != nil {
		t.Fatal(err)
	}
	if opts.Generated {
		if err := moav.AddGroups([]byte(b.GroupKey + " groupe d'essai")); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

func TestSyntheticBundleIsCompliant(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 5, Correction: true, Attachment: true})
	w, err := Open(context.Background(), b.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s := w.Summary()
	if s.Campaign != b.Campaign || s.Closing == nil || !s.MessagesProvided || s.Trees != 5 || s.TreesByStage["delivery"] != 2 {
		t.Fatalf("summary %+v", s)
	}
	res, err := w.VerifyBundle(context.Background(), Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rep := res.Report
	if !res.OK() {
		t.Fatalf("not compliant: %v\n%s", rep.Problems, strings.Join(res.Summary, "\n"))
	}
	if rep.Lines != 5 || rep.LinesOK != 5 || rep.Trees != 5 || rep.TreesOK != 5 || rep.Tokens != 5 || rep.TokensOK != 5 ||
		!rep.MessagesChecked || rep.MessagesOK != 5 || !rep.ReceivedChecked || !rep.ReceivedOK || !rep.ClosingOK || rep.Seal == nil || rep.Seal.Signed {
		t.Fatalf("report %+v", rep)
	}
	for _, tr := range rep.TreeResults {
		if !tr.TokenOK || tr.TokenAnchor == "" {
			t.Fatalf("tree %s: token %q anchor %q", tr.Name, tr.TokenNote, tr.TokenAnchor)
		}
	}
	pv := filepath.Join(t.TempDir(), "pv.pdf")
	if err := res.WriteProcesVerbal(pv); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(pv); err != nil || fi.Size() < 1000 {
		t.Fatalf("procès-verbal: %v", err)
	}
	// Every line verifies; the corrected line carries three leaves.
	for i, l := range b.Lines {
		lr, err := w.VerifyLine(context.Background(), l.MsID, LineOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if !lr.OK || !lr.Message.OK || !lr.Message.Provided {
			t.Fatalf("line %s: %s\n%s", l.MsID, lr.Verdict, strings.Join(lr.Trace, "\n"))
		}
		if want := 2; i == 1 && len(lr.Leaves) != 3 || i != 1 && len(lr.Leaves) != want {
			t.Fatalf("line %s: %d leaves", l.MsID, len(lr.Leaves))
		}
		if i == 0 && len(lr.Message.Pieces) != 1 {
			t.Fatalf("line %s: attachment expected, got %+v", l.MsID, lr.Message.Pieces)
		}
	}
	doc := filepath.Join(t.TempDir(), "ligne.pdf")
	lr, _ := w.VerifyLine(context.Background(), b.Lines[1].MsID, LineOptions{})
	if err := lr.WriteDocument(doc); err != nil {
		t.Fatal(err)
	}
	// The technical dossier: pre-images hash to the leaves, Verifier blocks rebuild the roots.
	d, err := w.LineDossier(context.Background(), b.Lines[1].MsID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Leaves) != 4 || d.Guide == "" || !d.Message.OK {
		t.Fatalf("dossier: %d leaves, guide %q, message ok %v", len(d.Leaves), d.Guide, d.Message.OK)
	}
	for _, l := range d.Leaves {
		if sum := sha256.Sum256([]byte(l.Preimage)); hex.EncodeToString(sum[:]) != l.Hash || !l.HashOK || !l.PathOK || l.Verifier == nil {
			t.Fatalf("%s: dossier inconsistent", l.Kind)
		}
		if l.Token == nil || !l.Token.CoversRoot || !l.Token.SignatureOK || !l.Token.ChainOK {
			t.Fatalf("%s: token %+v", l.Kind, l.Token)
		}
	}
	e, err := w.TreesExport(context.Background())
	if err != nil || len(e.Trees) != 5 || e.Opening == nil || e.Closing == nil || e.Files["preuve.csv"] == "" {
		t.Fatalf("trees export: %v", err)
	}
	if sum := sha256.Sum256([]byte(e.Opening.Preimage)); hex.EncodeToString(sum[:]) != e.Opening.Hash || e.Closing.Preimage == "" {
		t.Fatal("opening or closing leaf in clear does not hash to its leaf")
	}
	for _, tr := range e.Trees {
		if tr.RootRecomputed != tr.Root || tr.TSABase64 == "" || len(tr.Leaves) != tr.LeafCount {
			t.Fatalf("tree %s", tr.Name)
		}
		switch tr.Stage {
		case "emission", "delivery":
			if tr.Leaves[0].Kind != "link" || tr.Leaves[0].MsID != "" || tr.Leaves[1].MsID == "" || (tr.Leaves[1].Kind != "emission" && tr.Leaves[1].Kind != "delivery" && tr.Leaves[1].Kind != "correction") {
				t.Fatalf("tree %s leaves: %+v", tr.Name, tr.Leaves[:2])
			}
		default:
			if tr.Leaves[0].Kind != tr.Stage {
				t.Fatalf("tree %s leaf kind %s", tr.Name, tr.Leaves[0].Kind)
			}
		}
	}
	if e.Trees[len(e.Trees)-2].Name != "delivery-2" || e.Trees[len(e.Trees)-2].Leaves[1].Kind != "correction" || e.Trees[len(e.Trees)-2].Leaves[1].MsID != b.Lines[1].MsID {
		t.Fatalf("correction leaf not attributed: %+v", e.Trees[len(e.Trees)-2].Leaves)
	}
	tl := w.Timeline()
	if len(tl) != 5 || tl[0].Stage != "open" || tl[len(tl)-1].Stage != "close" || tl[1].Messages != 5 {
		t.Fatalf("timeline %+v", tl)
	}
	hits, n, err := w.FindLines("EXEMPLE", 10)
	if err != nil || n != 1 || hits[0].Field != "Prénom NOM" {
		t.Fatalf("search: %v %d %+v", err, n, hits)
	}
}

func TestSyntheticBundleUnclosedAndWithoutMessages(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 3, Unclosed: true})
	// The messages archive is handed over later: the bundle is verified without it.
	os.RemoveAll(filepath.Join(b.Dir, "messages"))
	os.RemoveAll(filepath.Join(b.Dir, "recu"))
	w, err := Open(context.Background(), b.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.VerifyBundle(context.Background(), Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() || res.Report.MessagesChecked || res.Report.ReceivedChecked || res.Report.Trees != 3 || w.Summary().Closing != nil {
		t.Fatalf("report %+v problems %v", res.Report, res.Report.Problems)
	}
}

func tamper(t *testing.T, path string, f func([]byte) []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, f(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSyntheticBundleTamperedIsRefused(t *testing.T) {
	cases := []struct {
		name   string
		alter  func(dir string)
		expect string
	}{
		{"un octet de preuve.csv", func(dir string) {
			tamper(t, filepath.Join(dir, "preuve.csv"), func(d []byte) []byte { return []byte(strings.Replace(string(d), "250 2.0.0 OK;", "250 2.0.0 KO;", 1)) })
		}, "emission leaf differs"},
		{"un jeton remplacé par un autre", func(dir string) {
			a, _ := os.ReadFile(filepath.Join(dir, "tsa", "emission-1.tsr"))
			os.WriteFile(filepath.Join(dir, "tsa", "delivery-1.tsr"), a, 0o644)
		}, "tsa_sha256 does not match"},
		{"la feuille de clôture", func(dir string) {
			tamper(t, filepath.Join(dir, "closing.json"), func(d []byte) []byte {
				s := string(d)
				i := strings.Index(s, `"result_sha256": "`) + len(`"result_sha256": "`)
				c := "0"
				if s[i] == '0' {
					c = "1"
				}
				return []byte(s[:i] + c + s[i+1:])
			})
		}, "closing"},
		{"un message modifié", func(dir string) {
			entries, _ := os.ReadDir(filepath.Join(dir, "messages"))
			p := filepath.Join(dir, "messages", entries[len(entries)-1].Name())
			tamper(t, p, func(d []byte) []byte { return []byte(strings.Replace(string(d), "avis de test", "avis de TEST", 1)) })
		}, "message"},
		{"un fichier reçu modifié", func(dir string) {
			tamper(t, filepath.Join(dir, "recu", "template.txt"), func(d []byte) []byte { return append(d, '!') })
		}, "recu/template.txt is not the file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := buildSynthetic(t, testbundle.Options{Lines: 3, Correction: true})
			c.alter(b.Dir)
			w, err := Open(context.Background(), b.Dir, OpenOptions{})
			if err != nil {
				t.Fatal(err)
			}
			res, err := w.VerifyBundle(context.Background(), Options{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if res.OK() {
				t.Fatalf("tampered bundle accepted")
			}
			if !strings.Contains(strings.Join(res.Report.Problems, "\n"), c.expect) {
				t.Fatalf("problems %v do not mention %q", res.Report.Problems, c.expect)
			}
			if last := res.Summary[len(res.Summary)-1]; last != "VERDICT  NON CONFORME" {
				t.Fatalf("verdict line %q", last)
			}
		})
	}
}

func TestSyntheticBundleAsZip(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 3})
	zipPath := filepath.Join(t.TempDir(), b.Campaign+"-preuve.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	err = filepath.Walk(b.Dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(b.Dir, path)
		wr, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(wr, src)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	zw.Close()
	f.Close()
	w, err := Open(context.Background(), zipPath, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if !w.Archive || w.Kind != Proof || len(w.ArchiveSHA256) != 64 {
		t.Fatalf("%+v", w)
	}
	// The archive is read in place: nothing is written next to it.
	if entries, _ := os.ReadDir(filepath.Dir(zipPath)); len(entries) != 1 {
		t.Fatalf("extraction folder created: %v", entries)
	}
	res, err := w.VerifyBundle(context.Background(), Options{}, nil)
	if err != nil || !res.OK() {
		t.Fatalf("zip: %v %v", err, res.Report.Problems)
	}
	if res.Doc.Exec.Archive != w.ArchiveSHA256 || !res.Report.MessagesChecked || res.Report.MessagesOK != 3 || !res.Report.ReceivedOK {
		t.Fatalf("the procès-verbal must name the archive and the messages must be read from it: %+v", res.Report)
	}
	// Every other reading goes through the archive too: a line, its dossier
	// and message, the statuses, the tokens, the trees, the search.
	id := b.Lines[0].MsID
	if lr, err := w.VerifyLine(context.Background(), id, LineOptions{}); err != nil || !lr.OK || !lr.Message.OK {
		t.Fatalf("line: %v", err)
	}
	if d, err := w.LineDossier(context.Background(), id); err != nil || len(d.Leaves) < 2 || !d.Message.OK || d.Guide == "" {
		t.Fatalf("dossier: %v", err)
	}
	if p, err := w.MessagePreview(context.Background(), id); err != nil || !p.OK {
		t.Fatalf("preview: %v", err)
	}
	if st, err := w.Stats(); err != nil || st.Total != 3 {
		t.Fatalf("stats: %v", err)
	}
	if toks, err := w.Tokens(context.Background()); err != nil || len(toks) != 4 {
		t.Fatalf("tokens: %v %d", err, len(toks))
	}
	if e, err := w.TreesExport(context.Background()); err != nil || len(e.Trees) != 4 || len(e.Files) < 5 {
		t.Fatalf("trees: %v", err)
	}
	if _, n, err := w.FindLines(id, 10); err != nil || n != 1 {
		t.Fatalf("search: %v %d", err, n)
	}
	if files, err := w.Files(); err != nil || len(files) == 0 {
		t.Fatalf("files: %v", err)
	}
}

func TestSyntheticTokenNeedsItsAuthority(t *testing.T) {
	// A token of the throwaway authority, verified before the authority is
	// trusted, must fail on the chain: the verifier trusts no unknown TSA.
	auth, err := testbundle.NewAuthority()
	if err != nil {
		t.Fatal(err)
	}
	root := strings.Repeat("ab", 32)
	tok, _, err := auth.Token(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	r, err := tsav.Verify(tok, root)
	if err != nil {
		t.Fatal(err)
	}
	if !r.CoversHash || !r.SignatureOK || r.ChainOK {
		t.Fatalf("covers %v signature %v chain %v (%s)", r.CoversHash, r.SignatureOK, r.ChainOK, r.ChainNote)
	}
}

func TestSyntheticStatsAndPreview(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 5, Correction: true, Attachment: true})
	w, err := Open(context.Background(), b.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Statuses: 5 lines, the last one unknown address, the second corrected to delivered.
	st, err := w.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if st.File != "resultat.csv" || st.Total != 5 || st.Delivered != 4 || st.NotDelivered != 1 || len(st.ByStatus) != 2 || st.ByStatus[0].Status != "Acheminé" {
		t.Fatalf("stats %+v", st)
	}
	if len(st.ByDomain) != 1 || st.ByDomain[0].Domain != "example.test" || st.ByDomain[0].Delivered != 4 {
		t.Fatalf("domains %+v", st.ByDomain)
	}
	out := filepath.Join(t.TempDir(), "non-remis.csv")
	n, err := w.WriteNotDelivered(out)
	if err != nil || n != 1 {
		t.Fatalf("not delivered: %d %v", n, err)
	}
	data, _ := os.ReadFile(out)
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\r\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "Civilité;Prénom NOM;Adresse mail;ms_id;") || !strings.Contains(lines[1], "Adresse inconnue") {
		t.Fatalf("export:\n%s", data)
	}
	// Preview: headers and text of the first message, its attachment saved under its name.
	p, err := w.MessagePreview(context.Background(), b.Lines[0].MsID)
	if err != nil {
		t.Fatal(err)
	}
	if !p.OK || p.Headers["To"] != b.Lines[0].Recipient || p.Headers["Subject"] != "Avis de test" || !strings.Contains(p.Text, "Bonjour") || len(p.Pieces) != 1 {
		t.Fatalf("preview %+v", p)
	}
	name, body, err := w.PieceData(context.Background(), b.Lines[0].MsID, p.Pieces[0].SHA256)
	if err != nil || name != "avis.txt" || !strings.HasPrefix(string(body), "Avis de test") {
		t.Fatalf("piece: %v %q", err, name)
	}
	if _, _, err := w.PieceData(context.Background(), b.Lines[0].MsID, strings.Repeat("0", 64)); err == nil {
		t.Fatal("unknown piece accepted")
	}
	// A line without attachment: a text message, no piece.
	p, err = w.MessagePreview(context.Background(), b.Lines[2].MsID)
	if err != nil || len(p.Pieces) != 0 || !strings.Contains(p.Text, "Ceci est un avis de test") {
		t.Fatalf("preview 3: %v %+v", err, p)
	}
}

func TestSyntheticTokensOfTheArchive(t *testing.T) {
	b := buildSynthetic(t, testbundle.Options{Lines: 3, Correction: true})
	w, err := Open(context.Background(), b.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	toks, err := w.Tokens(context.Background())
	if err != nil || len(toks) != 5 {
		t.Fatalf("tokens: %v %d", err, len(toks))
	}
	if toks[0].Stage != "open" || toks[len(toks)-1].Stage != "close" {
		t.Fatalf("order: %s … %s", toks[0].Stage, toks[len(toks)-1].Stage)
	}
	for _, tk := range toks {
		if !tk.OK || !tk.CoversRoot || !tk.SHA256Listed || tk.Anchor == "" || tk.Serial == "" {
			t.Fatalf("token %s: %+v", tk.File, tk)
		}
	}
	// A token swapped for another: its hash no longer matches trees.csv and it covers another root.
	a, _ := os.ReadFile(filepath.Join(b.Dir, "tsa", "emission-1.tsr"))
	os.WriteFile(filepath.Join(b.Dir, "tsa", "delivery-1.tsr"), a, 0o644)
	toks, _ = w.Tokens(context.Background())
	var bad *TokenReport
	for i := range toks {
		if toks[i].Tree == "delivery-1" {
			bad = &toks[i]
		}
	}
	if bad == nil || bad.OK || bad.CoversRoot || bad.SHA256Listed {
		t.Fatalf("swapped token accepted: %+v", bad)
	}
	// A stray token file is listed without a tree.
	os.WriteFile(filepath.Join(b.Dir, "tsa", "egare.tsr"), a, 0o644)
	toks, _ = w.Tokens(context.Background())
	if len(toks) != 6 || toks[5].Tree != "" || toks[5].File != "tsa/egare.tsr" || !toks[5].SignatureOK {
		t.Fatalf("stray token: %+v", toks[len(toks)-1])
	}
}

func TestSyntheticResultFileAndTokenOrder(t *testing.T) {
	// A compliant bundle: the result file agrees, the tokens are in order,
	// the corrected line is counted.
	b := buildSynthetic(t, testbundle.Options{Lines: 4, Correction: true})
	w, err := Open(context.Background(), b.Dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.VerifyBundle(context.Background(), Options{}, nil)
	if err != nil || !res.OK() {
		t.Fatalf("%v %v", err, res.Report.Problems)
	}
	rep := res.Report
	if !rep.ResultChecked || !rep.ResultOK || rep.ResultRows != 4 || rep.Corrections != 1 || !rep.TokenOrderOK {
		t.Fatalf("report %+v", rep)
	}
	if !strings.Contains(strings.Join(res.Summary, "\n"), "résultat 4 lignes") || !strings.Contains(strings.Join(res.Summary, "\n"), "1 corrigées") || res.Doc.Exec.Exe == "" {
		t.Fatalf("summary %v exe %q", res.Summary, res.Doc.Exec.Exe)
	}

	// An unclosed bundle (no closing hash protects resultat.csv) whose result
	// file says "Acheminé" for a refused line: only this check catches it.
	b = buildSynthetic(t, testbundle.Options{Lines: 3, Unclosed: true})
	p := filepath.Join(b.Dir, "resultat.csv")
	data, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(data), "Adresse inconnue", "Acheminé", 1)), 0o644)
	w, _ = Open(context.Background(), b.Dir, OpenOptions{})
	res, _ = w.VerifyBundle(context.Background(), Options{}, nil)
	if res.OK() || res.Report.ResultOK || !strings.Contains(strings.Join(res.Report.Problems, "\n"), "les faits prouvés établissent \"Adresse inconnue\"") {
		t.Fatalf("result mismatch not caught: %v", res.Report.Problems)
	}

	// A line removed from the result file, and a wrong date.
	b = buildSynthetic(t, testbundle.Options{Lines: 3, Unclosed: true})
	p = filepath.Join(b.Dir, "resultat.csv")
	data, _ = os.ReadFile(p)
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	lines[1] = strings.Replace(lines[1], "/2026 ", "/2025 ", 1)
	os.WriteFile(p, []byte(strings.Join(lines[:len(lines)-1], "\n")+"\n"), 0o644)
	w, _ = Open(context.Background(), b.Dir, OpenOptions{})
	res, _ = w.VerifyBundle(context.Background(), Options{}, nil)
	probs := strings.Join(res.Report.Problems, "\n")
	if res.Report.ResultOK || !strings.Contains(probs, "n'y figure pas") || !strings.Contains(probs, "le fait prouvé est du") || !strings.Contains(probs, "annonce 3 lignes, resultat.csv en compte 2") {
		t.Fatalf("missing line or date not caught: %v", res.Report.Problems)
	}

	// Tokens contradicting the order of the trees.
	b = buildSynthetic(t, testbundle.Options{Lines: 3, Correction: true, DisorderedTokens: true})
	w, _ = Open(context.Background(), b.Dir, OpenOptions{})
	res, _ = w.VerifyBundle(context.Background(), Options{}, nil)
	if res.OK() || res.Report.TokenOrderOK || !strings.Contains(strings.Join(res.Report.Problems, "\n"), "ordre des horodatages (delivery)") {
		t.Fatalf("token order not caught: %v", res.Report.Problems)
	}
}

// Tokens signed by an authority the verifier does not trust are told apart
// from invalid ones: the report counts them and names their signer.
func TestTokensOfAnUnknownAuthority(t *testing.T) {
	b, err := testbundle.Build(t.TempDir(), testbundle.Options{Lines: 3})
	if err != nil {
		t.Fatal(err)
	}
	res := verifySynthetic(t, b.Dir)
	rep := res.Report
	if res.OK() || rep.Tokens == 0 || rep.TokensUntrusted != rep.Tokens || rep.TokensKO != rep.Tokens || len(rep.UntrustedSigners) != 1 {
		t.Fatalf("tokens %d, failed %d, untrusted %d, signers %v", rep.Tokens, rep.TokensKO, rep.TokensUntrusted, rep.UntrustedSigners)
	}
	if s := strings.Join(res.Summary, "\n"); !strings.Contains(s, "jetons signés par une autorité d'horodatage que l'outil ne reconnaît pas : "+rep.UntrustedSigners[0]) {
		t.Fatalf("summary:\n%s", s)
	}
	if err := tsav.AddAnchors(b.AnchorsPEM); err != nil {
		t.Fatal(err)
	}
	if res = verifySynthetic(t, b.Dir); !res.OK() || res.Report.TokensUntrusted != 0 || len(res.Report.UntrustedSigners) != 0 {
		t.Fatalf("once trusted: %+v", res.Report.Problems)
	}
}
