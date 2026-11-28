package tsav

import (
	"os"
	"strings"
	"testing"
)

// A real token of the 11/11/2026 campaign (close-1): signed by Uanataca's
// TSU01, whose issuer CA1 2021 is among the embedded anchors.
func TestUanatacaTokenChainsToTheEmbeddedAnchors(t *testing.T) {
	tsr, err := os.ReadFile("testdata/uanataca-tsu01.tsr")
	if err != nil {
		t.Fatal(err)
	}
	root := "42b12e3c12ba9a410ec5c29f8c0201c033b330a2b23e1680e131229d5e6dc4cb"
	res, err := Verify(tsr, root)
	if err != nil {
		t.Fatal(err)
	}
	if !res.SignatureOK || !res.CoversHash || !strings.Contains(res.Signer, "TSU01") {
		t.Fatalf("signature %v covers %v signer %q", res.SignatureOK, res.CoversHash, res.Signer)
	}
	if !res.ChainOK || res.Anchor != "UANATACA CA1 2021" || !strings.Contains(res.ChainNote, "UANATACA CA1 2021") {
		t.Fatalf("chain: ok=%v anchor=%q note=%q", res.ChainOK, res.Anchor, res.ChainNote)
	}
	if res.GenTime.Year() != 2026 || res.Serial != "6547415679850874244" {
		t.Fatalf("time %s serial %s", res.GenTime, res.Serial)
	}
}

// Without the authority among the anchors, the signature still holds but the
// chain does not: the verdict must say so.
func TestUnknownAuthorityIsReported(t *testing.T) {
	tsr, _ := os.ReadFile("testdata/uanataca-tsu01.tsr")
	defer SetAnchors(embeddedAnchors)
	SetAnchors(nil)
	res, err := Verify(tsr, "42b12e3c12ba9a410ec5c29f8c0201c033b330a2b23e1680e131229d5e6dc4cb")
	if err != nil {
		t.Fatal(err)
	}
	if !res.SignatureOK || res.ChainOK || !strings.Contains(res.ChainNote, "not established") {
		t.Fatalf("signature %v chain %v note %q", res.SignatureOK, res.ChainOK, res.ChainNote)
	}
	// Given back through AddAnchors (the --tsa-anchors path), the chain holds again.
	if err := AddAnchors(embeddedAnchors); err != nil {
		t.Fatal(err)
	}
	if res, _ = Verify(tsr, "42b12e3c12ba9a410ec5c29f8c0201c033b330a2b23e1680e131229d5e6dc4cb"); !res.ChainOK {
		t.Fatalf("after AddAnchors: %q", res.ChainNote)
	}
	if err := AddAnchors([]byte("not a pem")); err == nil {
		t.Fatal("an anchors file without certificate must be refused")
	}
}
