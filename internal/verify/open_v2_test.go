package verify

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/testbundle"
)

func verifySynthetic(t *testing.T, dir string) *BundleResult {
	t.Helper()
	w, err := Open(context.Background(), dir, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.VerifyBundle(context.Background(), Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// An opening leaf of version 2 seals the fingerprint of the customer's
// original file: the bundle is compliant and the fingerprint is stated.
func TestOpeningLeafV2StatesTheOriginalFile(t *testing.T) {
	original := []byte("the customer's workbook, as handed in")
	b := buildSynthetic(t, testbundle.Options{Lines: 4, Original: original})
	res := verifySynthetic(t, b.Dir)
	if !res.OK() {
		t.Fatalf("a version 2 bundle must be compliant: %v", res.Report.Problems)
	}
	want := leafv.SHA256Hex(original)
	if res.Report.OriginalSHA256 != want || res.Report.OpeningFormat != leafv.OpenV2 || res.Doc.OriginalSHA256 != want {
		t.Fatalf("fingerprint of the original file: report %q, document %q, format %q", res.Report.OriginalSHA256, res.Doc.OriginalSHA256, res.Report.OpeningFormat)
	}
	if !strings.Contains(strings.Join(res.Summary, "\n"), "origine  empreinte du fichier d'origine scellée à l'ouverture : "+want) {
		t.Fatalf("the summary must state the fingerprint:\n%s", strings.Join(res.Summary, "\n"))
	}
	pv := filepath.Join(t.TempDir(), "pv.pdf")
	if err := res.WriteProcesVerbal(pv); err != nil {
		t.Fatal(err)
	}
}

// Version 2 without an original file, and version 1: both compliant, no
// fingerprint stated.
func TestOpeningLeafWithoutOriginal(t *testing.T) {
	for name, opts := range map[string]testbundle.Options{"v2 empty": {Lines: 3, OpenV2: true}, "v1": {Lines: 3}} {
		t.Run(name, func(t *testing.T) {
			b := buildSynthetic(t, opts)
			res := verifySynthetic(t, b.Dir)
			if !res.OK() || res.Report.OriginalSHA256 != "" {
				t.Fatalf("compliant without a fingerprint expected: %v, %q", res.Report.Problems, res.Report.OriginalSHA256)
			}
			if strings.Contains(strings.Join(res.Summary, "\n"), "origine") {
				t.Fatal("nothing to state when no original file was sealed")
			}
		})
	}
}

// rewriteOpening changes opening.json in place.
func rewriteOpening(t *testing.T, dir string, change func(rec map[string]any)) {
	t.Helper()
	p := filepath.Join(dir, "opening.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]any
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	change(rec)
	out, _ := json.MarshalIndent(rec, "", "  ")
	if err := os.WriteFile(p, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A record that states another prefix, or other fields than the published
// ones, is refused: a fact must not be readable under another name.
func TestUnknownOrAlteredLeafFormatIsRefused(t *testing.T) {
	cases := map[string]func(rec map[string]any){
		"unknown version":               func(rec map[string]any) { rec["prefix"] = "mailstone-notify/open/v3" },
		"closing prefix on the opening": func(rec map[string]any) { rec["prefix"] = leafv.Close },
		"fields in another order": func(rec map[string]any) {
			f := rec["fields"].([]any)
			f[1], f[2] = f[2], f[1]
		},
		"a field removed": func(rec map[string]any) {
			f := rec["fields"].([]any)
			rec["fields"] = f[:len(f)-1]
		},
		"original fingerprint changed": func(rec map[string]any) {
			rec["facts"].(map[string]any)["original_sha256"] = strings.Repeat("ab", 32)
		},
		"original fingerprint not a hash": func(rec map[string]any) {
			rec["facts"].(map[string]any)["original_sha256"] = "workbook.xlsx"
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			b := buildSynthetic(t, testbundle.Options{Lines: 3, Original: []byte("workbook")})
			rewriteOpening(t, b.Dir, change)
			res := verifySynthetic(t, b.Dir)
			if res.OK() {
				t.Fatalf("an altered opening record must not be compliant (fingerprint stated: %q)", res.Report.OriginalSHA256)
			}
		})
	}
}

func TestKnownFormats(t *testing.T) {
	if f, ok := leafv.KnownFormat(leafv.OpenV2); !ok || f[len(f)-1] != "original_sha256" || len(f) != len(leafv.OpenFields)+1 {
		t.Fatalf("open/v2 is open/v1 followed by original_sha256: %v", f)
	}
	if len(leafv.OpenFields) != 8 {
		t.Fatal("building open/v2 must not have changed open/v1")
	}
	if _, ok := leafv.KnownFormat("mailstone-notify/open/v9"); ok {
		t.Fatal("an unknown prefix must not be known")
	}
}
