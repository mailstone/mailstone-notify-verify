package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mailstone/mailstone-notify-verify/internal/testbundle"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
)

// The token tool reads a token of the synthetic bundle: without the
// throwaway authority the chain fails, with it everything holds, and the
// expected hash decides the coverage line.
func TestCheckToken(t *testing.T) {
	b, err := testbundle.Build(t.TempDir(), testbundle.Options{Lines: 2})
	if err != nil {
		t.Fatal(err)
	}
	a := &App{}
	tok := filepath.Join(b.Dir, "tsa", "open-1.tsr")
	before, err := a.CheckToken(tok, "")
	if err != nil {
		t.Fatal(err)
	}
	if !before.SignatureOK || before.ChainOK || before.CoversExpected || before.Signer == "" {
		t.Fatalf("before trust: %+v", before)
	}
	if err := tsav.AddAnchors(b.AnchorsPEM); err != nil {
		t.Fatal(err)
	}
	after, err := a.CheckToken(tok, strings.ToUpper(before.Imprint))
	if err != nil {
		t.Fatal(err)
	}
	if !after.SignatureOK || !after.ChainOK || !after.CoversExpected || after.Anchor == "" || after.SHA256 == "" {
		t.Fatalf("after trust: %+v", after)
	}
	wrong, _ := a.CheckToken(tok, strings.Repeat("00", 32))
	if wrong.CoversExpected {
		t.Fatal("a wrong expected hash must not be covered")
	}
	if _, err := a.CheckToken(filepath.Join(b.Dir, "preuve.csv"), ""); err == nil {
		t.Fatal("a CSV is not a token")
	}
	f := a.GetFormats()
	if len(f.Leaves) != 11 || f.Rules.Tree == "" { // open v1 and v2, emission, delivery, link, code deposit, reading event, close, then the three leaves of an SMS
		t.Fatalf("formats %+v", f)
	}
	_ = os.Remove
}
