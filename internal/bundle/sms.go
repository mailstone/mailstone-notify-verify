package bundle

import (
	"strconv"

	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
)

// A campaign is sent by email or by SMS, never both: the prefix of its
// opening leaf says which. The proof of an SMS has no message file: the text
// handed to the carrier is in preuve.csv itself (column text), bound to the
// emission leaf by text_hash.

// Format is what the lines of a campaign bear, by its channel: the leaves,
// and the columns of preuve.csv that name the recipient and date the outcome.
type Format struct {
	SMS            bool
	EmissionPrefix string
	EmissionFields []string
	DeliveryPrefix string
	DeliveryFields []string
	// Recipient is the column of the recipient, StatusAt the one of the time
	// of the delivery fact, Detail the one of what the other side answered.
	Recipient, StatusAt, Detail string
	// correction maps a field of the delivery leaf to the column that holds
	// its value for the corrective leaf.
	correction map[string]string
}

var (
	emailFormat = Format{EmissionPrefix: leafv.Emission, EmissionFields: leafv.EmissionFields,
		DeliveryPrefix: leafv.Delivery, DeliveryFields: leafv.DeliveryFields,
		Recipient: "recipient_email", StatusAt: "delivered_at", Detail: "smtp_response",
		// Only delivery_status carries the "delivery_" prefix in preuve.csv;
		// the correction columns are named after the bare field.
		correction: map[string]string{"delivery_status": "correction_status", "smtp_code": "correction_smtp_code",
			"smtp_response": "correction_smtp_response", "delivered_at": "correction_delivered_at",
			"try_count": "correction_try_count", "provider_event_id": "correction_event_id"}}
	smsFormat = Format{SMS: true, EmissionPrefix: leafv.SMSEmission, EmissionFields: leafv.SMSEmissionFields,
		DeliveryPrefix: leafv.SMSDelivery, DeliveryFields: leafv.SMSDeliveryFields,
		Recipient: "recipient_phone", StatusAt: "status_at", Detail: "carrier_status",
		correction: map[string]string{"delivery_status": "correction_status", "carrier_status": "correction_carrier_status",
			"status_at": "correction_status_at"}}
)

// SMS says whether the campaign was sent by SMS.
func (b *Bundle) SMS() bool { return b.Opening != nil && b.Opening.Prefix == leafv.SMSOpen }

// Format returns the format of the lines of the campaign.
func (b *Bundle) Format() Format {
	if b.SMS() {
		return smsFormat
	}
	return emailFormat
}

// CorrectionFacts returns the row with the correction's outcome in place of
// the first delivery's, under the names the delivery leaf hashes.
func (f Format) CorrectionFacts(row Row) Row {
	m := make(Row, len(row))
	for k, v := range row {
		m[k] = v
	}
	for field, column := range f.correction {
		m[field] = row[column]
	}
	return m
}

// CorrectionAt is the time of the corrective fact of a row.
func (f Format) CorrectionAt(row Row) string { return row[f.correction[f.StatusAt]] }

// CorrectionDetail is what the other side answered for the corrective fact.
func (f Format) CorrectionDetail(row Row) string { return row[f.correction[f.Detail]] }

// The GSM 03.38 default alphabet (one unit a character) and its extension
// table (two units: an escape, then a code). Written from the standard: a
// text of at most 160 units takes one segment, a longer one a segment per
// 153 units.
const (
	gsmBasic = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?" +
		"¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	gsmExtension = "^{}\\[~]|€"
)

var gsmUnits = func() map[rune]int {
	m := map[rune]int{}
	for _, r := range gsmBasic {
		m[r] = 1
	}
	for _, r := range gsmExtension {
		m[r] = 2
	}
	return m
}()

// SMSSegments counts the segments a text takes in the GSM 03.38 alphabet.
// ok is false when the text holds a character that alphabet does not.
func SMSSegments(text string) (segments int, ok bool) {
	units := 0
	for _, r := range text {
		u := gsmUnits[r]
		if u == 0 {
			return 0, false
		}
		units += u
	}
	switch {
	case units == 0:
		return 0, true
	case units <= 160:
		return 1, true
	}
	return (units + 152) / 153, true
}

// SMSText is what the verification of the text of an SMS found.
type SMSText struct {
	// Composed is false for a line set aside before sending: no text.
	Composed bool
	Text     string
	SHA256   string // of the text of preuve.csv
	Expected string // text_hash of the emission leaf
	Segments int    // recounted from the text
	Stated   string // segments of the emission leaf
	Problems []string
}

// OK reports whether the text is the one the emission leaf seals.
func (t *SMSText) OK() bool { return len(t.Problems) == 0 }

// SMSTextOf checks the text of a row against its emission leaf: its SHA-256
// is text_hash, and it takes the segments the leaf states, at most those the
// opening leaf allows.
func (b *Bundle) SMSTextOf(row Row) *SMSText {
	t := &SMSText{Text: row["text"], Expected: row["text_hash"], Stated: row["segments"]}
	t.Composed = t.Text != "" || t.Expected != ""
	if !t.Composed {
		if t.Stated != "" && t.Stated != "0" {
			t.Problems = append(t.Problems, "segments are stated for a line without text")
		}
		return t
	}
	t.SHA256 = leafv.SHA256Hex([]byte(t.Text))
	if t.SHA256 != t.Expected {
		t.Problems = append(t.Problems, "the SHA-256 of the text differs from text_hash")
	}
	n, ok := SMSSegments(t.Text)
	t.Segments = n
	switch {
	case !ok:
		t.Problems = append(t.Problems, "the text holds a character outside the GSM 03.38 alphabet")
	case strconv.Itoa(n) != t.Stated:
		t.Problems = append(t.Problems, "the text takes "+strconv.Itoa(n)+" segment(s), the emission leaf states "+t.Stated)
	}
	if b.Opening != nil {
		if most, err := strconv.Atoi(b.Opening.Facts["max_segments"]); err == nil && ok && n > most {
			t.Problems = append(t.Problems, "the text takes more segments than the opening leaf allows")
		}
		if s := b.Opening.Facts["sender"]; s != row["sender"] {
			t.Problems = append(t.Problems, "the sender is not the one of the opening leaf")
		}
	}
	return t
}

// SMSStatusLabels are the statuses of resultat.csv of a campaign sent by
// SMS, by the code of preuve.csv.
var SMSStatusLabels = map[string]string{
	"delivered":   "Remis",
	"undelivered": "Non remis",
	"expired":     "Non remis dans le délai",
	"unknown":     "Sans statut de l'opérateur",
	"rejected":    "Refusé par le prestataire SMS",
	"not_sent":    NotSentLabel,
}
