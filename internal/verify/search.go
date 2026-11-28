package verify

import (
	"bufio"
	"encoding/csv"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Hit is a line matching a search.
type Hit struct {
	MsID      string
	Status    string // ms_statut of resultat.csv, or delivery_status of preuve.csv
	Recipient string
	// Field and Value say where the text was found: the first matching
	// column and its content, so that the reader sees why the line matched.
	Field string
	Value string
	Row   map[string]string // the whole row of the file searched
}

// FindLines searches the lines of the deliverable for a text, case
// insensitively, in every column: resultat.csv when it is there (the
// customer's own columns, then ms_id, ms_statut, ms_date, ms_detail), else
// preuve.csv. It returns the first limit hits and the number of hits.
func (w *Workspace) FindLines(query string, limit int) ([]Hit, int, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, 0, errors.New("empty search")
	}
	path := filepath.Join(w.Dir, "resultat.csv")
	statusKey, recipientKey := "ms_statut", ""
	if !exists(path) {
		path = filepath.Join(w.Dir, "preuve.csv")
		statusKey, recipientKey = "delivery_status", "recipient_email"
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	br := bufio.NewReader(f)
	r := csv.NewReader(br)
	r.Comma = delimiter(br)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil {
		return nil, 0, err
	}
	if recipientKey == "" {
		for _, h := range head {
			if l := strings.ToLower(h); strings.Contains(l, "mail") || strings.Contains(l, "courriel") {
				recipientKey = h
				break
			}
		}
	}
	var hits []Hit
	total := 0
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return hits, total, err
		}
		match := false
		field, value := "", ""
		row := make(map[string]string, len(head))
		for i, h := range head {
			if i < len(rec) {
				row[h] = rec[i]
				if !match && strings.Contains(strings.ToLower(rec[i]), q) {
					match, field, value = true, h, rec[i]
				}
			}
		}
		if !match {
			continue
		}
		total++
		if limit <= 0 || len(hits) < limit {
			hits = append(hits, Hit{MsID: row["ms_id"], Status: row[statusKey], Recipient: row[recipientKey], Field: field, Value: value, Row: row})
		}
	}
	return hits, total, nil
}

// delimiter guesses the separator of a CSV file from its first line: the
// customer's file keeps its own format.
func delimiter(br *bufio.Reader) rune {
	peek, _ := br.Peek(64 << 10)
	line := string(peek)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	best, n := ';', strings.Count(line, ";")
	for _, c := range []struct {
		r rune
		s string
	}{{',', ","}, {'\t', "\t"}, {'|', "|"}} {
		if k := strings.Count(line, c.s); k > n {
			best, n = c.r, k
		}
	}
	return best
}
