// Package tsav opens an RFC 3161 TimeStampResp and checks that its token
// covers a given hash: structure, PKIStatus, CMS signature (RSA PKCS#1 and
// RSASSA-PSS), timestamping EKU, messageImprint, and the signer's
// certificate chain up to a trusted timestamping authority.
package tsav

import (
	"crypto/x509"
	_ "embed"
	"encoding/asn1"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/digitorus/timestamp"
	"github.com/smallstep/pkcs7"
)

// Trust anchors of the timestamping authorities the verifier recognises:
// the certification authorities listed, as identities of the qualified
// timestamping service, on the eIDAS trusted list (provenance and
// fingerprints in the file's header). A chain is accepted when it reaches
// one of them; the anchors need not be self-signed roots.
//
//go:embed anchors/uanataca-anchors.pem
var embeddedAnchors []byte

var (
	anchorsMu sync.RWMutex
	anchors   = mustPool(embeddedAnchors)
	// anchorNames lets the result name the authority a chain reached.
	anchorNames = subjects(embeddedAnchors)
)

// AddAnchors adds the PEM certificates of pemData to the trust anchors (for
// a token of another authority, given by the operator with --tsa-anchors).
func AddAnchors(pemData []byte) error {
	certs, err := parsePEM(pemData)
	if err != nil {
		return err
	}
	if len(certs) == 0 {
		return fmt.Errorf("no certificate in the anchors file")
	}
	anchorsMu.Lock()
	defer anchorsMu.Unlock()
	for _, c := range certs {
		anchors.AddCert(c)
		anchorNames[string(c.RawSubject)] = c.Subject.CommonName
	}
	return nil
}

// SetAnchors replaces the trust anchors (tests).
func SetAnchors(pemData []byte) {
	anchorsMu.Lock()
	defer anchorsMu.Unlock()
	anchors = mustPool(pemData)
	anchorNames = subjects(pemData)
}

func mustPool(pemData []byte) *x509.CertPool {
	pool := x509.NewCertPool()
	certs, _ := parsePEM(pemData)
	for _, c := range certs {
		pool.AddCert(c)
	}
	return pool
}

func subjects(pemData []byte) map[string]string {
	m := map[string]string{}
	certs, _ := parsePEM(pemData)
	for _, c := range certs {
		m[string(c.RawSubject)] = c.Subject.CommonName
	}
	return m
}

func parsePEM(pemData []byte) ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	for {
		block, rest := pem.Decode(pemData)
		if block == nil {
			return out, nil
		}
		pemData = rest
		if block.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return out, fmt.Errorf("anchors: %w", err)
		}
		out = append(out, c)
	}
}

// Result describes a verified token.
type Result struct {
	GenTime       time.Time
	Serial        string
	Signer        string
	Issuer        string
	HashAlgo      string
	Imprint       string
	SignatureOK   bool
	SignatureNote string
	CoversHash    bool
	// ChainOK says whether the signer's certificate chains, at the token's
	// time, up to one of the trust anchors; Anchor names it.
	ChainOK   bool
	ChainNote string
	Anchor    string
}

type tstInfo struct {
	Version        int
	Policy         asn1.ObjectIdentifier
	MessageImprint struct {
		HashAlgorithm asn1.RawValue
		HashedMessage []byte
	}
	SerialNumber *big.Int
	GenTime      time.Time
}

// Verify opens a TimeStampResp and checks its token against hashHex (a
// 32-byte SHA-256).
func Verify(tsr []byte, hashHex string) (*Result, error) {
	var outer asn1.RawValue
	if _, err := asn1.Unmarshal(tsr, &outer); err != nil {
		return nil, fmt.Errorf("TimeStampResp: %w", err)
	}
	var statusSeq asn1.RawValue
	token, err := asn1.Unmarshal(outer.Bytes, &statusSeq)
	if err != nil {
		return nil, fmt.Errorf("PKIStatusInfo: %w", err)
	}
	var status int
	if _, err := asn1.Unmarshal(statusSeq.Bytes, &status); err != nil {
		return nil, fmt.Errorf("PKIStatus: %w", err)
	}
	if status > 1 {
		return nil, fmt.Errorf("PKIStatus %d: token not granted", status)
	}
	if len(token) == 0 {
		return nil, fmt.Errorf("no TimeStampToken")
	}
	res, err := VerifyToken(token, hashHex)
	if err != nil {
		return nil, err
	}
	if ts, err := timestamp.ParseResponse(tsr); err == nil && ts.HashAlgorithm != 0 {
		res.HashAlgo = ts.HashAlgorithm.String()
	}
	return res, nil
}

// VerifyToken checks a bare TimeStampToken (the CMS ContentInfo, as embedded
// in a PAdES signature or extracted from a response) against hashHex.
func VerifyToken(token []byte, hashHex string) (*Result, error) {
	p7, err := pkcs7.Parse(token)
	if err != nil {
		return nil, fmt.Errorf("PKCS7: %w", err)
	}
	res := &Result{}
	signer := p7.GetOnlySigner()
	if signer == nil {
		return nil, fmt.Errorf("no signer certificate")
	}
	res.Signer, res.Issuer = signer.Subject.CommonName, signer.Issuer.CommonName
	eku := false
	for _, u := range signer.ExtKeyUsage {
		if u == x509.ExtKeyUsageTimeStamping {
			eku = true
		}
	}
	if !eku {
		return nil, fmt.Errorf("signer %q lacks the timeStamping extended key usage", res.Signer)
	}
	if err := p7.Verify(); err == nil {
		res.SignatureOK, res.SignatureNote = true, "CMS signature verified"
	} else if strings.Contains(err.Error(), "unsupported algorithm") {
		if perr := verifyRSAPSSTimestamp(token, signer); perr == nil {
			res.SignatureOK, res.SignatureNote = true, "RSASSA-PSS signature verified"
		} else {
			res.SignatureNote = "RSASSA-PSS signature failed: " + perr.Error()
		}
	} else {
		res.SignatureNote = "signature failed: " + err.Error()
	}
	var tst tstInfo
	if _, err := asn1.Unmarshal(p7.Content, &tst); err != nil {
		return nil, fmt.Errorf("TSTInfo: %w", err)
	}
	res.GenTime = tst.GenTime.UTC()
	if tst.SerialNumber != nil {
		res.Serial = new(big.Int).Abs(tst.SerialNumber).String()
	}
	res.Imprint = hex.EncodeToString(tst.MessageImprint.HashedMessage)
	res.CoversHash = strings.EqualFold(res.Imprint, hashHex)
	if ts, err := timestamp.Parse(token); err == nil && ts.HashAlgorithm != 0 {
		res.HashAlgo = ts.HashAlgorithm.String()
	}
	if res.HashAlgo == "" {
		res.HashAlgo = "SHA-256"
	}
	res.ChainOK, res.Anchor, res.ChainNote = verifyChain(signer, p7.Certificates, res.GenTime)
	return res, nil
}

// verifyChain checks that the signer chains, at the token's time, to a trust
// anchor; the other certificates of the token serve as intermediates.
func verifyChain(signer *x509.Certificate, carried []*x509.Certificate, at time.Time) (bool, string, string) {
	inter := x509.NewCertPool()
	for _, c := range carried {
		if c != signer {
			inter.AddCert(c)
		}
	}
	anchorsMu.RLock()
	roots, names := anchors, anchorNames
	anchorsMu.RUnlock()
	chains, err := signer.Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, CurrentTime: at,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageTimeStamping}})
	if err != nil {
		return false, "", "chain to a trusted timestamping authority not established: " + err.Error()
	}
	last := chains[0][len(chains[0])-1]
	name := names[string(last.RawSubject)]
	if name == "" {
		name = last.Subject.CommonName
	}
	return true, name, "chain verified up to " + name
}
