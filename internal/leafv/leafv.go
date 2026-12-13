// Package leafv recomputes MailStone Notify leaves from the published
// specification. It is written from the format description only, on
// purpose: it shares no code with msn, so a bug in msn cannot hide here.
package leafv

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Prefixes of the five leaf kinds, version 1.
const (
	Emission = "mailstone-notify/emission/v1"
	Delivery = "mailstone-notify/delivery/v1"
	Link     = "mailstone-notify/link/v1"
	Open     = "mailstone-notify/open/v1"
	Close    = "mailstone-notify/close/v1"
)

// OpenV2 is the opening leaf that also seals the fingerprint of the file the
// customer handed in before it was turned into the campaign's address file
// (a workbook, most often): the fields of version 1, then original_sha256.
// Several campaigns drawn from one file carry the same value.
const OpenV2 = "mailstone-notify/open/v2"

// Leaves of a campaign of confidential codes: the deposit of a sealed code
// at the reading service, and an event of that service's journal about a link.
const (
	SecretDeposit = "mailstone-notify/secret-deposit/v1"
	SecretReading = "mailstone-notify/secret-reading/v1"
	// SecretRenewal is the order of a renewal: a recipient gets a new secret
	// behind a new link, and the former link is revoked.
	SecretRenewal = "mailstone-notify/secret-renewal/v1"
	// CampaignEvent is one event of the journal of the campaign: something
	// asked of it, or a change of its state, chained to the event before.
	CampaignEvent = "mailstone-notify/campaign-event/v1"
)

// Leaves of a campaign sent by SMS. A campaign has one channel: the prefix of
// its opening leaf says which, and so which emission and delivery leaves its
// lines bear.
const (
	SMSOpen     = "mailstone-notify/sms-open/v1"
	SMSEmission = "mailstone-notify/sms-emission/v1"
	SMSDelivery = "mailstone-notify/sms-delivery/v1"
)

// Field order of the leaves of a campaign sent by SMS.
var (
	SMSOpenFields     = []string{"campaign_id", "input_sha256", "text_sha256", "sender", "max_segments", "line_count", "created_at", "original_sha256"}
	SMSEmissionFields = []string{"campaign_id", "ms_id", "recipient_phone", "customer_ref", "text_hash", "segments", "sender",
		"submitted_at", "carrier", "carrier_ref", "carrier_response"}
	SMSDeliveryFields = []string{"campaign_id", "ms_id", "recipient_phone", "emission_leaf", "delivery_status", "carrier_status",
		"status_at", "carrier", "carrier_ref"}
)

// Field order of the two leaves of the codes.
var (
	SecretDepositFields = []string{"campaign_id", "ms_id", "recipient_email", "link_id", "content", "document_sha256", "sealed_sha256", "sealed_size",
		"exact_message_hash", "message_hash", "max_reads", "expires_at", "deposited_at", "identity"}
	SecretReadingFields = []string{"campaign_id", "ms_id", "link_id", "deposit_leaf", "event_kind", "event_at", "journal_seq",
		"journal_event_hash", "journal_key"}
	SecretRenewalFields = []string{"campaign_id", "ms_id", "recipient_email", "renewal_no", "former_ms_id", "former_link_id", "new_ms_id", "new_link_id",
		"new_deposit_leaf", "requested_by", "requested_at", "send_after", "notice"}
	CampaignEventFields = []string{"campaign_id", "seq", "prev_leaf", "event", "actor", "at", "outcome", "reason", "detail"}
)

// Field order of each kind.
var (
	EmissionFields = []string{"campaign_id", "ms_id", "recipient_email", "customer_ref", "message_id", "content_hash",
		"attachments_hash", "message_hash", "submitted_at", "relay", "relay_ref", "relay_response"}
	DeliveryFields = []string{"campaign_id", "ms_id", "recipient_email", "message_id", "emission_leaf", "delivery_status",
		"smtp_code", "smtp_response", "delivered_at", "try_count", "provider_event_id"}
	LinkFields  = []string{"prev_tree_seq", "prev_root", "prev_tsa_sha256"}
	OpenFields  = []string{"campaign_id", "input_sha256", "html_sha256", "text_sha256", "subject", "attachments_manifest_sha256", "line_count", "created_at"}
	CloseFields = []string{"campaign_id", "result_sha256", "proof_sha256", "trees_sha256", "report_sha256", "closed_at"}
)

// OpenV2Fields is the field order of an opening leaf of version 2.
var OpenV2Fields = append(append([]string(nil), OpenFields...), "original_sha256")

// KnownFormat returns the published field order of a leaf prefix, and
// whether the prefix is one this verifier knows. A record is recomputed
// with the fields it states; they must be the published ones, in their
// order, or a fact could be read under another name.
func KnownFormat(prefix string) ([]string, bool) {
	switch prefix {
	case Emission:
		return EmissionFields, true
	case Delivery:
		return DeliveryFields, true
	case Link:
		return LinkFields, true
	case Open:
		return OpenFields, true
	case OpenV2:
		return OpenV2Fields, true
	case Close:
		return CloseFields, true
	case SecretDeposit:
		return SecretDepositFields, true
	case SecretReading:
		return SecretReadingFields, true
	case SecretRenewal:
		return SecretRenewalFields, true
	case CampaignEvent:
		return CampaignEventFields, true
	case SMSOpen:
		return SMSOpenFields, true
	case SMSEmission:
		return SMSEmissionFields, true
	case SMSDelivery:
		return SMSDeliveryFields, true
	}
	return nil, false
}

// SameFields says whether two field lists are equal, order included.
func SameFields(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Hash computes a leaf: SHA-256 of prefix "\n" fields joined by "\n".
func Hash(prefix string, values []string) string {
	sum := sha256.Sum256([]byte(prefix + "\n" + strings.Join(values, "\n")))
	return hex.EncodeToString(sum[:])
}

// Preimage is the exact text a leaf hashes: the prefix, then the values,
// separated by "\n", without a trailing newline. It is what a reader feeds
// to sha256sum to redo a leaf by hand.
func Preimage(prefix string, values []string) string {
	return prefix + "\n" + strings.Join(values, "\n")
}

// Values orders the values of a map by the given field names.
func Values(fields []string, m map[string]string) []string {
	vals := make([]string, len(fields))
	for i, f := range fields {
		vals[i] = m[f]
	}
	return vals
}

// FromMap orders the values of a map by the given field names and hashes.
func FromMap(prefix string, fields []string, m map[string]string) string {
	return Hash(prefix, Values(fields, m))
}

// SHA256Hex hashes bytes.
func SHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
