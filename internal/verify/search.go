package verify

import (
	"bufio"
	"errors"
	"io"
	"strings"

	"github.com/mailstone/mailstone-notify-verify/internal/bundle"
	"github.com/mailstone/mailstone-notify-verify/internal/fsx"
)

// Hit is a line matching a search.
type Hit struct {
	MsID      string
	Status    string // ms_statut of resultat.csv, or delivery_status of preuve.csv
	Recipient string
	// Link, for a campaign of confidential codes: "read" when the content of
	// the link of the line (or of a link that renewed it) was handed over,
	// "unread" when it was deposited and never read, "" without a link. It is
	// what codes.csv says; the verification of the line proves it.
	Link string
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
	name := "resultat.csv"
	statusKey, recipientKey := "ms_statut", ""
	if !fsx.Exists(w.FS, name) {
		name = "preuve.csv"
		statusKey, recipientKey = "delivery_status", w.recipientColumn()
	}
	c, err := openCSV(w.FS, name)
	if err != nil {
		return nil, 0, err
	}
	defer c.close()
	head, r := c.head, c.r
	if recipientKey == "" && !w.sms() {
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
	if err := w.linkStates(hits); err != nil {
		return hits, total, err
	}
	if recipientKey == "" && w.sms() {
		if err := w.phones(hits); err != nil {
			return hits, total, err
		}
	}
	return hits, total, nil
}

// phones names the recipient of the lines found in the result file of a
// campaign sent by SMS: the customer's column of numbers has any name, so
// the number is read from preuve.csv, as the emission leaf seals it.
func (w *Workspace) phones(hits []Hit) error {
	if len(hits) == 0 || w.Bundle == nil {
		return nil
	}
	at := make(map[string]int, len(hits))
	for i, h := range hits {
		at[h.MsID] = i
	}
	return w.Bundle.ForEachRow(func(r bundle.Row) error {
		if i, ok := at[r["ms_id"]]; ok {
			hits[i].Recipient = r["recipient_phone"]
		}
		return nil
	})
}

// linkStates says, for the lines found, whether their confidential link was
// read, from codes.csv when the deliverable has one.
func (w *Workspace) linkStates(hits []Hit) error {
	if len(hits) == 0 || !fsx.Exists(w.FS, bundle.CodesFile) {
		return nil
	}
	c, err := openCSV(w.FS, bundle.CodesFile)
	if err != nil {
		return err
	}
	defer c.close()
	col := map[string]int{}
	for i, h := range c.head {
		col[h] = i
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return rec[i]
		}
		return ""
	}
	// A renewed link belongs to a message of its own, which the order of
	// the renewal ties to the line.
	deposited, read, lineOf := map[string]bool{}, map[string]bool{}, map[string]string{}
	for {
		rec, err := c.r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		ms := get(rec, "ms_id")
		switch get(rec, "kind") {
		case "deposit":
			deposited[ms] = true
		case "renewal":
			lineOf[get(rec, "new_ms_id")] = ms
		case "reading":
			if get(rec, "event_kind") == "read" {
				read[ms] = true
			}
		}
	}
	for renewed, line := range lineOf {
		if read[renewed] {
			read[line] = true
		}
	}
	for i := range hits {
		switch id := hits[i].MsID; {
		case read[id]:
			hits[i].Link = "read"
		case deposited[id]:
			hits[i].Link = "unread"
		}
	}
	return nil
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
