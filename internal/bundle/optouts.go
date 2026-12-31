package bundle

import (
	"strconv"
	"strings"

	"github.com/mailstone/mailstone-notify-verify/internal/fsx"
)

// A carrier keeps the list of the numbers that asked to receive no more SMS.
// A line of a campaign whose number is on it is set aside before sending.
// Three things tell of it: an event of the journal of the campaign (which
// list was read, when, how many numbers, its fingerprint, how many lines it
// set aside), the two leaves of each line set aside, and oppositions.csv,
// which lists those lines. They are checked against one another.
const (
	// OptOutsFile lists the lines set aside for opposition.
	OptOutsFile = "oppositions.csv"
	// EventSMSOptOutList is the event of the journal that tells which
	// opposition list the lines were checked against.
	EventSMSOptOutList = "sms_optout_list"
	// OptOutReason is the reason such a line bears.
	OptOutReason = "numéro sur la liste d'opposition de l'opérateur"
	// rejectedBefore opens what the emission leaf of a line set aside before
	// sending bears in place of the answer of the carrier.
	rejectedBefore = "rejected before sending: "
)

// OptOutReport is what the verification of the opposition found.
type OptOutReport struct {
	// Event says the journal tells which list was read. Listed is false
	// when the carrier keeps no list; the fields below are then empty.
	Event, Listed                        bool
	Carrier, Adapter, ReadAt, ListSHA256 string
	Numbers                              int
	// Stated is the number of lines the journal says were set aside, Proven
	// the lines of preuve.csv whose leaves bear the reason, FileRows the
	// rows of oppositions.csv (File: the bundle has one).
	Stated, Proven int
	File           bool
	FileRows       int
	OK             bool
}

// checkOptOuts verifies the opposition of a campaign sent by SMS. A campaign
// prepared before the journal told of the list has neither the event nor
// the file: its lines set aside are only counted.
func (b *Bundle) checkOptOuts(rep *Report) {
	if !b.SMS() {
		return
	}
	or := &OptOutReport{}
	before := len(rep.Problems)
	proven := map[string]string{} // ms_id → number
	err := b.ForEachRow(func(row Row) error {
		if row["carrier_response"] != rejectedBefore+OptOutReason {
			return nil
		}
		proven[row["ms_id"]] = row["recipient_phone"]
		if row["delivery_status"] != "not_sent" || row["text"] != "" {
			rep.problem("preuve.csv: line %s is set aside for opposition and yet bears a text or an outcome", row["ms_id"])
		}
		return nil
	})
	if err != nil {
		rep.problem("preuve.csv: %v", err)
	}
	or.Proven = len(proven)

	if fsx.Exists(b.FS, CampaignJournalFile) {
		err := b.forEachRowOf(CampaignJournalFile, func(row Row) error {
			if row["event"] != EventSMSOptOutList || row["outcome"] != "done" {
				return nil
			}
			if or.Event {
				rep.problem("%s: the opposition list is told twice", CampaignJournalFile)
			}
			d := map[string]string{}
			for _, pair := range strings.Split(row["detail"], "; ") {
				if k, v, ok := strings.Cut(pair, "="); ok {
					d[k] = v
				}
			}
			or.Event, or.Listed = true, d["list"] == "read"
			or.Carrier, or.Adapter, or.ReadAt, or.ListSHA256 = d["carrier"], d["adapter"], d["read_at"], d["list_sha256"]
			or.Numbers, _ = strconv.Atoi(d["numbers"])
			stated, err := strconv.Atoi(d["lines_set_aside"])
			if err != nil {
				rep.problem("%s: event %s does not say how many lines were set aside", CampaignJournalFile, row["seq"])
			}
			or.Stated = stated
			if or.Listed && (len(or.ListSHA256) != 64 || or.ReadAt == "") {
				rep.problem("%s: event %s says a list was read without its date or its fingerprint", CampaignJournalFile, row["seq"])
			}
			return nil
		})
		if err != nil {
			rep.problem("%s: %v", CampaignJournalFile, err)
		}
	}

	if or.File = fsx.Exists(b.FS, OptOutsFile); or.File {
		seen := map[string]bool{}
		err := b.forEachRowOf(OptOutsFile, func(row Row) error {
			or.FileRows++
			id := row["ms_id"]
			number, ok := proven[id]
			switch {
			case seen[id]:
				rep.problem("%s: line %s is listed twice", OptOutsFile, id)
			case !ok:
				rep.problem("%s: line %s is not set aside for opposition in preuve.csv", OptOutsFile, id)
			case number != row["numero"] || row["motif"] != OptOutReason:
				rep.problem("%s: line %s does not bear the number and the reason its leaves seal", OptOutsFile, id)
			}
			seen[id] = true
			return nil
		})
		if err != nil {
			rep.problem("%s: %v", OptOutsFile, err)
		}
		if or.FileRows != or.Proven {
			rep.problem("%s lists %d lines, preuve.csv sets %d aside for opposition", OptOutsFile, or.FileRows, or.Proven)
		}
	}
	switch {
	case or.Event && !or.File:
		rep.problem("the journal tells which opposition list was read, and %s is missing", OptOutsFile)
	case !or.Event && or.File:
		rep.problem("%s is there, and the journal does not tell which opposition list was read", OptOutsFile)
	}
	if or.Event && or.Stated != or.Proven {
		rep.problem("the journal says %d lines were set aside for opposition, preuve.csv proves %d", or.Stated, or.Proven)
	}
	if or.Event && !or.Listed && or.Proven > 0 {
		rep.problem("the journal says the carrier keeps no opposition list, and %d lines are set aside for opposition", or.Proven)
	}
	or.OK = len(rep.Problems) == before
	if or.Event || or.File || or.Proven > 0 {
		rep.OptOuts = or
	}
}
