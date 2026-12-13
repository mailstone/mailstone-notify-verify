package bundle

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// What the customer reads is resultat.csv; what is proven is preuve.csv.
// The closing leaf binds the bytes of both, but not their agreement: this
// file checks that every line of the result file states the status and the
// date that the proven facts establish, that no line is missing on either
// side, and that the opening leaf announced as many lines.

// StatusLabels are the statuses of resultat.csv, by the code of preuve.csv
// (the published table of the technical guide).
var StatusLabels = map[string]string{
	"delivered":         "Acheminé",
	"mailbox_not_found": "Adresse inconnue",
	"mailbox_full":      "Boîte pleine",
	"dropped":           "Refusé par le serveur du destinataire",
	"spam":              "Classé indésirable",
	"blocklisted":       "Bloqué : adresse déjà en échec",
	"relay_refused":     "Refusé par le relais",
	"expired":           "Non remis dans le délai",
	"no_answer":         "Sans réponse du serveur",
}

// NotSentLabel is the status of a line set aside before sending.
const NotSentLabel = "Non envoyé"

// provenFact is what preuve.csv establishes for one line: its final status
// code and the time of the fact that set it.
type provenFact struct {
	code string // "" when the line was never emitted
	at   string // RFC 3339, the final fact's time
	// segments is what the emission leaf of an SMS states ("" for an email).
	segments string
}

func (f Format) factOf(row Row) provenFact {
	p := provenFact{}
	switch {
	case row["correction_leaf"] != "":
		p = provenFact{code: row["correction_status"], at: f.CorrectionAt(row)}
	case row["delivery_leaf"] != "":
		p = provenFact{code: row["delivery_status"], at: row[f.StatusAt]}
	case row["emission_leaf"] != "":
		p = provenFact{code: "submitted", at: row["submitted_at"]}
	}
	if f.SMS {
		p.segments = row["segments"]
	}
	return p
}

// labels are the statuses of resultat.csv for the channel of the campaign.
func (f Format) labels() map[string]string {
	if f.SMS {
		return SMSStatusLabels
	}
	return StatusLabels
}

// sniffDelimiter guesses the separator of the result file, which keeps the
// customer's format.
func sniffDelimiter(br *bufio.Reader) rune {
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

// sameInstant says whether a date written without time zone ("02/01/2006
// 15:04:05", the format of resultat.csv) names the same instant as an RFC
// 3339 time, for some whole quarter-hour offset: the result file is written
// in the service's local time, which the bundle does not state.
func sameInstant(local, rfc string) bool {
	t, err := time.Parse(time.RFC3339Nano, rfc)
	if err != nil {
		return false
	}
	l, err := time.ParseInLocation("02/01/2006 15:04:05", strings.TrimSpace(local), time.UTC)
	if err != nil {
		// An RFC 3339 date carries its own zone: same second, nothing else.
		if l, err = time.Parse(time.RFC3339Nano, strings.TrimSpace(local)); err != nil {
			return false
		}
		return l.Truncate(time.Second).Equal(t.Truncate(time.Second))
	}
	d := l.Sub(t.Truncate(time.Second))
	if d < -12*time.Hour || d > 14*time.Hour {
		return false
	}
	return d%(15*time.Minute) == 0
}

// checkResult compares resultat.csv with the facts collected from
// preuve.csv, and the opening line count with the result file.
func (b *Bundle) checkResult(rep *Report, facts map[string]provenFact) {
	f, err := b.FS.Open("resultat.csv")
	if err != nil {
		return // no result file in this bundle: nothing to compare
	}
	defer f.Close()
	rep.ResultChecked = true
	before := len(rep.Problems)
	br := bufio.NewReader(f)
	r := csv.NewReader(br)
	r.Comma = sniffDelimiter(br)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil {
		rep.problem("resultat.csv: %v", err)
		return
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.TrimSpace(h)] = i
	}
	for _, k := range []string{"ms_id", "ms_statut", "ms_date"} {
		if _, ok := col[k]; !ok {
			rep.problem("resultat.csv: colonne %s absente", k)
			return
		}
	}
	get := func(rec []string, k string) string {
		if i := col[k]; i < len(rec) {
			return rec[i]
		}
		return ""
	}
	labels := b.Format().labels()
	_, withSegments := col["ms_segments"]
	seen := map[string]bool{}
	mismatches := 0
	report := func(format string, a ...any) {
		mismatches++
		if mismatches <= 20 {
			rep.problem(format, a...)
		}
	}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			rep.problem("resultat.csv: %v", err)
			return
		}
		rep.ResultRows++
		id, status, date := get(rec, "ms_id"), get(rec, "ms_statut"), get(rec, "ms_date")
		p, ok := facts[id]
		if !ok {
			if status != NotSentLabel {
				report("resultat.csv: ligne %s au statut %q sans fait prouvé dans preuve.csv", id, status)
			}
			continue
		}
		if seen[id] {
			report("resultat.csv: ligne %s en double", id)
		}
		seen[id] = true
		switch {
		case p.code == "":
			if status != NotSentLabel {
				report("resultat.csv: ligne %s au statut %q alors que preuve.csv ne prouve aucune émission", id, status)
			}
		case p.code == "submitted":
			// Emitted, no answer recorded: the result file states a waiting
			// or timed-out status; no label to enforce.
		default:
			if want, known := labels[p.code]; known && status != want {
				report("resultat.csv: ligne %s au statut %q, les faits prouvés établissent %q (%s)", id, status, want, p.code)
			}
			if date != "" && p.at != "" && !sameInstant(date, p.at) {
				report("resultat.csv: ligne %s datée %q, le fait prouvé est du %s", id, date, p.at)
			}
		}
		// The segments the customer is billed are the ones the emission leaf
		// seals; a line set aside before sending states none.
		if withSegments && p.segments != "" {
			if got := strings.TrimSpace(get(rec, "ms_segments")); got != p.segments && !(got == "" && p.segments == "0") {
				report("resultat.csv: ligne %s à %q segment(s), la feuille d'émission en scelle %s", id, got, p.segments)
			}
		}
	}
	var missing []string
	for id, p := range facts {
		if !seen[id] && p.code != "" {
			missing = append(missing, id)
		}
	}
	sort.Strings(missing)
	for i, id := range missing {
		if i >= 20 {
			break
		}
		report("resultat.csv: la ligne %s de preuve.csv n'y figure pas", id)
	}
	if mismatches > 20 {
		rep.problem("resultat.csv: %d écarts au total, 20 listés", mismatches)
	}
	if b.Opening != nil {
		if n, err := strconv.Atoi(b.Opening.Facts["line_count"]); err == nil && n != rep.ResultRows {
			rep.problem("la feuille d'ouverture annonce %d lignes, resultat.csv en compte %d", n, rep.ResultRows)
		}
	}
	rep.ResultOK = len(rep.Problems) == before
}

// checkTokenOrder verifies that the tokens follow the order of the trees:
// within a stage the sequence numbers increase with time, the opening token
// precedes every other, the closing token follows every other.
func (b *Bundle) checkTokenOrder(rep *Report) {
	parse := func(s string) (time.Time, bool) {
		t, err := time.Parse("2006-01-02T15:04:05Z", s)
		return t, err == nil
	}
	rep.TokenOrderOK = true
	var open, closing *TreeResult
	byStage := map[string][]*TreeResult{}
	for _, tr := range rep.TreeResults {
		if !tr.TokenOK {
			continue
		}
		switch tr.Stage {
		case "open":
			open = tr
		case "close":
			closing = tr
		default:
			byStage[tr.Stage] = append(byStage[tr.Stage], tr)
		}
	}
	fail := func(format string, a ...any) {
		rep.TokenOrderOK = false
		rep.problem(format, a...)
	}
	for stage, trs := range byStage {
		sort.Slice(trs, func(i, j int) bool { return trs[i].Seq < trs[j].Seq })
		for i := 1; i < len(trs); i++ {
			a, okA := parse(trs[i-1].TSATime)
			c, okC := parse(trs[i].TSATime)
			if okA && okC && c.Before(a) {
				fail("ordre des horodatages (%s) : le jeton de %s (%s) est antérieur à celui de %s (%s)", stage, trs[i].Name, trs[i].TSATime, trs[i-1].Name, trs[i-1].TSATime)
			}
		}
	}
	for _, trs := range byStage {
		for _, tr := range trs {
			t, ok := parse(tr.TSATime)
			if !ok {
				continue
			}
			if open != nil {
				if o, okO := parse(open.TSATime); okO && t.Before(o) {
					fail("ordre des horodatages : le jeton de %s (%s) est antérieur à celui de l'ouverture (%s)", tr.Name, tr.TSATime, open.TSATime)
				}
			}
			if closing != nil {
				if c, okC := parse(closing.TSATime); okC && t.After(c) {
					fail("ordre des horodatages : le jeton de %s (%s) est postérieur à celui de la clôture (%s)", tr.Name, tr.TSATime, closing.TSATime)
				}
			}
		}
	}
	_ = fmt.Sprintf
}
