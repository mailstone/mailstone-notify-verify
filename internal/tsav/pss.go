package tsav

import (
	"crypto"
	"crypto/rsa"
	_ "crypto/sha256"
	_ "crypto/sha512"
	"crypto/x509"
	"encoding/asn1"
	"fmt"
)

// F6 — RSASSA-PSS verification for RFC 3161 TimeStampToken CMS signatures.
//
// smallstep/pkcs7 (and the Go stdlib x509.CheckSignature it delegates to)
// reject id-RSASSA-PSS (OID 1.2.840.113549.1.1.10) with "unsupported
// algorithm", which previously forced a chain-only fallback that DID NOT
// verify the signature. Our qualified TSA (MailStone TimeStamp) signs with
// RSASSA-PSS, so we implement the verification ourselves: rebuild the signed
// attributes as a DER SET, read the PSS parameters from the signatureAlgorithm,
// and call crypto/rsa.VerifyPSS against the signer certificate's public key.

var (
	oidRSASSAPSS             = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 10}
	oidSHA256                = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}
	oidSHA384                = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 2}
	oidSHA512                = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 3}
	oidContentTypeSignedData = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}
)

type algorithmIdentifier struct {
	Algorithm  asn1.ObjectIdentifier
	Parameters asn1.RawValue `asn1:"optional"`
}

// rsaPSSParams mirrors RFC 4055 RSASSA-PSS-params. Every field is an explicitly
// tagged optional with a DEFAULT, so absent fields fall back per spec.
type rsaPSSParams struct {
	HashAlgorithm    algorithmIdentifier `asn1:"optional,explicit,tag:0"`
	MaskGenAlgorithm algorithmIdentifier `asn1:"optional,explicit,tag:1"`
	SaltLength       int                 `asn1:"optional,explicit,tag:2,default:20"`
	TrailerField     int                 `asn1:"optional,explicit,tag:3,default:1"`
}

// verifyRSAPSSTimestamp verifies the RSASSA-PSS CMS signature of the given
// TimeStampToken (the inner PKCS#7 SignedData bytes) against signerCert's
// public key. Returns nil on a valid signature.
func verifyRSAPSSTimestamp(tokenBytes []byte, signerCert *x509.Certificate) error {
	pub, ok := signerCert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return fmt.Errorf("tsa pss: signer key is not RSA")
	}

	signedAttrsSET, sigAlg, signature, err := extractSignerInfo(tokenBytes)
	if err != nil {
		return err
	}
	if !sigAlg.Algorithm.Equal(oidRSASSAPSS) {
		return fmt.Errorf("tsa pss: signature algorithm is not RSASSA-PSS (%s)", sigAlg.Algorithm)
	}

	hash, saltLen, err := pssParamsToHash(sigAlg.Parameters)
	if err != nil {
		return err
	}

	h := hash.New()
	h.Write(signedAttrsSET)
	digest := h.Sum(nil)

	if err := rsa.VerifyPSS(pub, hash, digest, signature, &rsa.PSSOptions{
		SaltLength: saltLen,
		Hash:       hash,
	}); err != nil {
		return fmt.Errorf("tsa pss: signature verification failed: %w", err)
	}
	return nil
}

// extractSignerInfo walks the CMS ContentInfo → SignedData → SignerInfos[0],
// returning the signed attributes re-encoded as a DER SET (the bytes actually
// signed), the signatureAlgorithm, and the raw signature.
func extractSignerInfo(tokenBytes []byte) (signedAttrsSET []byte, sigAlg algorithmIdentifier, signature []byte, err error) {
	// ContentInfo ::= SEQUENCE { contentType OID, content [0] EXPLICIT SignedData }
	var ci asn1.RawValue
	if _, err = asn1.Unmarshal(tokenBytes, &ci); err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: parse ContentInfo: %w", err)
	}
	var contentType asn1.ObjectIdentifier
	afterOID, err := asn1.Unmarshal(ci.Bytes, &contentType)
	if err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: parse contentType: %w", err)
	}
	if !contentType.Equal(oidContentTypeSignedData) {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: not signed-data content")
	}
	// content [0] EXPLICIT — its .Bytes is the SignedData SEQUENCE.
	var content0 asn1.RawValue
	if _, err = asn1.Unmarshal(afterOID, &content0); err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: parse [0] content: %w", err)
	}
	// SignedData SEQUENCE — scan its fields (version, digestAlgorithms SET,
	// encapContentInfo, [0] certs OPT, [1] crls OPT, signerInfos SET) and grab
	// the last SET, which is signerInfos.
	var sd asn1.RawValue
	if _, err = asn1.Unmarshal(content0.Bytes, &sd); err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: parse SignedData: %w", err)
	}
	signerInfos, err := lastSetElement(sd.Bytes)
	if err != nil {
		return nil, sigAlg, nil, err
	}

	// signerInfos is SET OF SignerInfo — take the first SignerInfo SEQUENCE.
	var firstSigner asn1.RawValue
	if _, err = asn1.Unmarshal(signerInfos, &firstSigner); err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: parse SignerInfos: %w", err)
	}

	// SignerInfo ::= SEQUENCE { version, sid, digestAlgorithm,
	//   signedAttrs [0] IMPLICIT SET OPTIONAL, signatureAlgorithm, signature }
	rest := firstSigner.Bytes
	// version
	var version asn1.RawValue
	if rest, err = asn1.Unmarshal(rest, &version); err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: signer version: %w", err)
	}
	// sid (IssuerAndSerialNumber or [0] subjectKeyIdentifier)
	var sid asn1.RawValue
	if rest, err = asn1.Unmarshal(rest, &sid); err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: signer sid: %w", err)
	}
	// digestAlgorithm
	var digestAlg asn1.RawValue
	if rest, err = asn1.Unmarshal(rest, &digestAlg); err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: signer digestAlg: %w", err)
	}
	// signedAttrs [0] IMPLICIT — present for a TSA token. Class 2 (context),
	// tag 0. The signature is computed over these attributes re-encoded with a
	// universal SET tag (0x31), NOT the [0] IMPLICIT tag (0xA0).
	var next asn1.RawValue
	if rest, err = asn1.Unmarshal(rest, &next); err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: signer field after digestAlg: %w", err)
	}
	if next.Class != asn1.ClassContextSpecific || next.Tag != 0 {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: expected signedAttrs [0], got class=%d tag=%d", next.Class, next.Tag)
	}
	signedAttrsSET = reTagAsSet(next.Bytes)

	// signatureAlgorithm
	if rest, err = asn1.Unmarshal(rest, &sigAlg); err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: signatureAlgorithm: %w", err)
	}
	// signature OCTET STRING
	if _, err = asn1.Unmarshal(rest, &signature); err != nil {
		return nil, sigAlg, nil, fmt.Errorf("tsa pss: signature: %w", err)
	}
	return signedAttrsSET, sigAlg, signature, nil
}

// lastSetElement scans a SEQUENCE's raw inner bytes and returns the content
// (.Bytes) of the LAST top-level element whose tag is SET — the signerInfos.
func lastSetElement(seqInner []byte) ([]byte, error) {
	var found []byte
	rest := seqInner
	for len(rest) > 0 {
		var v asn1.RawValue
		var err error
		rest, err = asn1.Unmarshal(rest, &v)
		if err != nil {
			return nil, fmt.Errorf("tsa pss: scan SignedData: %w", err)
		}
		if v.Class == asn1.ClassUniversal && v.Tag == asn1.TagSet {
			found = v.Bytes
		}
	}
	if found == nil {
		return nil, fmt.Errorf("tsa pss: signerInfos SET not found")
	}
	return found, nil
}

// reTagAsSet returns the DER of `content` wrapped in a universal SET (0x31)
// header, used to reconstruct the exact bytes the signer signed from the
// [0] IMPLICIT signedAttrs content.
func reTagAsSet(content []byte) []byte {
	out, _ := asn1.Marshal(asn1.RawValue{
		Class:      asn1.ClassUniversal,
		Tag:        asn1.TagSet,
		IsCompound: true,
		Bytes:      content,
	})
	return out
}

// pssParamsToHash reads the RSASSA-PSS parameters and returns the hash function
// and salt length. Absent parameters default per RFC 4055 (SHA-1, salt 20),
// but qualified TSAs populate SHA-256/384/512 explicitly.
func pssParamsToHash(params asn1.RawValue) (crypto.Hash, int, error) {
	if len(params.FullBytes) == 0 {
		return crypto.SHA1, 20, nil
	}
	var p rsaPSSParams
	if _, err := asn1.Unmarshal(params.FullBytes, &p); err != nil {
		return 0, 0, fmt.Errorf("tsa pss: parse PSS params: %w", err)
	}
	hash := crypto.SHA1
	switch {
	case p.HashAlgorithm.Algorithm.Equal(oidSHA256):
		hash = crypto.SHA256
	case p.HashAlgorithm.Algorithm.Equal(oidSHA384):
		hash = crypto.SHA384
	case p.HashAlgorithm.Algorithm.Equal(oidSHA512):
		hash = crypto.SHA512
	case len(p.HashAlgorithm.Algorithm) == 0:
		// default SHA-1 (already set)
	default:
		return 0, 0, fmt.Errorf("tsa pss: unsupported PSS hash %s", p.HashAlgorithm.Algorithm)
	}
	return hash, p.SaltLength, nil
}
