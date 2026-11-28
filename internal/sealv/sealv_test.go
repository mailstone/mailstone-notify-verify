package sealv

import (
	"os"
	"testing"
)

func TestSealedReport(t *testing.T) {
	data, err := os.ReadFile("testdata/rapport-cachete.pdf")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Verify(data)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Signed || !r.SignatureOK || !r.CoversWhole || r.SubFilter != "ETSI.CAdES.detached" {
		t.Fatalf("seal: %+v", r)
	}
	if r.Signer != "MailStone (cachet de test)" || r.SignerOrg != "MailStone" {
		t.Fatalf("signer %q / %q", r.Signer, r.SignerOrg)
	}
	if r.Timestamp == nil || !r.TimestampOK || r.SignedAt().IsZero() {
		t.Fatalf("timestamp: %+v", r.Timestamp)
	}
	if !r.OK() {
		t.Fatal("not OK")
	}
	if len(r.Files) != 5 || r.Files["preuve.csv"] == "" || r.Title == "" {
		t.Fatalf("metadata: title %q files %v", r.Title, r.Files)
	}
	// Any change breaks the signature.
	tampered := append([]byte(nil), data...)
	tampered[200] ^= 0x01
	r2, _ := Verify(tampered)
	if r2 == nil || r2.SignatureOK {
		t.Fatal("a tampered file still verifies")
	}
}

func TestUnsigned(t *testing.T) {
	r, err := Verify([]byte("%PDF-1.4\n%%EOF\n"))
	if err != nil || r.Signed || r.OK() {
		t.Fatalf("unsigned: %+v %v", r, err)
	}
}
