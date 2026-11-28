package bundle

import (
	"strings"
	"testing"

	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
)

// Line 13 of campaign 4d3348b3 (12/11/2026): the relay replayed a refusal
// from its blocklist, so the correction's code (-1), response and time differ
// from the first delivery's (blocklisted, 0). Until 12/11/2026 the correction
// was recomputed with the first delivery's values and this row failed.
var realCorrectedRow = Row{
	"campaign_id":              "4d3348b3-4c2a-4016-905e-216127484010",
	"ms_id":                    "4d3348b3-0000013",
	"recipient_email":          "inconnu-01@recette.mailstone.in",
	"message_id":               "4d3348b3.4d3348b3-0000013.d8d634@notify.mailstone.fr",
	"emission_leaf":            "f8f9d83945446b5405e64f0e4051671852ae844402176d156cec11bab3de62bc",
	"delivery_status":          "blocklisted",
	"smtp_code":                "0",
	"smtp_response":            "mailbox_not_found 550 mailbox not found",
	"delivered_at":             "2026-11-12T16:01:10.352Z",
	"try_count":                "0",
	"provider_event_id":        "7400eb5c-6e79-4e2b-a0ad-5b8817168d2a",
	"delivery_leaf":            "37fae217e4414eaff3553b9f2e9d84af87d81e3c229e98edd938c4d3c24d159d",
	"correction_status":        "mailbox_not_found",
	"correction_smtp_code":     "-1",
	"correction_smtp_response": "550 mailbox not found",
	"correction_delivered_at":  "2026-11-12T16:01:10.312Z",
	"correction_try_count":     "0",
	"correction_event_id":      "5d50bdde-9154-46ed-9c25-89b5b5a967d1",
	"correction_leaf":          "91a9146551e2c5a217d9479fad057d91d76146caba07eed9eb1fea33d47d741e",
}

func TestCorrectionFactsRecomputeTheRealLeaf(t *testing.T) {
	row := realCorrectedRow
	if h := leafv.FromMap(leafv.Delivery, leafv.DeliveryFields, row); h != row["delivery_leaf"] {
		t.Fatalf("delivery leaf recomputed as %s", h)
	}
	if h := leafv.FromMap(leafv.Delivery, leafv.DeliveryFields, correctionFacts(row)); h != row["correction_leaf"] {
		t.Fatalf("correction leaf recomputed as %s", h)
	}
}

// A self-consistent row through CheckRow: no problem when the correction leaf
// is the one its own facts give, the problem when it is not.
func TestCheckRowWithACorrection(t *testing.T) {
	row := Row{
		"campaign_id": "58652701-6b16-4cce-b659-c9cd8f8fe39e", "ms_id": "58652701-0000001", "recipient_email": "a@example.org",
		"customer_ref": "R1", "message_id": "58652701.58652701-0000001.abc@notify.example.org", "content_hash": "c1",
		"attachments_hash": "a1", "message_hash": "m1", "submitted_at": "2026-11-12T16:01:00Z", "relay": "tem", "relay_ref": "r1", "relay_response": "250 ok",
		"emission_tree": "emission-1", "emission_index": "1",
		"delivery_status": "blocklisted", "smtp_code": "0", "smtp_response": "mailbox_not_found 550 mailbox not found",
		"delivered_at": "2026-11-12T16:01:10.352Z", "try_count": "0", "provider_event_id": "e1",
		"delivery_tree": "delivery-1", "delivery_index": "1",
		"correction_status": "mailbox_not_found", "correction_smtp_code": "-1", "correction_smtp_response": "550 mailbox not found",
		"correction_delivered_at": "2026-11-12T16:01:10.312Z", "correction_try_count": "0", "correction_event_id": "e2",
		"correction_tree": "delivery-1", "correction_index": "2",
	}
	row["emission_leaf"] = leafv.FromMap(leafv.Emission, leafv.EmissionFields, row)
	row["delivery_leaf"] = leafv.FromMap(leafv.Delivery, leafv.DeliveryFields, row)
	row["correction_leaf"] = leafv.FromMap(leafv.Delivery, leafv.DeliveryFields, correctionFacts(row))

	b := &Bundle{leaves: map[string]map[int]string{}}
	if probs := b.CheckRow(row); len(probs) != 0 {
		t.Fatalf("consistent row: %v", probs)
	}
	bad := Row{}
	for k, v := range row {
		bad[k] = v
	}
	bad["correction_smtp_code"] = "550" // not what was hashed
	b = &Bundle{leaves: map[string]map[int]string{}}
	probs := b.CheckRow(bad)
	if len(probs) != 1 || !strings.Contains(probs[0], "correction leaf differs") {
		t.Fatalf("altered correction: %v", probs)
	}
}
