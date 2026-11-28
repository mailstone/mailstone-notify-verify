// Package sealv checks the electronic seal of a MailStone Notify PDF (the
// campaign report, an attestation): a PAdES signature covering the whole
// file, verified against the certificate it carries, with the timestamp
// token embedded in it; and the metadata the seal covers, which name the
// files of the bundle (Keywords « msn-files name=sha256 … ») or the leaves
// of a line (« msn-leaves emission=… delivery=… »).
//
// What it does not do: decide whether the certificate is trusted. It reports
// its subject and issuer; the reader decides, as for any signed document.
package sealv

import (
	"bytes"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/digitorus/pdf"
	"github.com/smallstep/pkcs7"

	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
)

// Result of a check.
type Result struct {
	Signed        bool
	SubFilter     string
	CoversWhole   bool // the signed ranges cover the whole file except the signature itself
	SignatureOK   bool
	SignatureNote string
	Signer        string // subject common name of the seal certificate
	SignerOrg     string
	Issuer        string
	NotBefore     time.Time
	NotAfter      time.Time
	Timestamp     *tsav.Result // the embedded token, when there is one
	TimestampOK   bool         // the token verifies and covers the signature value
	Title         string
	Subject       string
	Keywords      string
	Files         map[string]string // from msn-files
	Leaves        map[string]string // from msn-leaves
}

// SignedAt is the time the seal was timestamped (zero without a token).
func (r *Result) SignedAt() time.Time {
	if r != nil && r.Timestamp != nil && r.TimestampOK {
		return r.Timestamp.GenTime
	}
	return time.Time{}
}

// OK says the seal is structurally valid: signature verified over the whole
// file, and the token (if any) verified over the signature.
func (r *Result) OK() bool {
	return r != nil && r.Signed && r.SignatureOK && r.CoversWhole && (r.Timestamp == nil || r.TimestampOK)
}

var (
	byteRangeRe = regexp.MustCompile(`/ByteRange\s*\[\s*(\d+)\s+(\d+)\s+(\d+)\s+(\d+)\s*\]`)
	subFilterRe = regexp.MustCompile(`/SubFilter\s*/([A-Za-z0-9.]+)`)
	oidTSToken  = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 16, 2, 14}
)

// Verify checks the (last) signature of the PDF.
func Verify(data []byte) (*Result, error) {
	res := &Result{}
	res.Title, res.Subject, res.Keywords = info(data)
	res.Files, res.Leaves = parseKeywords(res.Keywords)
	ms := byteRangeRe.FindAllSubmatch(data, -1)
	if len(ms) == 0 {
		return res, nil
	}
	m := ms[len(ms)-1]
	var r [4]int
	for i := 0; i < 4; i++ {
		r[i], _ = strconv.Atoi(string(m[i+1]))
	}
	a, b, c, d := r[0], r[1], r[2], r[3]
	if a < 0 || b < 0 || c < a+b || c+d > len(data) {
		return res, fmt.Errorf("ByteRange out of the file")
	}
	res.Signed = true
	res.CoversWhole = a == 0 && c+d == len(data)
	if sf := subFilterRe.FindSubmatch(data[max(0, a+b-4096):min(len(data), c+4096)]); sf != nil {
		res.SubFilter = string(sf[1])
	} else if sf := subFilterRe.FindSubmatch(data); sf != nil {
		res.SubFilter = string(sf[1])
	}
	gap := bytes.TrimSpace(data[a+b : c])
	if len(gap) < 2 || gap[0] != '<' || gap[len(gap)-1] != '>' {
		return res, fmt.Errorf("signature contents not found between the signed ranges")
	}
	raw, err := hex.DecodeString(string(bytes.TrimSpace(gap[1 : len(gap)-1])))
	if err != nil {
		return res, fmt.Errorf("signature contents: %w", err)
	}
	var der asn1.RawValue
	if _, err := asn1.Unmarshal(raw, &der); err != nil {
		return res, fmt.Errorf("signature CMS: %w", err)
	}
	p7, err := pkcs7.Parse(der.FullBytes)
	if err != nil {
		return res, fmt.Errorf("signature CMS: %w", err)
	}
	signed := make([]byte, 0, b+d)
	signed = append(signed, data[a:a+b]...)
	signed = append(signed, data[c:c+d]...)
	p7.Content = signed
	if err := p7.Verify(); err != nil {
		res.SignatureNote = "signature failed: " + err.Error()
	} else {
		res.SignatureOK, res.SignatureNote = true, "signature verified over the signed ranges"
	}
	if cert := p7.GetOnlySigner(); cert != nil {
		res.Signer, res.Issuer = cert.Subject.CommonName, cert.Issuer.CommonName
		if len(cert.Subject.Organization) > 0 {
			res.SignerOrg = cert.Subject.Organization[0]
		}
		res.NotBefore, res.NotAfter = cert.NotBefore, cert.NotAfter
	}
	if len(p7.Signers) == 1 {
		si := p7.Signers[0]
		sum := sha256.Sum256(si.EncryptedDigest)
		for _, attr := range si.UnauthenticatedAttributes {
			if !attr.Type.Equal(oidTSToken) {
				continue
			}
			tok, terr := tsav.VerifyToken(attr.Value.Bytes, hex.EncodeToString(sum[:]))
			if terr != nil {
				res.Timestamp = &tsav.Result{SignatureNote: terr.Error()}
				break
			}
			res.Timestamp = tok
			res.TimestampOK = tok.SignatureOK && tok.CoversHash
			break
		}
	}
	return res, nil
}

// info reads the document information dictionary, tolerating malformed files.
func info(data []byte) (title, subject, keywords string) {
	defer func() { _ = recover() }()
	rdr, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return
	}
	i := rdr.Trailer().Key("Info")
	return i.Key("Title").Text(), i.Key("Subject").Text(), i.Key("Keywords").Text()
}

// parseKeywords reads « msn-files a=b … » or « msn-leaves a=b … ».
func parseKeywords(k string) (files, leaves map[string]string) {
	fields := strings.Fields(k)
	if len(fields) == 0 {
		return nil, nil
	}
	m := map[string]string{}
	for _, f := range fields[1:] {
		if i := strings.LastIndex(f, "="); i > 0 {
			m[f[:i]] = strings.ToLower(f[i+1:])
		}
	}
	switch fields[0] {
	case "msn-files":
		return m, nil
	case "msn-leaves":
		return nil, m
	}
	return nil, nil
}
