package verify

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/bundle"
	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/pdfv"
)

// ------------------------------------------------------------- statuses

// StatusCount is the number of lines in one status.
type StatusCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

// DomainCount is the number of lines whose recipient is at one domain.
type DomainCount struct {
	Domain    string `json:"domain"`
	Count     int    `json:"count"`
	Delivered int    `json:"delivered"`
}

// Stats counts the lines of the result file by status and by domain.
type Stats struct {
	File         string        `json:"file"` // resultat.csv or preuve.csv
	Total        int           `json:"total"`
	Delivered    int           `json:"delivered"`
	NotDelivered int           `json:"notDelivered"`
	ByStatus     []StatusCount `json:"byStatus"`
	ByDomain     []DomainCount `json:"byDomain"`
}

// deliveredLabels are the statuses that mean "accepted by the recipient's
// server": the French label of resultat.csv, the code of preuve.csv.
var deliveredLabels = map[string]bool{"Acheminé": true, "delivered": true}

// resultFile returns the file the statuses are read from, its status and
// recipient columns.
func (w *Workspace) resultFile() (path, statusKey, recipientKey string, err error) {
	path = filepath.Join(w.Dir, "resultat.csv")
	statusKey = "ms_statut"
	if !exists(path) {
		path = filepath.Join(w.Dir, "preuve.csv")
		statusKey, recipientKey = "delivery_status", "recipient_email"
	}
	if !exists(path) {
		return "", "", "", errors.New("ni resultat.csv ni preuve.csv")
	}
	return path, statusKey, recipientKey, nil
}

type csvFile struct {
	f    *os.File
	r    *csv.Reader
	head []string
	sep  rune
}

func openCSV(path string) (*csvFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	br := bufio.NewReader(f)
	r := csv.NewReader(br)
	r.Comma = delimiter(br)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil {
		f.Close()
		return nil, err
	}
	return &csvFile{f: f, r: r, head: head, sep: r.Comma}, nil
}

func (c *csvFile) close() { c.f.Close() }

func (c *csvFile) column(key string, fallback func(string) bool) int {
	for i, h := range c.head {
		if h == key {
			return i
		}
	}
	if fallback != nil {
		for i, h := range c.head {
			if fallback(h) {
				return i
			}
		}
	}
	return -1
}

func mailColumn(h string) bool {
	l := strings.ToLower(h)
	return strings.Contains(l, "mail") || strings.Contains(l, "courriel")
}

// Stats reads the statuses of the campaign.
func (w *Workspace) Stats() (*Stats, error) {
	path, statusKey, recipientKey, err := w.resultFile()
	if err != nil {
		return nil, err
	}
	c, err := openCSV(path)
	if err != nil {
		return nil, err
	}
	defer c.close()
	si := c.column(statusKey, nil)
	ri := c.column(recipientKey, mailColumn)
	st := &Stats{File: filepath.Base(path)}
	byStatus := map[string]int{}
	byDomain := map[string]*DomainCount{}
	for {
		rec, err := c.r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		st.Total++
		status := ""
		if si >= 0 && si < len(rec) {
			status = rec[si]
		}
		byStatus[status]++
		delivered := deliveredLabels[status]
		if delivered {
			st.Delivered++
		}
		if ri >= 0 && ri < len(rec) {
			dom := strings.ToLower(strings.TrimSpace(rec[ri]))
			if at := strings.LastIndex(dom, "@"); at >= 0 {
				dom = dom[at+1:]
			} else {
				dom = "?"
			}
			d := byDomain[dom]
			if d == nil {
				d = &DomainCount{Domain: dom}
				byDomain[dom] = d
			}
			d.Count++
			if delivered {
				d.Delivered++
			}
		}
	}
	st.NotDelivered = st.Total - st.Delivered
	for s, n := range byStatus {
		st.ByStatus = append(st.ByStatus, StatusCount{Status: s, Count: n})
	}
	sort.Slice(st.ByStatus, func(i, j int) bool {
		if st.ByStatus[i].Count != st.ByStatus[j].Count {
			return st.ByStatus[i].Count > st.ByStatus[j].Count
		}
		return st.ByStatus[i].Status < st.ByStatus[j].Status
	})
	for _, d := range byDomain {
		st.ByDomain = append(st.ByDomain, *d)
	}
	sort.Slice(st.ByDomain, func(i, j int) bool {
		if st.ByDomain[i].Count != st.ByDomain[j].Count {
			return st.ByDomain[i].Count > st.ByDomain[j].Count
		}
		return st.ByDomain[i].Domain < st.ByDomain[j].Domain
	})
	return st, nil
}

// WriteNotDelivered writes the lines that were not delivered, in the format
// of the result file (same columns, same separator): the list of the
// recipients to reach another way. It returns the number of lines written.
func (w *Workspace) WriteNotDelivered(out string) (int, error) {
	path, statusKey, _, err := w.resultFile()
	if err != nil {
		return 0, err
	}
	c, err := openCSV(path)
	if err != nil {
		return 0, err
	}
	defer c.close()
	si := c.column(statusKey, nil)
	if si < 0 {
		return 0, fmt.Errorf("%s: colonne %s absente", filepath.Base(path), statusKey)
	}
	f, err := os.Create(out)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	wr := csv.NewWriter(f)
	wr.Comma = c.sep
	wr.UseCRLF = true
	if err := wr.Write(c.head); err != nil {
		return 0, err
	}
	n := 0
	for {
		rec, err := c.r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return n, err
		}
		if si < len(rec) && deliveredLabels[rec[si]] {
			continue
		}
		if err := wr.Write(rec); err != nil {
			return n, err
		}
		n++
	}
	wr.Flush()
	return n, wr.Error()
}

// ------------------------------------------------------- original file

// OriginalCheck compares a file the customer kept with what the opening
// leaf sealed before the first message left.
type OriginalCheck struct {
	Path           string `json:"path"`
	Size           int64  `json:"size"`
	SHA256         string `json:"sha256"`
	MatchesInput   bool   `json:"matchesInput"`
	MatchesHTML    bool   `json:"matchesHtml"`
	MatchesText    bool   `json:"matchesText"`
	SealedAt       string `json:"sealedAt"`  // created_at of the opening leaf
	LineCount      string `json:"lineCount"` // line_count of the opening leaf
	SealedInputSHA string `json:"sealedInputSha"`
	SealedInput    string `json:"sealedInput"`     // recu/input.csv when the bundle holds it
	SealedInputLen int64  `json:"sealedInputSize"` // its size
}

// CompareOriginal hashes the file and compares it with the opening leaf.
func (w *Workspace) CompareOriginal(path string) (*OriginalCheck, error) {
	if w.Kind != Proof || w.Bundle == nil || w.Bundle.Opening == nil {
		return nil, ErrNotProof
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	facts := w.Bundle.Opening.Facts
	h := leafv.SHA256Hex(data)
	c := &OriginalCheck{Path: path, Size: int64(len(data)), SHA256: h, MatchesInput: h == facts["input_sha256"], MatchesHTML: h == facts["html_sha256"],
		MatchesText: h == facts["text_sha256"], SealedAt: facts["created_at"], LineCount: facts["line_count"], SealedInputSHA: facts["input_sha256"]}
	if w.Bundle.MessagesRoot != "" {
		p := filepath.Join(w.Bundle.MessagesRoot, bundle.ReceivedDir, "input.csv")
		if fi, err := os.Stat(p); err == nil {
			c.SealedInput, c.SealedInputLen = bundle.ReceivedDir+"/input.csv", fi.Size()
		}
	}
	return c, nil
}

// ------------------------------------------------------ message preview

// Preview is the readable part of the exact message of a line: its main
// headers and its text part. Never the HTML: the page shows text only.
type Preview struct {
	MsID      string            `json:"msId"`
	Headers   map[string]string `json:"headers"`
	Text      string            `json:"text"`
	Truncated bool              `json:"truncated"`
	Size      int               `json:"size"`
	SHA256    string            `json:"sha256"`
	OK        bool              `json:"ok"` // the rebuilt message matches message_hash
	Pieces    []pdfv.PieceRow   `json:"pieces"`
}

const previewLimit = 20000

// MessagePreview rebuilds the exact message of a line and extracts what a
// reader can look at.
func (w *Workspace) MessagePreview(ctx context.Context, msID string) (*Preview, error) {
	if w.Kind != Proof {
		return nil, ErrNotProof
	}
	b := w.Bundle
	if b.MessagesRoot == "" {
		return nil, errors.New("E_NO_MESSAGE")
	}
	var row bundle.Row
	if err := b.ForEachRow(func(r bundle.Row) error {
		if r["ms_id"] == msID {
			row = r
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if row == nil {
		return nil, fmt.Errorf("line %s: %w", msID, ErrLineNotFound)
	}
	if row["message_hash"] == "" {
		return nil, errors.New("E_NO_MESSAGE")
	}
	m, err := b.Message(row)
	if err != nil {
		return nil, err
	}
	p := &Preview{MsID: msID, Headers: map[string]string{}, Size: len(m.Raw), SHA256: m.SHA256, OK: m.OK() && m.SHA256 == row["message_hash"]}
	for _, pc := range m.Info.Pieces {
		p.Pieces = append(p.Pieces, pdfv.PieceRow{Name: pc.Name, Size: pc.Size, SHA256: pc.SHA256, Inline: pc.Inline})
	}
	msg, err := mail.ReadMessage(bytes.NewReader(m.Raw))
	if err != nil {
		p.Text, p.Truncated = cut(string(m.Raw))
		return p, nil
	}
	dec := new(mime.WordDecoder)
	for _, h := range []string{"From", "To", "Subject", "Date", "Message-ID", "X-MailStone-Id", "X-MailStone-Campaign"} {
		if v := msg.Header.Get(h); v != "" {
			if d, err := dec.DecodeHeader(v); err == nil {
				v = d
			}
			p.Headers[h] = v
		}
	}
	text, found := textPart(msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), msg.Body, 0)
	if !found {
		text = "(ce message n'a pas de partie texte)"
	}
	p.Text, p.Truncated = cut(text)
	return p, nil
}

// textPart walks the MIME parts for the first text/plain one.
func textPart(contentType, encoding string, body io.Reader, depth int) (string, bool) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType = "text/plain"
	}
	if strings.HasPrefix(mediaType, "multipart/") && depth < 6 {
		mr := multipart.NewReader(body, params["boundary"])
		for {
			part, err := mr.NextPart()
			if err != nil {
				return "", false
			}
			if t, ok := textPart(part.Header.Get("Content-Type"), part.Header.Get("Content-Transfer-Encoding"), part, depth+1); ok {
				return t, true
			}
		}
	}
	if mediaType != "text/plain" {
		return "", false
	}
	var r io.Reader = body
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		r = quotedprintable.NewReader(body)
	}
	data, err := io.ReadAll(io.LimitReader(r, previewLimit*4))
	if err != nil && len(data) == 0 {
		return "", false
	}
	return string(data), true
}

func cut(s string) (string, bool) {
	if len(s) > previewLimit {
		return s[:previewLimit], true
	}
	return s, false
}

// PieceData returns the bytes of an attachment of the line, checked against
// the hash and size the message names, with the name to save it under.
func (w *Workspace) PieceData(ctx context.Context, msID, sha string) (name string, data []byte, err error) {
	p, err := w.MessagePreview(ctx, msID)
	if err != nil {
		return "", nil, err
	}
	for _, pc := range p.Pieces {
		if pc.SHA256 != sha {
			continue
		}
		data, err := os.ReadFile(filepath.Join(w.Bundle.MessagesRoot, bundle.PiecesDir, sha))
		if err != nil {
			return "", nil, err
		}
		if leafv.SHA256Hex(data) != sha || int64(len(data)) != pc.Size {
			return "", nil, fmt.Errorf("pièce %s : le fichier de pieces/ ne correspond pas à l'empreinte annoncée", sha[:12])
		}
		return pc.Name, data, nil
	}
	return "", nil, fmt.Errorf("pièce %s : absente du message", sha[:12])
}

var _ = time.Now
