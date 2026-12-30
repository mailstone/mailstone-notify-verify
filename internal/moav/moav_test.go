package moav

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// The message of an attestation, against a vector shared with the carriers of
// the network and with the reading page.
func TestAttestMessage(t *testing.T) {
	id, _ := hex.DecodeString("5f0e063f13e2965a2b5731467526aab3ba18a45c20a059534854bf51dd08560a")
	fp, _ := hex.DecodeString("243262243130247272727272727272727272727272727272727272727272727272727272727272727272727272727272727272727272727272727272")
	got := AttestMessage([IdentityLen]byte(id), fp)
	if hex.EncodeToString(got[:]) != "1367d0b7bb93fd2adf78d6f9d0c48226138e01005ccbb4a288a453db389f9e4b" {
		t.Fatalf("attest message: %x", got)
	}
}

func TestParseGroupKey(t *testing.T) {
	for name, s := range map[string]string{"empty": "", "not hexadecimal": "zz", "too short": "abcd", "not on the curve": hex.EncodeToString(make([]byte, GroupKeyLen))} {
		if _, err := ParseGroupKey(s); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// An attestation as a network produces it: partial signatures of three
// carriers of a local test group (two out of three), combined in a browser by
// another library than the one used here. The fingerprint is the one of a
// throwaway code of that test.
func TestVerifyAttestationOfATestGroup(t *testing.T) {
	const (
		group       = "97ddba66414264871a72fe91b23a7fdbcca5b2c3e254695f22fc0abbe9713b4b0497bf9dfd3b30c91f77d1ce4a42919c0e517defb3e9f0d9ad152e45a423eef24cf6cde6b7f8e4592cfb859040477d1ac234707b724f5cf124f76e4d22f03411"
		identity    = "1cb137447be369e27e72d51f26f2f0d412d9cf263712ddf61229ba371f3fa896"
		fingerprint = "$2b$08$KgCuS7OpP0SP5AzKu7sVge7JbO3XElnHY9s2sGxUnF10GYDDVo6vG"
		attestation = "a2266c46cffba15cbb4f12004c8a71fa13963c46172acf0659e0fc8d6609afb25cdf4b76abefbaece6510a614c09b93b"
	)
	k, err := ParseGroupKey(group)
	if err != nil {
		t.Fatal(err)
	}
	if !k.VerifyAttestation(identity, fingerprint, attestation) {
		t.Fatal("the attestation of the group is refused")
	}
	other := "5a" + identity[2:]
	for name, c := range map[string][3]string{
		"another fingerprint":      {identity, fingerprint + "x", attestation},
		"another identity":         {other, fingerprint, attestation},
		"a signature cut short":    {identity, fingerprint, attestation[:94]},
		"a signature that is none": {identity, fingerprint, "zz"},
		"no fingerprint":           {identity, "", attestation},
		"an identity too short":    {identity[:62], fingerprint, attestation},
	} {
		if k.VerifyAttestation(c[0], c[1], c[2]) {
			t.Errorf("%s: accepted", name)
		}
	}
	// The key is used by several checks at once, and stays the same.
	done := make(chan bool)
	for i := 0; i < 8; i++ {
		go func() { done <- k.VerifyAttestation(identity, fingerprint, attestation) }()
	}
	for i := 0; i < 8; i++ {
		if !<-done {
			t.Fatal("refused when checked in parallel")
		}
	}
}

// The production group of MOA Network is built in: its key is known without
// any file from the operator, under its name, and it is the key whose
// fingerprint the reports print.
func TestProductionGroupIsBuiltIn(t *testing.T) {
	const fingerprint = "b2d5c4af1bf10d18eb50a0c6610a5aa6d6a0ef3ba1c047845203b16a065b9376"
	if len(builtin) != 1 {
		t.Fatalf("built-in groups: %d", len(builtin))
	}
	raw, err := hex.DecodeString(builtin[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	if got := sha256.Sum256(raw); hex.EncodeToString(got[:]) != fingerprint {
		t.Fatalf("fingerprint of the built-in key: %x", got)
	}
	g, ok := Known(strings.ToUpper(builtin[0].Key))
	if !ok || g.Added || g.Name != "secret-notify-prod" {
		t.Fatalf("production group: %+v %v", g, ok)
	}
	if _, ok := Known("97ddba66414264871a72fe91b23a7fdbcca5b2c3e254695f22fc0abbe9713b4b0497bf9dfd3b30c91f77d1ce4a42919c0e517defb3e9f0d9ad152e45a423eef24cf6cde6b7f8e4592cfb859040477d1ac234707b724f5cf124f76e4d22f03411"); ok {
		t.Fatal("a test group is known without being given")
	}
}
