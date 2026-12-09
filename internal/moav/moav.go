// Package moav verifies the attestations of MOA Network on the verification
// fingerprints of the codes it produced.
//
// When a code is produced by the network at the opening of a link, the
// browser of the recipient has the network attest the verification
// fingerprint it computed: the group of carriers signs (identity,
// fingerprint). The signature is a BLS signature on BLS12-381, in G1 (48
// bytes, compressed), checked with the public key of the group in G2 (96
// bytes): e(sig, g2) = e(H(message), pk). No secret is needed to check it.
package moav

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"

	bls "github.com/kilic/bls12-381"
)

const (
	// AttestInfo starts the bytes an attestation is hashed from.
	AttestInfo = "secretnotify/attest:v1"
	// DST is the domain of the hashing to the curve (RFC 9380).
	DST = "BLS_SIG_BLS12381G1_XMD:SHA-256_SSWU_RO_NUL_"

	GroupKeyLen  = 96
	SignatureLen = 48
	IdentityLen  = 32
)

// AttestMessage is the 32 bytes the group signs: the SHA-256 of AttestInfo,
// the identity, the length of the fingerprint on 4 bytes (big-endian), and the
// fingerprint as the system of the issuer imports it.
func AttestMessage(identity [IdentityLen]byte, fingerprint []byte) [32]byte {
	buf := make([]byte, 0, len(AttestInfo)+IdentityLen+4+len(fingerprint))
	buf = append(buf, AttestInfo...)
	buf = append(buf, identity[:]...)
	buf = binary.BigEndian.AppendUint32(buf, uint32(len(fingerprint)))
	buf = append(buf, fingerprint...)
	return sha256.Sum256(buf)
}

// GroupKey is the public key of the group.
type GroupKey struct{ p *bls.PointG2 }

// ParseGroupKey reads the public key of the group (hexadecimal, compressed G2).
func ParseGroupKey(s string) (*GroupKey, error) {
	raw, err := hex.DecodeString(s)
	if err != nil || len(raw) != GroupKeyLen {
		return nil, errors.New("the key of the group is 96 bytes in hexadecimal")
	}
	g2 := bls.NewG2()
	p, err := g2.FromCompressed(raw)
	if err != nil || g2.IsZero(p) || !g2.InCorrectSubgroup(p) {
		return nil, errors.New("the key of the group is not a point of the curve")
	}
	return &GroupKey{p: p}, nil
}

// Verify tells whether signature (compressed G1) is the one of the group on
// message. It is safe for concurrent use.
func (k *GroupKey) Verify(message, signature []byte) bool {
	if len(signature) != SignatureLen {
		return false
	}
	g1 := bls.NewG1()
	sig, err := g1.FromCompressed(signature)
	if err != nil || g1.IsZero(sig) || !g1.InCorrectSubgroup(sig) {
		return false
	}
	h, err := g1.HashToCurve(message, []byte(DST))
	if err != nil {
		return false
	}
	// e(sig, g2) · e(H(m), pk)^-1 = 1
	e := bls.NewEngine()
	e.AddPair(sig, e.G2.One())
	// The engine normalises the points it is given in place: each call works
	// on its own copy of the key.
	e.AddPairInv(h, new(bls.PointG2).Set(k.p))
	return e.Check()
}

// VerifyAttestation checks the attestation of the group on a fingerprint for
// an identity, both as the files give them (identity and attestation in
// hexadecimal).
func (k *GroupKey) VerifyAttestation(identity, fingerprint, attestation string) bool {
	id, err := hex.DecodeString(identity)
	if err != nil || len(id) != IdentityLen || fingerprint == "" {
		return false
	}
	sig, err := hex.DecodeString(attestation)
	if err != nil {
		return false
	}
	msg := AttestMessage([IdentityLen]byte(id), []byte(fingerprint))
	return k.Verify(msg[:], sig)
}
