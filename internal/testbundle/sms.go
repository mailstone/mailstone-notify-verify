package testbundle

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
)

// SMSOptions of BuildSMS.
type SMSOptions struct {
	// Correction: the third line has no status from the carrier at first,
	// then is delivered, in a later tree.
	Correction bool
	Unclosed   bool
	// OptOuts: a seventh line is set aside because its number is on the
	// opposition list of the carrier; the campaign has its journal, which
	// tells which list was read, and oppositions.csv.
	OptOuts bool
	Now     time.Time
}

const smsProofHeader = "ms_id;campaign_id;recipient_phone;customer_ref;text;text_hash;segments;sender;submitted_at;carrier;carrier_ref;carrier_response;emission_leaf;emission_tree;emission_index;delivery_status;carrier_status;status_at;delivery_leaf;delivery_tree;delivery_index;correction_status;correction_carrier_status;correction_status_at;correction_leaf;correction_tree;correction_index"

// BuildSMS writes into dir the synthetic proof bundle of a campaign sent by
// SMS: six lines to numbers of the range kept for fiction (+33 6 39 98 …),
// one of each outcome. Line 1 is delivered, 2 not delivered, 3 without status
// (delivered later with Correction), 4 refused by the carrier, 5 set aside
// before sending, 6 delivered in two segments.
func BuildSMS(dir string, opts SMSOptions) (*Bundle, error) {
	if opts.Now.IsZero() {
		opts.Now = time.Now().Add(-2 * time.Hour)
	}
	auth, err := NewAuthority()
	if err != nil {
		return nil, err
	}
	campaign := fmt.Sprintf("%s-%s-4%s-8%s-%s", randHex(4), randHex(2), randHex(2)[1:], randHex(2)[1:], randHex(6))
	short := campaign[:8]
	b := &Bundle{Dir: dir, Campaign: campaign, Authority: auth, AnchorsPEM: auth.PEM}
	t0 := opts.Now
	const sender, carrier = "EXEMPLE", "essai"

	type line struct{ phone, written, ref, name, status, carrierStatus, note string }
	lines := []line{
		{"+33639980001", "06 39 98 00 01", "D-0001", "Alice", "delivered", "DELIVRD", ""},
		{"+33639980002", "0639980002", "D-0002", "Bruno", "undelivered", "UNDELIV: absent subscriber", ""},
		{"+33639980003", "+33 6 39 98 00 03", "D-0003", "Chloé", "unknown", "", ""},
		{"+33639980004", "06.39.98.00.04", "D-0004", "David", "rejected", "", "refused: number refused by the carrier"},
		{"01 99 00 00 05", "01 99 00 00 05", "D-0005", "Emma", "not_sent", "", "rejected before sending: numéro de mobile invalide"},
		{"+33639980006", "0639980006", "D-0006", "Félix", "delivered", "DELIVRD", ""},
	}
	if opts.OptOuts {
		lines = append(lines, line{"+33639980007", "06 39 98 00 07", "D-0007", "Gilles", "not_sent", "", "rejected before sending: numéro sur la liste d'opposition de l'opérateur"})
	}
	var input bytes.Buffer
	input.WriteString("mobile;reference;prenom\n")
	for i, l := range lines {
		input.WriteString(l.written + ";" + l.ref + ";" + l.name + "\n")
		b.Lines = append(b.Lines, Line{MsID: fmt.Sprintf("%s-%07d", short, i+1), Recipient: l.phone, Name: l.name, Status: l.status})
	}
	template := []byte("EXEMPLE : bonjour {{.prenom}}, une information sur votre dossier {{.reference}} vous attend.")
	for name, data := range map[string][]byte{"recu/input.csv": input.Bytes(), "recu/template.txt": template} {
		if err := write(dir, name, data); err != nil {
			return nil, err
		}
	}

	openFacts := map[string]string{"campaign_id": campaign, "input_sha256": sha(input.Bytes()), "text_sha256": sha(template), "sender": sender,
		"max_segments": "2", "line_count": strconv.Itoa(len(lines)), "created_at": stamp(t0), "original_sha256": ""}
	openLeaf := leafv.FromMap(leafv.SMSOpen, leafv.SMSOpenFields, openFacts)
	open := &tree{name: "open-1", stage: "open", seq: 1, leaves: []string{openLeaf}, root: openLeaf}
	if err := b.anchor(open, t0.Add(5*time.Second)); err != nil {
		return nil, err
	}
	if err := writeRecord(dir, "opening.json", "open", leafv.SMSOpen, leafv.SMSOpenFields, openFacts, openLeaf, open); err != nil {
		return nil, err
	}

	rows := make([]map[string]string, len(lines))
	emission := &tree{name: "emission-1", stage: "emission", seq: 1}
	emission.link(open)
	for i, l := range lines {
		// The accented first name is brought back to the GSM alphabet, as the
		// service does with the values of the customer's file.
		text := "EXEMPLE : bonjour " + strings.NewReplacer("é", "e").Replace(l.name) + ", une information sur votre dossier " + l.ref + " vous attend."
		if i == 5 {
			text += " " + strings.Repeat("Montant : 12 €. ", 6) + "Merci."
		}
		row := map[string]string{"ms_id": b.Lines[i].MsID, "campaign_id": campaign, "recipient_phone": l.phone, "customer_ref": l.ref,
			"sender": sender, "carrier": carrier, "carrier_response": "accepted"}
		switch l.status {
		case "not_sent":
			row["segments"], row["submitted_at"], row["carrier"], row["carrier_response"] = "0", "0001-01-01T00:00:00.000Z", "none", l.note
		case "rejected":
			row["text"], row["text_hash"], row["segments"], row["submitted_at"], row["carrier_response"] = text, sha([]byte(text)), "1", stamp(t0.Add(time.Minute)), l.note
		default:
			segments := "1"
			if i == 5 {
				segments = "2"
			}
			row["text"], row["text_hash"], row["segments"], row["submitted_at"] = text, sha([]byte(text)), segments, stamp(t0.Add(time.Minute))
			row["carrier_ref"] = fmt.Sprintf("essai-%06d", i+1)
		}
		row["emission_leaf"] = leafv.FromMap(leafv.SMSEmission, leafv.SMSEmissionFields, row)
		row["emission_tree"], row["emission_index"] = emission.name, strconv.Itoa(len(emission.leaves))
		emission.leaves = append(emission.leaves, row["emission_leaf"])
		rows[i] = row
	}
	if err := b.anchor(emission, t0.Add(2*time.Minute)); err != nil {
		return nil, err
	}

	delivery := &tree{name: "delivery-1", stage: "delivery", seq: 1}
	delivery.link(open)
	for i, l := range lines {
		row := rows[i]
		row["delivery_status"], row["carrier_status"] = l.status, l.carrierStatus
		if l.status == "delivered" || l.status == "undelivered" {
			row["status_at"] = stamp(t0.Add(time.Minute + 3*time.Second))
		}
		row["delivery_leaf"] = leafv.FromMap(leafv.SMSDelivery, leafv.SMSDeliveryFields, row)
		row["delivery_tree"], row["delivery_index"] = delivery.name, strconv.Itoa(len(delivery.leaves))
		delivery.leaves = append(delivery.leaves, row["delivery_leaf"])
	}
	if err := b.anchor(delivery, t0.Add(10*time.Minute)); err != nil {
		return nil, err
	}
	trees := []*tree{open, emission, delivery}
	var journalCSV, optOutsCSV []byte
	if opts.OptOuts {
		// The journal of the campaign: the reading of the opposition list,
		// then what was asked of the campaign.
		jt := &tree{name: "journal-1", stage: "journal", seq: 1}
		jt.link(open)
		var journal bytes.Buffer
		journal.WriteString(journalHeader + "\n")
		jcols := strings.Split(journalHeader, ";")
		list := sha([]byte("+33639980007\n+33639980099\n"))
		prev := ""
		for i, e := range [][4]string{
			{"sms_optout_list", "service", "done", "adapter=essai; carrier=" + carrier + "; lines_set_aside=1; list=read; list_sha256=" + list + "; numbers=2; read_at=" + stamp(t0)},
			{"prepare", "alice", "done", "line_count=" + strconv.Itoa(len(lines))}, {"start", "alice", "done", "force=false"},
			{"status", "service", "done", "status=sent"}} {
			row := map[string]string{"campaign_id": campaign, "seq": strconv.Itoa(i + 1), "prev_leaf": prev, "event": e[0], "actor": e[1],
				"at": stamp(t0.Add(time.Duration(i+1) * time.Second)), "outcome": e[2], "detail": e[3]}
			row["leaf"] = leafv.FromMap(leafv.CampaignEvent, leafv.CampaignEventFields, row)
			row["tree"], row["index"] = jt.name, strconv.Itoa(len(jt.leaves))
			jt.leaves = append(jt.leaves, row["leaf"])
			prev = row["leaf"]
			vals := make([]string, len(jcols))
			for k, c := range jcols {
				vals[k] = row[c]
				if strings.Contains(vals[k], ";") {
					vals[k] = `"` + vals[k] + `"` // as a CSV writer quotes it
				}
			}
			journal.WriteString(strings.Join(vals, ";") + "\n")
		}
		if err := b.anchor(jt, t0.Add(40*time.Minute)); err != nil {
			return nil, err
		}
		trees = append(trees, jt)
		journalCSV = journal.Bytes()
		optOutsCSV = []byte("ligne;ms_id;numero;reference;motif\n7;" + b.Lines[6].MsID + ";+33639980007;D-0007;numéro sur la liste d'opposition de l'opérateur\n")
	}
	if opts.Correction {
		row := rows[2]
		later := &tree{name: "delivery-2", stage: "delivery", seq: 2}
		later.link(delivery)
		row["correction_status"], row["correction_carrier_status"], row["correction_status_at"] = "delivered", "DELIVRD", stamp(t0.Add(20*time.Minute))
		facts := map[string]string{}
		for k, v := range row {
			facts[k] = v
		}
		facts["delivery_status"], facts["carrier_status"], facts["status_at"] = row["correction_status"], row["correction_carrier_status"], row["correction_status_at"]
		row["correction_leaf"] = leafv.FromMap(leafv.SMSDelivery, leafv.SMSDeliveryFields, facts)
		row["correction_tree"], row["correction_index"] = later.name, "1"
		later.leaves = append(later.leaves, row["correction_leaf"])
		if err := b.anchor(later, t0.Add(30*time.Minute)); err != nil {
			return nil, err
		}
		trees = append(trees, later)
		b.Lines[2].Status = "delivered"
	}

	var proof bytes.Buffer
	proof.WriteString(smsProofHeader + "\n")
	cols := strings.Split(smsProofHeader, ";")
	for _, row := range rows {
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = row[c]
		}
		proof.WriteString(strings.Join(vals, ";") + "\n")
	}
	labels := map[string]string{"delivered": "Remis", "undelivered": "Non remis", "expired": "Non remis dans le délai",
		"unknown": "Sans statut de l'opérateur", "rejected": "Refusé par le prestataire SMS", "not_sent": "Non envoyé"}
	var result bytes.Buffer
	result.WriteString("mobile;reference;prenom;ms_id;ms_statut;ms_date;ms_detail;ms_segments\n")
	local := func(s string) string {
		at, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return ""
		}
		return at.In(time.FixedZone("CET", 3600)).Format("02/01/2006 15:04:05")
	}
	for i, l := range lines {
		row := rows[i]
		st, date := row["delivery_status"], local(row["status_at"])
		if row["correction_leaf"] != "" {
			st, date = row["correction_status"], local(row["correction_status_at"])
		}
		if date == "" {
			date = local(stamp(t0.Add(time.Minute)))
		}
		segments := row["segments"]
		if segments == "0" {
			segments = ""
		}
		result.WriteString(l.written + ";" + l.ref + ";" + l.name + ";" + row["ms_id"] + ";" + labels[st] + ";" + date + ";" + labels[st] + ";" + segments + "\n")
	}
	var treesCSV bytes.Buffer
	treesCSV.WriteString(treesHeader + "\n")
	for _, t := range trees {
		treesCSV.WriteString(strings.Join([]string{t.name, t.stage, strconv.Itoa(t.seq), t.root, strconv.Itoa(len(t.leaves)), t.closedAt, t.prevTree, t.prevRoot, t.prevTSASHA,
			t.tsaFile, t.tsaSHA, "Autorité de test", t.tsaSerial, t.tsaTime, "false", "testnet", "", "", "", "anchored"}, ";") + "\n")
	}
	report, err := reportPDF(campaign, len(lines))
	if err != nil {
		return nil, err
	}
	guide := []byte("# Guide technique (dossier de test)\n\nCe dossier a été produit par les tests de MailStone Notify Verify : campagne par SMS, numéros de la plage réservée à la fiction, autorité d'horodatage de test.\n")
	for name, data := range map[string][]byte{"preuve.csv": proof.Bytes(), "resultat.csv": result.Bytes(), "trees.csv": treesCSV.Bytes(), "rapport.pdf": report, "GUIDE-TECHNIQUE.md": guide} {
		if err := write(dir, name, data); err != nil {
			return nil, err
		}
	}
	if opts.OptOuts {
		for name, data := range map[string][]byte{"journal-campagne.csv": journalCSV, "oppositions.csv": optOutsCSV} {
			if err := write(dir, name, data); err != nil {
				return nil, err
			}
		}
	}
	for _, t := range trees {
		b.Trees = append(b.Trees, t.name)
	}
	if opts.Unclosed {
		return b, nil
	}
	closeFacts := map[string]string{"campaign_id": campaign, "result_sha256": sha(result.Bytes()), "proof_sha256": sha(proof.Bytes()), "trees_sha256": sha(treesCSV.Bytes()),
		"report_sha256": sha(report), "closed_at": stamp(t0.Add(time.Hour))}
	closeLeaf := leafv.FromMap(leafv.Close, leafv.CloseFields, closeFacts)
	closing := &tree{name: "close-1", stage: "close", seq: 1, leaves: []string{closeLeaf}, root: closeLeaf}
	if err := b.anchor(closing, t0.Add(time.Hour+5*time.Second)); err != nil {
		return nil, err
	}
	if err := writeRecord(dir, "closing.json", "close", leafv.Close, leafv.CloseFields, closeFacts, closeLeaf, closing); err != nil {
		return nil, err
	}
	b.Trees = append(b.Trees, "close-1")
	return b, nil
}
