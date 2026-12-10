package bundle

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/fsx"
	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/moav"
)

// A campaign of confidential codes sends a link, never the code: the code is
// handed sealed to a reading service, which signs a journal of what happens
// to each link. Its proof archive carries two more files, written from the
// published format only:
//
//	codes.csv   one row per leaf of the codes: the deposit of each sealed
//	            code, then each event of the journal about a link;
//	codes.json  the format of those rows and the key that signs the journal.
//
// When links were renewed, codes.csv also has a row per order of renewal, and
// the messages that carry the new links are proven in a file of their own.
// The journal of the campaign (what was asked of it, each change of its
// state) is a third file, whose rows are leaves chained to one another.
const (
	CodesFile     = "codes.csv"
	CodesKeysFile = "codes.json"
	// RenewalsProofFile proves the messages of the renewed links, in the format of preuve.csv.
	RenewalsProofFile = "preuve-renouvellements.csv"
	// CampaignJournalFile is the journal of the campaign.
	CampaignJournalFile = "journal-campagne.csv"
	// JournalPrefix starts the bytes an event of the reading journal is hashed from.
	JournalPrefix = "msn-secret/journal:v1"
)

// codesMeta is codes.json.
type codesMeta struct {
	DepositPrefix string   `json:"deposit_prefix"`
	DepositFields []string `json:"deposit_fields"`
	ReadingPrefix string   `json:"reading_prefix"`
	ReadingFields []string `json:"reading_fields"`
	JournalPrefix string   `json:"journal_prefix"`
	JournalKey    string   `json:"journal_public_key"`
	JournalKeySHA string   `json:"journal_key"`
	// Absent from the archives written before links could be renewed.
	RenewalPrefix         string   `json:"renewal_prefix"`
	RenewalFields         []string `json:"renewal_fields"`
	CampaignJournalPrefix string   `json:"campaign_journal_prefix"`
	CampaignJournalFields []string `json:"campaign_journal_fields"`
	// MOAGroupKey is the public key of the group of MOA Network, when it
	// produced codes of the campaign.
	MOAGroupKey string `json:"moa_group_key"`
}

// CodesReport is what the verification of the codes found.
type CodesReport struct {
	Deposits, DepositsOK int
	Readings, ReadingsOK int
	// Renewals counts the orders of renewal of a link; Events the events of
	// the journal of the campaign.
	Renewals, RenewalsOK int
	Events, EventsOK     int
	// ByEvent counts the reading events by nature (read, refused_consumed,
	// revoked, dropped…).
	ByEvent map[string]int
	// ByContent counts the deposits by what their link carries: code,
	// document, both, or generated (a code produced at the reading, which
	// the deposit does not hold).
	ByContent map[string]int
	// LinksRead is the number of links whose code was handed over at least once.
	LinksRead int
	// By recipient, a renewed link counted with the line it renews:
	// Recipients have a link, RecipientsRead had the content of one of
	// their links handed over, RecipientsRenewed had their link renewed.
	// Refused counts the attempts the reading service turned down, Revoked
	// the links the issuer revoked without renewing them.
	Recipients, RecipientsRead, RecipientsRenewed int
	Refused, Revoked                              int
	// JournalKey is the SHA-256 of the key that signs the journal, as read.
	JournalKey string
	// Codes produced by the network: Generated counts their links,
	// Fingerprints those whose verification fingerprint was deposited (the
	// code was produced), GroupKey is the SHA-256 of the public key of the
	// group, to compare with the one the network publishes.
	Generated, Fingerprints int
	GroupKey                string
	// GroupKnown: the key is one the verifier trusts; GroupAdded: it was given
	// by the operator, not built in; GroupName names the group.
	GroupKnown, GroupAdded bool
	// GroupProblems counts the anomalies on the key of the group: they are
	// shown on the line of the group, and leave OK to the deposits, the
	// readings and the journal.
	GroupProblems int
	GroupName     string
	// AttestationsChecked: files of attestations were given (AttestationFiles
	// of them). Attestations counts their lines, AttestationsOK those whose
	// signature of the group holds for the identity of the deposit, and
	// AttestationsMissing the fingerprints deposited that no file names.
	AttestationsChecked                                                 bool
	AttestationFiles, Attestations, AttestationsOK, AttestationsMissing int
	// AttestationNames are the names of the files checked.
	AttestationNames []string
	// AttestationHashes are their SHA-256, in the same order ("" for a file that could not be opened).
	AttestationHashes []string
	OK                bool
}

// JournalEventHash recomputes the fingerprint of an event of the reading
// journal: the prefix, the number and the instant (nanoseconds since 1970,
// UTC) on 8 bytes each, big-endian, then each of kind, link, campaign and
// previous fingerprint as its length on 4 bytes followed by its bytes.
func JournalEventHash(seq uint64, at time.Time, kind, link, campaign, prev string) [32]byte {
	buf := []byte(JournalPrefix)
	buf = binary.BigEndian.AppendUint64(buf, seq)
	buf = binary.BigEndian.AppendUint64(buf, uint64(at.UnixNano()))
	for _, s := range []string{kind, link, campaign, prev} {
		buf = binary.BigEndian.AppendUint32(buf, uint32(len(s)))
		buf = append(buf, s...)
	}
	return sha256.Sum256(buf)
}

// checkCodes verifies codes.csv when the deliverable has one: every leaf is
// recomputed and placed in its tree, every deposit is bound to the message of
// its line, every reading to its deposit and to an event of the journal whose
// signature is verified with the key of codes.json. messageHash gives the
// message_hash of the lines of preuve.csv.
func (b *Bundle) checkCodes(rep *Report, messageHash, renewalHash map[string]string) {
	if !fsx.Exists(b.FS, CodesFile) {
		return
	}
	cr := &CodesReport{ByEvent: map[string]int{}, ByContent: map[string]int{}}
	rep.Codes = cr
	before := len(rep.Problems)
	defer func() { cr.OK = len(rep.Problems)-cr.GroupProblems == before }()
	shown := 0
	problem := func(format string, a ...any) {
		// Every anomaly fails the verification; the first ones are listed.
		if shown++; shown <= 30 {
			rep.problem(format, a...)
		} else if shown == 31 {
			rep.problem("%s: more anomalies, not listed", CodesFile)
		}
	}

	var meta codesMeta
	raw, err := b.ReadFile(CodesKeysFile)
	if err != nil {
		rep.problem("%s: %v (it gives the leaf formats and the key of the reading journal)", CodesKeysFile, err)
		return
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		rep.problem("%s: %v", CodesKeysFile, err)
		return
	}
	for _, f := range []struct {
		what, prefix, known string
		fields, want        []string
	}{{"deposit", meta.DepositPrefix, leafv.SecretDeposit, meta.DepositFields, leafv.SecretDepositFields},
		{"reading", meta.ReadingPrefix, leafv.SecretReading, meta.ReadingFields, leafv.SecretReadingFields}} {
		if f.prefix != f.known {
			rep.problem("%s: leaf format %q is not one this verifier knows (a more recent version of the verifier may read it)", CodesKeysFile, f.prefix)
			return
		}
		if !leafv.SameFields(f.fields, f.want) {
			rep.problem("%s: the fields listed for the %s leaf are not those of %s, in their order", CodesKeysFile, f.what, f.prefix)
			return
		}
	}
	if meta.RenewalPrefix != "" && (meta.RenewalPrefix != leafv.SecretRenewal || !leafv.SameFields(meta.RenewalFields, leafv.SecretRenewalFields)) {
		rep.problem("%s: the renewal leaf format %q is not one this verifier knows (a more recent version of the verifier may read it)", CodesKeysFile, meta.RenewalPrefix)
		return
	}
	if meta.JournalPrefix != JournalPrefix {
		rep.problem("%s: journal format %q is not one this verifier knows", CodesKeysFile, meta.JournalPrefix)
		return
	}
	var pub ed25519.PublicKey
	if meta.JournalKey != "" {
		k, err := hex.DecodeString(meta.JournalKey)
		if err != nil || len(k) != ed25519.PublicKeySize {
			rep.problem("%s: journal_public_key is not an Ed25519 public key in hexadecimal", CodesKeysFile)
			return
		}
		pub = k
		cr.JournalKey = leafv.SHA256Hex(k)
		if meta.JournalKeySHA != "" && meta.JournalKeySHA != cr.JournalKey {
			rep.problem("%s: journal_key is not the SHA-256 of journal_public_key", CodesKeysFile)
		}
	}

	f, err := b.FS.Open(CodesFile)
	if err != nil {
		rep.problem("%s: %v", CodesFile, err)
		return
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = ';'
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		rep.problem("%s: %v", CodesFile, err)
		return
	}
	campaign := b.CampaignID()
	type link struct {
		deposit  string // its deposit leaf
		ms       string
		maxReads int
		expires  time.Time
		reads    int
	}
	links := map[string]*link{}
	generated := map[string]*generatedLink{}
	depositOfLine := map[string]bool{}
	type event struct{ hash, prev string }
	events := map[uint64]event{}
	type pending struct{ link, deposit, ms string }
	var readings []pending
	var fingerprints []string // the links whose verification fingerprint was deposited
	type renewal struct {
		ms, formerMs, formerLink, newMs, newLink, newDeposit string
		no                                                   int
	}
	var renewals []renewal
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			rep.problem("%s: %v", CodesFile, err)
			return
		}
		row := Row{}
		for i, h := range head {
			if i < len(rec) {
				row[h] = rec[i]
			}
		}
		var probs []string
		if row["campaign_id"] != campaign && campaign != "" {
			probs = append(probs, "belongs to another campaign")
		}
		switch row["kind"] {
		case "deposit":
			cr.Deposits++
			if leafv.FromMap(leafv.SecretDeposit, leafv.SecretDepositFields, row) != row["leaf"] {
				probs = append(probs, "deposit leaf differs from the recomputation")
			}
			if depositOfLine[row["ms_id"]] || links[row["link_id"]] != nil {
				probs = append(probs, "a second deposit for the same line or the same link")
			}
			depositOfLine[row["ms_id"]] = true
			l := &link{deposit: row["leaf"], ms: row["ms_id"]}
			l.maxReads, _ = strconv.Atoi(row["max_reads"])
			l.expires, _ = time.Parse(time.RFC3339Nano, row["expires_at"])
			if l.maxReads < 1 || l.expires.IsZero() {
				probs = append(probs, "max_reads or expires_at unreadable")
			}
			// What the link carries, and the size of what was deposited for it.
			switch row["content"] {
			case "code", "document", "both", "generated":
				cr.ByContent[row["content"]]++
			default:
				probs = append(probs, fmt.Sprintf("unknown content %q", row["content"]))
			}
			// A document has its fingerprint in the leaf; a code never has one,
			// whether it was deposited or is produced at the reading.
			noDoc := row["content"] == "code" || row["content"] == "generated"
			if raw, err := hex.DecodeString(row["document_sha256"]); noDoc && row["document_sha256"] != "" ||
				!noDoc && (err != nil || len(raw) != 32) {
				probs = append(probs, "document_sha256 does not go with the content of the link")
			}
			// The identity the network signs: for a code it produces, and no other.
			if id, err := hex.DecodeString(row["identity"]); row["content"] == "generated" {
				if err != nil || len(id) != moav.IdentityLen {
					probs = append(probs, "identity is not the 32 bytes the network signs")
				} else {
					generated[row["link_id"]] = &generatedLink{identity: row["identity"]}
				}
			} else if row["identity"] != "" {
				probs = append(probs, "identity does not go with the content of the link")
			}
			if size, err := strconv.Atoi(row["sealed_size"]); err != nil || size < 1 {
				probs = append(probs, "sealed_size unreadable")
			}
			links[row["link_id"]] = l
			// The message kept for the line is the one the deposit names.
			if mh, emitted := messageHash[row["ms_id"]]; emitted && mh != row["message_hash"] {
				probs = append(probs, "message_hash is not the one of the line in preuve.csv")
			}
			if mh, emitted := renewalHash[row["ms_id"]]; emitted && mh != row["message_hash"] {
				probs = append(probs, "message_hash is not the one of the line in "+RenewalsProofFile)
			}
		case "renewal":
			cr.Renewals++
			if meta.RenewalPrefix == "" {
				probs = append(probs, CodesKeysFile+" does not give the format of the renewal leaf")
			}
			if leafv.FromMap(leafv.SecretRenewal, leafv.SecretRenewalFields, row) != row["leaf"] {
				probs = append(probs, "renewal leaf differs from the recomputation")
			}
			no, err := strconv.Atoi(row["renewal_no"])
			if err != nil || no < 1 {
				probs = append(probs, "renewal_no unreadable")
			}
			switch row["notice"] {
			case "none", "sms", "sms_failed":
			default:
				probs = append(probs, fmt.Sprintf("unknown notice %q", row["notice"]))
			}
			if _, isLine := messageHash[row["ms_id"]]; !isLine {
				probs = append(probs, "renews a line that is not in preuve.csv")
			}
			renewals = append(renewals, renewal{row["ms_id"], row["former_ms_id"], row["former_link_id"], row["new_ms_id"], row["new_link_id"], row["new_deposit_leaf"], no})
		case "reading":
			cr.Readings++
			cr.ByEvent[row["event_kind"]]++
			if leafv.FromMap(leafv.SecretReading, leafv.SecretReadingFields, row) != row["leaf"] {
				probs = append(probs, "reading leaf differs from the recomputation")
			}
			readings = append(readings, pending{row["link_id"], row["deposit_leaf"], row["ms_id"]})
			if row["event_kind"] == "fingerprint" {
				fingerprints = append(fingerprints, row["link_id"])
			}
			seq, errSeq := strconv.ParseUint(row["journal_seq"], 10, 64)
			at, errAt := time.Parse(time.RFC3339Nano, row["event_at"])
			switch {
			case errSeq != nil || errAt != nil:
				probs = append(probs, "journal_seq or event_at unreadable")
			case pub == nil:
				probs = append(probs, "no journal key in "+CodesKeysFile+" to verify the event with")
			default:
				sum := JournalEventHash(seq, at, row["event_kind"], row["link_id"], row["campaign_id"], row["journal_prev"])
				sig, errSig := hex.DecodeString(row["journal_sig"])
				switch {
				case hex.EncodeToString(sum[:]) != row["journal_event_hash"]:
					probs = append(probs, "journal event fingerprint differs from the recomputation")
				case errSig != nil || !ed25519.Verify(pub, sum[:], sig):
					probs = append(probs, "journal event signature is not valid for the key of "+CodesKeysFile)
				case row["journal_key"] != cr.JournalKey:
					probs = append(probs, "journal_key is not the key of "+CodesKeysFile)
				}
				if _, twice := events[seq]; twice {
					probs = append(probs, "the same journal event backs two leaves")
				}
				events[seq] = event{row["journal_event_hash"], row["journal_prev"]}
			}
			if l := links[row["link_id"]]; l != nil && row["event_kind"] == "read" && errAt == nil {
				l.reads++
				if l.reads > l.maxReads {
					probs = append(probs, fmt.Sprintf("read %d times, %d allowed", l.reads, l.maxReads))
				}
				if !l.expires.IsZero() && at.After(l.expires) {
					probs = append(probs, "read after the end of validity of the link")
				}
			}
		default:
			probs = append(probs, fmt.Sprintf("unknown kind %q", row["kind"]))
		}
		b.place(row["tree"], row["index"], row["leaf"], &probs)
		if len(probs) == 0 {
			switch row["kind"] {
			case "deposit":
				cr.DepositsOK++
			case "renewal":
				cr.RenewalsOK++
			default:
				cr.ReadingsOK++
			}
			continue
		}
		for _, p := range probs {
			problem("%s: %s %s (%s): %s", CodesFile, row["kind"], row["ms_id"], row["link_id"], p)
		}
	}
	// A reading names the deposit of its link, wherever the two rows stand.
	for _, p := range readings {
		l := links[p.link]
		switch {
		case l == nil:
			problem("%s: reading of link %s without a deposit", CodesFile, p.link)
		case l.deposit != p.deposit || l.ms != p.ms:
			problem("%s: reading of link %s does not name the deposit leaf of its line", CodesFile, p.link)
		}
	}
	// A renewal names the link it revokes and the deposit of the new one; the
	// renewals of a line are numbered from 1 and each revokes the link of the
	// one before (the link of the line itself for the first).
	last := map[string]renewal{}
	for _, r := range renewals {
		bad := func(why string) {
			cr.RenewalsOK--
			problem("%s: renewal %d of line %s: %s", CodesFile, r.no, r.ms, why)
		}
		former, fresh := links[r.formerLink], links[r.newLink]
		prev, renewed := last[r.ms]
		switch {
		case former == nil || former.ms != r.formerMs:
			bad("the link it revokes has no deposit for the message it names")
		case fresh == nil || fresh.deposit != r.newDeposit || fresh.ms != r.newMs:
			bad("it does not name the deposit leaf of the new link")
		case !renewed && (r.no != 1 || r.formerMs != r.ms):
			bad("the first renewal of a line revokes the link of that line")
		case renewed && (r.no != prev.no+1 || r.formerLink != prev.newLink || r.formerMs != prev.newMs):
			bad("it does not follow the renewal before it")
		default:
			if _, proven := renewalHash[r.newMs]; !proven && len(renewalHash) > 0 {
				bad("the message of the new link is not in " + RenewalsProofFile)
			}
		}
		last[r.ms] = r
	}
	// Two events that follow each other in the journal are chained.
	for seq, e := range events {
		if prev, ok := events[seq-1]; ok && e.prev != prev.hash {
			problem("%s: journal event %d does not chain to event %d", CodesFile, seq, seq-1)
		}
	}
	// A renewed link belongs to a message of its own, which the order of
	// the renewal ties to the line of the recipient.
	lineOf := map[string]string{}
	for _, r := range renewals {
		lineOf[r.newMs] = r.ms
	}
	has, read := map[string]bool{}, map[string]bool{}
	for _, l := range links {
		line := l.ms
		if of, renewed := lineOf[line]; renewed {
			line = of
		}
		has[line] = true
		if l.reads > 0 {
			cr.LinksRead++
			read[line] = true
		}
	}
	cr.Recipients, cr.RecipientsRead, cr.RecipientsRenewed = len(has), len(read), len(last)
	for _, kind := range []string{"refused_consumed", "refused_proof", "locked", "refused_expired", "refused_revoked", "sms_refused", "sms_exhausted"} {
		cr.Refused += cr.ByEvent[kind]
	}
	// A renewal revokes the link it replaces: the other revocations are the
	// issuer withdrawing a link.
	if cr.Revoked = cr.ByEvent["revoked"] - cr.Renewals; cr.Revoked < 0 {
		cr.Revoked = 0
	}
	for _, id := range fingerprints {
		if g := generated[id]; g != nil {
			g.fingerprint = true
		} else if links[id] != nil {
			problem("%s: a verification fingerprint was deposited for link %s, whose code the network does not produce", CodesFile, id)
		}
	}
	b.checkAttestations(rep, cr, meta.MOAGroupKey, generated, problem)
	// Every emitted line of a campaign of codes has its deposit. A line
	// refused before sending has no message, hence no code to deposit.
	for ms, hash := range messageHash {
		if hash != "" && !depositOfLine[ms] {
			problem("%s: line %s was emitted without a deposit", CodesFile, ms)
		}
	}
	for ms, hash := range renewalHash {
		if hash != "" && !depositOfLine[ms] {
			problem("%s: the message %s of a renewed link was emitted without a deposit", CodesFile, ms)
		}
	}
}

// checkCampaignJournal verifies journal-campagne.csv when the deliverable has
// one, whatever the kind of the campaign: every event is a leaf recomputed from its row and placed in its tree,
// and the events form a chain (numbered from 1 without a gap, each one
// carrying the leaf of the one before), so that none can be removed, added
// or moved.
func (b *Bundle) checkCampaignJournal(rep *Report) {
	if !fsx.Exists(b.FS, CampaignJournalFile) {
		return
	}
	// A campaign of codes reports its journal with its codes; another has
	// its journal alone, in trees of the stage "journal".
	cr := rep.Codes
	if cr == nil {
		cr = &CodesReport{}
	}
	before := len(rep.Problems)
	defer func() {
		cr.OK = cr.OK && len(rep.Problems) == before
		rep.JournalEvents, rep.JournalEventsOK = cr.Events, cr.EventsOK
	}()
	campaign := b.CampaignID()
	prev, n := "", 0
	err := b.forEachRowOf(CampaignJournalFile, func(row Row) error {
		n++
		cr.Events++
		var probs []string
		if leafv.FromMap(leafv.CampaignEvent, leafv.CampaignEventFields, row) != row["leaf"] {
			probs = append(probs, "leaf differs from the recomputation")
		}
		if row["campaign_id"] != campaign && campaign != "" {
			probs = append(probs, "belongs to another campaign")
		}
		if row["seq"] != strconv.Itoa(n) || row["prev_leaf"] != prev {
			probs = append(probs, "does not chain to the event before it")
		}
		if _, err := time.Parse(time.RFC3339Nano, row["at"]); err != nil {
			probs = append(probs, "instant unreadable")
		}
		if row["outcome"] != "done" && row["outcome"] != "failed" {
			probs = append(probs, fmt.Sprintf("unknown outcome %q", row["outcome"]))
		}
		prev = row["leaf"]
		b.place(row["tree"], row["index"], row["leaf"], &probs)
		if len(probs) == 0 {
			cr.EventsOK++
		} else if len(rep.Problems) < 80 {
			rep.problem("%s: event %s (%s): %s", CampaignJournalFile, row["seq"], row["event"], strings.Join(probs, "; "))
		}
		return nil
	})
	if err != nil {
		rep.problem("%s: %v", CampaignJournalFile, err)
	}
}

// CodeFact is one row of codes.csv about a line: the deposit of its link, an
// event of the reading journal about it, or the order of a renewal.
type CodeFact struct {
	Kind string // deposit, reading, renewal
	Row  Row
	// Renewed: the fact is about a link that replaced the one of the line.
	Renewed bool
	// Of a reading: the event of the journal behind it was recomputed and its
	// signature holds for the key of codes.json; JournalNote says why not.
	JournalOK   bool
	JournalNote string
}

// LineCodes is what the archive holds about the confidential link of a line.
type LineCodes struct {
	// Facts, in the order of codes.csv.
	Facts []CodeFact
	// Messages are the rows of preuve-renouvellements.csv of the messages
	// that carried a renewed link to the recipient of the line.
	Messages []Row
	// JournalKey is the SHA-256 of the key that signs the reading journal.
	JournalKey string
}

// journalKey reads from codes.json the key that signs the reading journal.
func (b *Bundle) journalKey() (ed25519.PublicKey, string, error) {
	raw, err := b.ReadFile(CodesKeysFile)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", CodesKeysFile, err)
	}
	var meta codesMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, "", fmt.Errorf("%s: %w", CodesKeysFile, err)
	}
	if meta.JournalPrefix != JournalPrefix {
		return nil, "", fmt.Errorf("%s: journal format %q is not one this verifier knows", CodesKeysFile, meta.JournalPrefix)
	}
	k, err := hex.DecodeString(meta.JournalKey)
	if err != nil || len(k) != ed25519.PublicKeySize {
		return nil, "", fmt.Errorf("%s: journal_public_key is not an Ed25519 public key in hexadecimal", CodesKeysFile)
	}
	return k, leafv.SHA256Hex(k), nil
}

// PlaceExtras records the position of every leaf that preuve.csv does not
// carry: the messages of the renewed links, the codes and the journal of the
// campaign. The verification of one line needs them to rebuild its trees.
func (b *Bundle) PlaceExtras() error {
	var ignored []string // a leaf out of place fails the tree it claims
	if fsx.Exists(b.FS, RenewalsProofFile) {
		if err := b.forEachRowOf(RenewalsProofFile, func(row Row) error { b.CheckRow(row); return nil }); err != nil {
			return fmt.Errorf("%s: %w", RenewalsProofFile, err)
		}
	}
	for _, name := range []string{CodesFile, CampaignJournalFile} {
		if !fsx.Exists(b.FS, name) {
			continue
		}
		err := b.forEachRowOf(name, func(row Row) error {
			b.place(row["tree"], row["index"], row["leaf"], &ignored)
			return nil
		})
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// CodesOfLine gathers what codes.csv says of a line: the deposit of its link
// and every event about it, the orders that renewed the link, then the
// deposit and the events of each new link. It returns nil for an archive
// without codes. The leaves are left to the caller; the event of the journal
// behind each reading is verified here.
func (b *Bundle) CodesOfLine(msID string) (*LineCodes, error) {
	if !fsx.Exists(b.FS, CodesFile) {
		return nil, nil
	}
	pub, keySHA, keyErr := b.journalKey()
	// The messages of the recipient: the one of the line, then the one of
	// each renewed link, which every order of renewal of the line names.
	mine := map[string]bool{msID: true}
	err := b.forEachRowOf(CodesFile, func(row Row) error {
		if row["kind"] == "renewal" && row["ms_id"] == msID && row["new_ms_id"] != "" {
			mine[row["new_ms_id"]] = true
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", CodesFile, err)
	}
	lc := &LineCodes{JournalKey: keySHA}
	err = b.forEachRowOf(CodesFile, func(row Row) error {
		if !mine[row["ms_id"]] {
			return nil
		}
		f := CodeFact{Kind: row["kind"], Row: row, Renewed: row["kind"] != "renewal" && row["ms_id"] != msID}
		if f.Kind == "reading" {
			seq, errSeq := strconv.ParseUint(row["journal_seq"], 10, 64)
			at, errAt := time.Parse(time.RFC3339Nano, row["event_at"])
			switch {
			case keyErr != nil:
				f.JournalNote = keyErr.Error()
			case errSeq != nil || errAt != nil:
				f.JournalNote = "journal_seq or event_at unreadable"
			default:
				sum := JournalEventHash(seq, at, row["event_kind"], row["link_id"], row["campaign_id"], row["journal_prev"])
				sig, errSig := hex.DecodeString(row["journal_sig"])
				switch {
				case hex.EncodeToString(sum[:]) != row["journal_event_hash"]:
					f.JournalNote = "journal event fingerprint differs from the recomputation"
				case errSig != nil || !ed25519.Verify(pub, sum[:], sig):
					f.JournalNote = "journal event signature is not valid for the key of " + CodesKeysFile
				case row["journal_key"] != keySHA:
					f.JournalNote = "journal_key is not the key of " + CodesKeysFile
				default:
					f.JournalOK = true
				}
			}
		}
		lc.Facts = append(lc.Facts, f)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", CodesFile, err)
	}
	if len(mine) > 1 && fsx.Exists(b.FS, RenewalsProofFile) {
		err := b.forEachRowOf(RenewalsProofFile, func(row Row) error {
			if row["ms_id"] != msID && mine[row["ms_id"]] {
				lc.Messages = append(lc.Messages, row)
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", RenewalsProofFile, err)
		}
	}
	return lc, nil
}
