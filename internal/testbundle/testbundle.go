// Package testbundle builds a synthetic MailStone Notify proof bundle for
// the tests: a few lines to example.test addresses, their messages, the
// proof file, the trees, the opening and closing records, a report, and
// RFC 3161 tokens issued by a throwaway authority created with the bundle.
// Everything follows the published format the verifier re-implements
// (GUIDE-TECHNIQUE.md of every real archive). Only tests import this
// package: the delivered binaries never trust the throwaway authority.
package testbundle

import (
	"bytes"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/digitorus/timestamp"
	"github.com/go-pdf/fpdf"
	bls "github.com/kilic/bls12-381"

	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/merklev"
	"github.com/mailstone/mailstone-notify-verify/internal/moav"
	"github.com/mailstone/mailstone-notify-verify/internal/msgv"
)

// Authority is a throwaway timestamping authority: a root CA and a
// timestamping unit certificate it issued, both created in memory.
type Authority struct {
	CA     *x509.Certificate
	CAKey  *rsa.PrivateKey
	TSU    *x509.Certificate
	TSUKey *rsa.PrivateKey
	// PEM is the root certificate, what the verifier must trust (tsav.AddAnchors).
	PEM    []byte
	serial int64
}

// NewAuthority creates the root and the timestamping unit.
func NewAuthority() (*Authority, error) {
	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	caTpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Autorité racine de test MailStone Notify Verify", Organization: []string{"Test"}},
		NotBefore: now.Add(-72 * time.Hour), NotAfter: now.Add(10 * 365 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nil, err
	}
	tsuKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	tsuTpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Unité d'horodatage de test", Organization: []string{"Test"}},
		NotBefore: now.Add(-72 * time.Hour), NotAfter: now.Add(5 * 365 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageTimeStamping},
	}
	tsuDER, err := x509.CreateCertificate(rand.Reader, tsuTpl, ca, &tsuKey.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	tsu, err := x509.ParseCertificate(tsuDER)
	if err != nil {
		return nil, err
	}
	return &Authority{CA: ca, CAKey: caKey, TSU: tsu, TSUKey: tsuKey, PEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), serial: 1000}, nil
}

// Token issues a timestamp response over a root (hexadecimal SHA-256), at
// the given time. It returns the DER response (the .tsr file) and the serial.
func (a *Authority) Token(rootHex string, at time.Time) ([]byte, string, error) {
	root, err := hex.DecodeString(rootHex)
	if err != nil || len(root) != 32 {
		return nil, "", fmt.Errorf("root %q is not a SHA-256", rootHex)
	}
	a.serial++
	ts := timestamp.Timestamp{HashAlgorithm: crypto.SHA256, HashedMessage: root, Time: at, SerialNumber: big.NewInt(a.serial),
		Policy: asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 99999, 1, 1}, Certificates: []*x509.Certificate{a.CA}, AddTSACertificate: true}
	resp, err := ts.CreateResponse(a.TSU, a.TSUKey)
	if err != nil {
		return nil, "", err
	}
	return resp, strconv.FormatInt(a.serial, 10), nil
}

// Options of Build.
type Options struct {
	Lines      int  // recipients (default 4)
	Correction bool // the second line is refused, then delivered in a later tree
	Attachment bool // the first message carries an attachment (detached form)
	Unclosed   bool // no closing record (a bundle delivered before closing)
	// DisorderedTokens dates the correction tree's token before the first
	// delivery tree's: a bundle whose tokens contradict the order of the trees.
	DisorderedTokens bool
	// Original, when set, is the content of the customer's original file:
	// the opening leaf is then of version 2 and seals its fingerprint.
	// OpenV2 alone gives a version 2 leaf with an empty fingerprint.
	Original []byte
	OpenV2   bool
	// Codes makes it a campaign of confidential codes: a deposit per line,
	// reading events signed by a throwaway reading journal, codes.csv,
	// codes.json and the trees of the codes.
	Codes bool
	// Journal (without Codes): the campaign has its journal, in a tree of
	// the stage "journal" (with Codes the journal is always there, among the
	// leaves of the links).
	Journal bool
	// Generated (with Codes): the code of each link is produced at the
	// reading, the deposits hold none.
	Generated bool
	// Renewal renews the link of the second line (with Codes, two lines at
	// least): a message added after those of the file, proven in
	// preuve-renouvellements.csv, a new deposit and the order of the renewal.
	Renewal bool
	Now     time.Time
}

// Line is one recipient of the synthetic campaign.
type Line struct {
	MsID, Recipient, Name, Status string
}

// Bundle is what Build produced.
type Bundle struct {
	Dir        string
	Campaign   string
	Lines      []Line
	Authority  *Authority
	AnchorsPEM []byte
	Trees      []string // in token order: open-1, emission-1, delivery-1[, delivery-2][, close-1]
	// JournalKey signs the events of the reading journal (Options.Codes).
	JournalKey ed25519.PrivateKey
	// Attestations (Options.Generated) is the file of attestations the issuer
	// would save: one line per link whose code was produced (the first two).
	// It is not written in Dir. GroupSign signs as the group of the network
	// does, for the tests that forge a line.
	Attestations []byte
	GroupSign    func(identity, fingerprint string) string
	// GroupKey is the public key of that group, what the verifier must trust
	// (moav.AddGroups).
	GroupKey string
}

type tree struct {
	name, stage        string
	seq                int
	leaves             []string
	root               string
	prevTree, prevRoot string
	prevTSASHA         string
	tsaFile, tsaSHA    string
	tsaSerial, tsaTime string
	closedAt           string
}

const proofHeader = "ms_id;campaign_id;recipient_email;customer_ref;message_id;content_hash;attachments;attachments_hash;message_hash;submitted_at;relay;relay_ref;relay_response;emission_leaf;emission_tree;emission_index;delivery_status;smtp_code;smtp_response;delivered_at;try_count;provider_event_id;delivery_leaf;delivery_tree;delivery_index;correction_status;correction_smtp_code;correction_smtp_response;correction_delivered_at;correction_try_count;correction_event_id;correction_leaf;correction_tree;correction_index"

const treesHeader = "tree;stage;seq;root;leaf_count;closed_at;prev_tree;prev_root;prev_tsa_sha256;tsa_file;tsa_sha256;tsa_provider;tsa_serial;tsa_time;tsa_fallback;stellar_network;stellar_tx;stellar_ledger;stellar_time;status"

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func randBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func write(dir, name string, data []byte) error {
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

func sha(b []byte) string { return leafv.SHA256Hex(b) }

// Build writes a synthetic proof bundle into dir.
func Build(dir string, opts Options) (*Bundle, error) {
	if opts.Lines <= 0 {
		opts.Lines = 4
	}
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

	// 1. What the customer handed over.
	names := []string{"Alice EXEMPLE", "Bruno MODÈLE", "Chloé TÉMOIN", "David ESSAI", "Emma PREUVE", "Félix JALON", "Gaëlle REPÈRE", "Hugo ÉTALON"}
	var input bytes.Buffer
	input.WriteString("Civilité;Prénom NOM;Adresse mail\n")
	for i := 0; i < opts.Lines; i++ {
		name := names[i%len(names)]
		if i >= len(names) {
			name = fmt.Sprintf("%s %d", name, i)
		}
		civ := "Mme"
		if i%2 == 1 {
			civ = "M."
		}
		addr := strings.ToLower(strings.Fields(name)[0]) + strconv.Itoa(i+1) + "@example.test"
		addr = strings.NewReplacer("é", "e", "ë", "e", "è", "e").Replace(addr)
		input.WriteString(civ + ";" + name + ";" + addr + "\n")
		b.Lines = append(b.Lines, Line{MsID: fmt.Sprintf("%s-%07d", short, i+1), Recipient: addr, Name: name})
	}
	html := []byte("<html><body><p>Bonjour {{.Nom}},</p><p>Ceci est un avis de test.</p></body></html>\n")
	text := []byte("Bonjour {{.Nom}},\n\nCeci est un avis de test.\n")
	for name, data := range map[string][]byte{"recu/input.csv": input.Bytes(), "recu/template.html": html, "recu/template.txt": text} {
		if err := write(dir, name, data); err != nil {
			return nil, err
		}
	}
	var pieces []msgv.Piece
	piecesCSV := "sha256;nom;taille\n"
	manifest := "none"
	if opts.Attachment {
		data := []byte("Avis de test : document joint.\n" + strings.Repeat("Ligne de remplissage pour dépasser une ligne de base64.\n", 4))
		p := msgv.Piece{Name: "avis.txt", SHA256: sha(data), Size: int64(len(data))}
		pieces = []msgv.Piece{p}
		if err := write(dir, "pieces/"+p.SHA256, data); err != nil {
			return nil, err
		}
		piecesCSV += p.SHA256 + ";" + p.Name + ";" + strconv.FormatInt(p.Size, 10) + "\n"
		lines := []string{p.SHA256 + "\t" + p.Name + "\n"}
		sort.Strings(lines)
		manifest = sha([]byte(strings.Join(lines, "")))
	}
	if err := write(dir, "pieces.csv", []byte(piecesCSV)); err != nil {
		return nil, err
	}

	// 2. The opening record, sealed before the first message.
	openFacts := map[string]string{"campaign_id": campaign, "input_sha256": sha(input.Bytes()), "html_sha256": sha(html), "text_sha256": sha(text),
		"subject": "Avis de test", "attachments_manifest_sha256": manifest, "line_count": strconv.Itoa(opts.Lines), "created_at": stamp(t0)}
	openPrefix, openFields := leafv.Open, leafv.OpenFields
	if opts.OpenV2 || opts.Original != nil {
		openPrefix, openFields = leafv.OpenV2, leafv.OpenV2Fields
		openFacts["original_sha256"] = ""
		if opts.Original != nil {
			openFacts["original_sha256"] = sha(opts.Original)
		}
	}
	openLeaf := leafv.FromMap(openPrefix, openFields, openFacts)
	open := &tree{name: "open-1", stage: "open", seq: 1, leaves: []string{openLeaf}, root: openLeaf}
	if err := b.anchor(open, t0.Add(5*time.Second)); err != nil {
		return nil, err
	}
	if err := writeRecord(dir, "opening.json", "open", openPrefix, openFields, openFacts, openLeaf, open); err != nil {
		return nil, err
	}

	// 3. The messages and the emission leaves.
	pieceDir = filepath.Join(dir, "pieces")
	rows := make([]map[string]string, opts.Lines)
	emission := &tree{name: "emission-1", stage: "emission", seq: 1}
	emission.link(open)
	for i, l := range b.Lines {
		msgID := fmt.Sprintf("%s.%s.%s@example.test", short, l.MsID, randHex(3))
		var linePieces []msgv.Piece
		if i == 0 && opts.Attachment {
			linePieces = pieces
		}
		stored, exact := message(campaign, l, msgID, opts.Now.Add(time.Duration(i)*time.Second), linePieces)
		if linePieces != nil {
			if err := write(dir, "messages/"+l.MsID+".eml.sans-pieces", stored); err != nil {
				return nil, err
			}
		} else if err := write(dir, "messages/"+l.MsID+".eml", exact); err != nil {
			return nil, err
		}
		attachNames := ""
		for _, p := range linePieces {
			attachNames += p.Name
		}
		row := map[string]string{"ms_id": l.MsID, "campaign_id": campaign, "recipient_email": l.Recipient, "customer_ref": l.Name, "message_id": msgID,
			"content_hash": randHex(32), "attachments": attachNames, "attachments_hash": msgv.AttachmentsHash(linePieces), "message_hash": sha(exact),
			"submitted_at": stamp(t0.Add(time.Duration(10+2*i) * time.Second)), "relay": "tem", "relay_ref": randHex(8), "relay_response": "250 2.0.0 OK"}
		row["emission_leaf"] = leafv.FromMap(leafv.Emission, leafv.EmissionFields, row)
		row["emission_tree"], row["emission_index"] = emission.name, strconv.Itoa(len(emission.leaves))
		emission.leaves = append(emission.leaves, row["emission_leaf"])
		rows[i] = row
	}
	if err := b.anchor(emission, t0.Add(time.Duration(20+2*opts.Lines)*time.Second)); err != nil {
		return nil, err
	}

	// 4. The answers of the recipients' servers and the delivery leaves.
	delivery := &tree{name: "delivery-1", stage: "delivery", seq: 1}
	delivery.link(open)
	for i, row := range rows {
		status, code, resp := "delivered", "250", "250 2.0.0 OK: queued as "+randHex(6)
		switch {
		case i == opts.Lines-1 && opts.Lines > 1:
			status, code, resp = "mailbox_not_found", "550", "550 5.1.1 The email account that you tried to reach does not exist"
		case i == 1 && opts.Correction:
			status, code, resp = "dropped", "550", "550 5.7.1 Service refuse. Veuillez essayer plus tard."
		}
		row["delivery_status"], row["smtp_code"], row["smtp_response"] = status, code, resp
		row["delivered_at"], row["try_count"], row["provider_event_id"] = stamp(t0.Add(time.Duration(60+5*i)*time.Second)), "1", randHex(8)
		row["delivery_leaf"] = leafv.FromMap(leafv.Delivery, leafv.DeliveryFields, row)
		row["delivery_tree"], row["delivery_index"] = delivery.name, strconv.Itoa(len(delivery.leaves))
		delivery.leaves = append(delivery.leaves, row["delivery_leaf"])
		b.Lines[i].Status = status
	}
	if err := b.anchor(delivery, t0.Add(time.Duration(120+5*opts.Lines)*time.Second)); err != nil {
		return nil, err
	}
	trees := []*tree{emission, delivery}
	if opts.Correction && opts.Lines > 1 {
		row := rows[1]
		corr := &tree{name: "delivery-2", stage: "delivery", seq: 2}
		corr.link(delivery)
		facts := map[string]string{}
		for k, v := range row {
			facts[k] = v
		}
		row["correction_status"], row["correction_smtp_code"], row["correction_smtp_response"] = "delivered", "250", "250 2.0.0 OK: queued as "+randHex(6)
		row["correction_delivered_at"], row["correction_try_count"], row["correction_event_id"] = stamp(t0.Add(40*time.Minute)), "2", randHex(8)
		facts["delivery_status"], facts["smtp_code"], facts["smtp_response"] = row["correction_status"], row["correction_smtp_code"], row["correction_smtp_response"]
		facts["delivered_at"], facts["try_count"], facts["provider_event_id"] = row["correction_delivered_at"], row["correction_try_count"], row["correction_event_id"]
		row["correction_leaf"] = leafv.FromMap(leafv.Delivery, leafv.DeliveryFields, facts)
		row["correction_tree"], row["correction_index"] = corr.name, strconv.Itoa(len(corr.leaves))
		corr.leaves = append(corr.leaves, row["correction_leaf"])
		b.Lines[1].Status = "delivered"
		corrAt := t0.Add(41 * time.Minute)
		if opts.DisorderedTokens {
			corrAt = t0.Add(30 * time.Second)
		}
		if err := b.anchor(corr, corrAt); err != nil {
			return nil, err
		}
		trees = append(trees, corr)
	}

	// 4 bis. A renewed link: its message is a line added after those of the
	// file, with its own leaves in trees that follow the others.
	var renewed map[string]string
	if opts.Codes && opts.Renewal && opts.Lines > 1 {
		of := b.Lines[1]
		l := Line{MsID: fmt.Sprintf("%s-%07d", short, opts.Lines+1), Recipient: of.Recipient, Name: of.Name}
		msgID := fmt.Sprintf("%s.%s.%s@example.test", short, l.MsID, randHex(3))
		_, exact := message(campaign, l, msgID, t0.Add(20*time.Minute), nil)
		if err := write(dir, "messages/"+l.MsID+".eml", exact); err != nil {
			return nil, err
		}
		renewed = map[string]string{"ms_id": l.MsID, "campaign_id": campaign, "recipient_email": l.Recipient, "customer_ref": l.Name, "message_id": msgID,
			"content_hash": randHex(32), "attachments_hash": msgv.AttachmentsHash(nil), "message_hash": sha(exact),
			"submitted_at": stamp(t0.Add(20 * time.Minute)), "relay": "tem", "relay_ref": randHex(8), "relay_response": "250 2.0.0 OK",
			"renewal_of": rows[1]["ms_id"]}
		em := &tree{name: "emission-2", stage: "emission", seq: 2}
		em.link(emission)
		renewed["emission_leaf"] = leafv.FromMap(leafv.Emission, leafv.EmissionFields, renewed)
		renewed["emission_tree"], renewed["emission_index"] = em.name, "1"
		em.leaves = append(em.leaves, renewed["emission_leaf"])
		if err := b.anchor(em, t0.Add(42*time.Minute)); err != nil {
			return nil, err
		}
		lastDelivery := trees[len(trees)-1]
		de := &tree{name: fmt.Sprintf("delivery-%d", lastDelivery.seq+1), stage: "delivery", seq: lastDelivery.seq + 1}
		de.link(lastDelivery)
		renewed["delivery_status"], renewed["smtp_code"], renewed["smtp_response"] = "delivered", "250", "250 2.0.0 OK: queued as "+randHex(6)
		renewed["delivered_at"], renewed["try_count"], renewed["provider_event_id"] = stamp(t0.Add(21*time.Minute)), "1", randHex(8)
		renewed["delivery_leaf"] = leafv.FromMap(leafv.Delivery, leafv.DeliveryFields, renewed)
		renewed["delivery_tree"], renewed["delivery_index"] = de.name, "1"
		de.leaves = append(de.leaves, renewed["delivery_leaf"])
		if err := b.anchor(de, t0.Add(43*time.Minute)); err != nil {
			return nil, err
		}
		trees = append(trees, em, de)
	}

	// 4 ter. The codes: a deposit per line, then what the reading journal saw.
	var codesCSV, codesJSON, journalCSV []byte
	if opts.Codes {
		var secretTrees []*tree
		if codesCSV, codesJSON, journalCSV, secretTrees, err = b.codes(campaign, rows, renewed, open, t0, opts.Generated); err != nil {
			return nil, err
		}
		trees = append(trees, secretTrees...)
	} else if opts.Journal {
		jt := &tree{name: "journal-1", stage: "journal", seq: 1}
		jt.link(open)
		var journal bytes.Buffer
		journal.WriteString(journalHeader + "\n")
		jcols := strings.Split(journalHeader, ";")
		prev := ""
		for i, e := range [][4]string{{"prepare", "alice", "done", "line_count=" + strconv.Itoa(len(rows))}, {"start", "alice", "done", "force=false"},
			{"status", "service", "done", "status=sent"}, {"close", "alice", "done", "force=true"}, {"status", "service", "done", "status=closing"}} {
			row := map[string]string{"campaign_id": campaign, "seq": strconv.Itoa(i + 1), "prev_leaf": prev, "event": e[0], "actor": e[1],
				"at": stamp(t0.Add(time.Duration(i+1) * 5 * time.Minute)), "outcome": e[2], "detail": e[3]}
			row["leaf"] = leafv.FromMap(leafv.CampaignEvent, leafv.CampaignEventFields, row)
			row["tree"], row["index"] = jt.name, strconv.Itoa(len(jt.leaves))
			jt.leaves = append(jt.leaves, row["leaf"])
			prev = row["leaf"]
			vals := make([]string, len(jcols))
			for k, c := range jcols {
				vals[k] = row[c]
			}
			journal.WriteString(strings.Join(vals, ";") + "\n")
		}
		if err := b.anchor(jt, t0.Add(50*time.Minute)); err != nil {
			return nil, err
		}
		trees = append(trees, jt)
		journalCSV = journal.Bytes()
	}

	// 5. The delivered files.
	var proof bytes.Buffer
	proof.WriteString(proofHeader + "\n")
	cols := strings.Split(proofHeader, ";")
	for _, row := range rows {
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = row[c]
		}
		proof.WriteString(strings.Join(vals, ";") + "\n")
	}
	var result bytes.Buffer
	result.WriteString("Civilité;Prénom NOM;Adresse mail;ms_id;ms_statut;ms_date;ms_detail")
	if opts.Codes {
		result.WriteString(";ms_lien;ms_lien_date;ms_lien_refus")
	}
	result.WriteString("\n")
	status := map[string]string{"delivered": "Acheminé", "mailbox_not_found": "Adresse inconnue", "dropped": "Refusé par le serveur du destinataire"}
	for i, l := range b.Lines {
		inputLine := strings.Split(strings.TrimRight(input.String(), "\n"), "\n")[i+1]
		row := rows[i]
		st, date, detail := row["delivery_status"], row["delivered_at"], row["smtp_response"]
		if row["correction_leaf"] != "" {
			st, date, detail = row["correction_status"], row["correction_delivered_at"], row["correction_smtp_response"]
		}
		_ = l
		// The result file writes the service's local time without zone, as the real one does.
		if at, err := time.Parse(time.RFC3339Nano, date); err == nil {
			date = at.In(time.FixedZone("CET", 3600)).Format("02/01/2006 15:04:05")
		}
		link := ""
		if opts.Codes {
			link = ";Non ouvert;;"
			if i < 2 {
				link = ";Lu;" + t0.Add(time.Duration(10+i)*time.Minute).In(time.FixedZone("CET", 3600)).Format("02/01/2006 15:04:05") + ";"
			}
			if i == 1 {
				link += "1"
			}
		}
		result.WriteString(inputLine + ";" + row["ms_id"] + ";" + status[st] + ";" + date + ";" + detail + link + "\n")
	}
	var treesCSV bytes.Buffer
	treesCSV.WriteString(treesHeader + "\n")
	for _, t := range trees {
		treesCSV.WriteString(strings.Join([]string{t.name, t.stage, strconv.Itoa(t.seq), t.root, strconv.Itoa(len(t.leaves)), t.closedAt, t.prevTree, t.prevRoot, t.prevTSASHA,
			t.tsaFile, t.tsaSHA, "Autorité de test", t.tsaSerial, t.tsaTime, "false", "testnet", "", "", "", "anchored"}, ";") + "\n")
	}
	report, err := reportPDF(campaign, opts.Lines)
	if err != nil {
		return nil, err
	}
	guide := []byte("# Guide technique (dossier de test)\n\nCe dossier a été produit par les tests de MailStone Notify Verify : adresses example.test, autorité d'horodatage de test. Les règles de la preuve sont celles du guide remis avec chaque archive réelle : feuille = SHA-256 du préfixe et des champs séparés par LF ; arbre = SHA-256(gauche || droite), nœud impair apparié à lui-même, feuille de lien à l'index 0 ; jeton RFC 3161 sur la racine.\n")
	files := map[string][]byte{"preuve.csv": proof.Bytes(), "resultat.csv": result.Bytes(), "trees.csv": treesCSV.Bytes(), "rapport.pdf": report, "GUIDE-TECHNIQUE.md": guide}
	if opts.Codes {
		files["codes.csv"], files["codes.json"], files["journal-campagne.csv"] = codesCSV, codesJSON, journalCSV
	} else if opts.Journal {
		files["journal-campagne.csv"] = journalCSV
	}
	if renewed != nil {
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = renewed[c]
		}
		files["preuve-renouvellements.csv"] = []byte(proofHeader + "\n" + strings.Join(vals, ";") + "\n")
	}
	for name, data := range files {
		if err := write(dir, name, data); err != nil {
			return nil, err
		}
	}
	b.Trees = []string{"open-1", "emission-1", "delivery-1"}
	for _, t := range trees[2:] {
		b.Trees = append(b.Trees, t.name)
	}
	if opts.Unclosed {
		return b, nil
	}

	// 6. The closing record, sealed after the files were written.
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

// codesHeader is the header of codes.csv.
const codesHeader = "kind;campaign_id;ms_id;recipient_email;link_id;content;document_sha256;sealed_sha256;sealed_size;exact_message_hash;message_hash;max_reads;expires_at;deposited_at;identity;deposit_leaf;event_kind;event_at;journal_seq;journal_event_hash;journal_key;renewal_no;former_ms_id;former_link_id;new_ms_id;new_link_id;new_deposit_leaf;requested_by;requested_at;send_after;notice;journal_prev;journal_sig;leaf;tree;index"

// journalHeader is the header of journal-campagne.csv.
const journalHeader = "campaign_id;seq;prev_leaf;event;actor;at;outcome;reason;detail;leaf;tree;index"

// codes builds what a campaign of confidential codes adds: a deposit leaf per
// line in a first tree, then the events of a reading journal (the first link
// read once, the second read then tried again, with an event of another
// campaign in between) in a second tree. The journal is signed by a key
// created here; JournalKey keeps it for the tests that forge an event.
//
// The journal of the campaign goes with them: the preparation and the start
// in the first tree, the end of the sending in the second. With renewed (the
// proof row of the message of a renewed link), the second line had its link
// renewed: a deposit for the new link, the order of the renewal and its event
// of the journal join the second tree.
func (b *Bundle) codes(campaign string, rows []map[string]string, renewed map[string]string, open *tree, t0 time.Time, generated bool) (csvData, jsonData, journalData []byte, trees []*tree, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	var journal bytes.Buffer
	journal.WriteString(journalHeader + "\n")
	jcols := strings.Split(journalHeader, ";")
	jseq, jprev := 0, ""
	journalEvent := func(t *tree, event, actor string, at time.Time, outcome, reason, detail string) {
		jseq++
		row := map[string]string{"campaign_id": campaign, "seq": strconv.Itoa(jseq), "prev_leaf": jprev, "event": event, "actor": actor, "at": stamp(at),
			"outcome": outcome, "reason": reason, "detail": detail}
		row["leaf"] = leafv.FromMap(leafv.CampaignEvent, leafv.CampaignEventFields, row)
		row["tree"], row["index"] = t.name, strconv.Itoa(len(t.leaves))
		t.leaves = append(t.leaves, row["leaf"])
		jprev = row["leaf"]
		vals := make([]string, len(jcols))
		for i, c := range jcols {
			vals[i] = row[c]
		}
		journal.WriteString(strings.Join(vals, ";") + "\n")
	}
	b.JournalKey = priv
	keySHA := sha(pub)
	cols := strings.Split(codesHeader, ";")
	var out bytes.Buffer
	out.WriteString(codesHeader + "\n")
	emit := func(row map[string]string) {
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = row[c]
		}
		out.WriteString(strings.Join(vals, ";") + "\n")
	}
	// The group of the network, for codes produced at the reading: a secret
	// scalar, its public key in G2, signatures in G1.
	groupSecret := new(big.Int).SetBytes(randBytes(31))
	g2 := bls.NewG2()
	groupKey := hex.EncodeToString(g2.ToCompressed(g2.MulScalarBig(g2.New(), g2.One(), groupSecret)))
	b.GroupKey = groupKey
	b.GroupSign = func(identity, fingerprint string) string {
		id, _ := hex.DecodeString(identity)
		msg := moav.AttestMessage([moav.IdentityLen]byte(id), []byte(fingerprint))
		g1 := bls.NewG1()
		h, _ := g1.HashToCurve(msg[:], []byte(moav.DST))
		return hex.EncodeToString(g1.ToCompressed(g1.MulScalarBig(g1.New(), h, groupSecret)))
	}
	identities := map[string]string{}
	var attested []map[string]any
	deposits := &tree{name: "secret-1", stage: "secret", seq: 1}
	deposits.link(open)
	type dep struct{ link, leaf, ms string }
	var deps []dep
	for i, r := range rows {
		row := map[string]string{"kind": "deposit", "campaign_id": campaign, "ms_id": r["ms_id"], "recipient_email": r["recipient_email"],
			"link_id": "r" + randHex(11), "content": "code", "sealed_sha256": randHex(32), "sealed_size": "77",
			"exact_message_hash": randHex(32), "message_hash": r["message_hash"],
			"max_reads": "1", "expires_at": stamp(t0.Add(30 * 24 * time.Hour)), "deposited_at": stamp(t0.Add(time.Duration(i) * time.Millisecond))}
		switch {
		case generated:
			row["content"], row["sealed_size"], row["identity"] = "generated", "412", randHex(32)
			identities[row["link_id"]] = row["identity"]
		case i == 0:
			// The first link hands over a document with its code.
			row["content"], row["sealed_size"], row["document_sha256"] = "both", "248113", randHex(32)
		}
		row["leaf"] = leafv.FromMap(leafv.SecretDeposit, leafv.SecretDepositFields, row)
		row["tree"], row["index"] = deposits.name, strconv.Itoa(len(deposits.leaves))
		deposits.leaves = append(deposits.leaves, row["leaf"])
		deps = append(deps, dep{row["link_id"], row["leaf"], row["ms_id"]})
		emit(row)
	}
	journalEvent(deposits, "prepare", "alice", t0.Add(time.Second), "done", "", "line_count="+strconv.Itoa(len(rows)))
	journalEvent(deposits, "start", "alice", t0.Add(6*time.Second), "done", "", "force=false")
	if err := b.anchor(deposits, t0.Add(8*time.Second)); err != nil {
		return nil, nil, nil, nil, err
	}
	readings := &tree{name: "secret-2", stage: "secret", seq: 2}
	readings.link(deposits)
	seq, prev := uint64(0), ""
	event := func(d *dep, kind string, at time.Time) {
		seq++
		link, camp := "r"+randHex(11), "une-autre-campagne"
		if d != nil {
			link, camp = d.link, campaign
		}
		buf := []byte("msn-secret/journal:v1")
		buf = binary.BigEndian.AppendUint64(buf, seq)
		buf = binary.BigEndian.AppendUint64(buf, uint64(at.UnixNano()))
		for _, s := range []string{kind, link, camp, prev} {
			buf = binary.BigEndian.AppendUint32(buf, uint32(len(s)))
			buf = append(buf, s...)
		}
		sum := sha256.Sum256(buf)
		hash := hex.EncodeToString(sum[:])
		if d != nil {
			row := map[string]string{"kind": "reading", "campaign_id": campaign, "ms_id": d.ms, "link_id": d.link, "deposit_leaf": d.leaf,
				"event_kind": kind, "event_at": stamp(at), "journal_seq": strconv.FormatUint(seq, 10), "journal_event_hash": hash, "journal_key": keySHA,
				"journal_prev": prev, "journal_sig": hex.EncodeToString(ed25519.Sign(priv, sum[:]))}
			row["leaf"] = leafv.FromMap(leafv.SecretReading, leafv.SecretReadingFields, row)
			row["tree"], row["index"] = readings.name, strconv.Itoa(len(readings.leaves))
			readings.leaves = append(readings.leaves, row["leaf"])
			emit(row)
		}
		prev = hash
	}
	at := func(minutes int) time.Time {
		return t0.Add(time.Duration(minutes) * time.Minute).Truncate(time.Millisecond)
	}
	// The code of a link produced by the network: its verification
	// fingerprint is attested by the group, then deposited.
	produced := func(d *dep, minute int) {
		if !generated {
			return
		}
		event(d, "fingerprint", at(minute))
		fp := "$2b$10$" + randHex(26) + "." // the shape of a bcrypt fingerprint
		attested = append(attested, map[string]any{"line": len(attested) + 1, "link_id": d.link, "identity": identities[d.link], "fingerprint": fp,
			"attestation": b.GroupSign(identities[d.link], fp), "revoked": false})
	}
	event(&deps[0], "read", at(10))
	produced(&deps[0], 10)
	event(&deps[0], "dropped", at(10))
	event(nil, "read", at(11))
	if len(deps) > 1 {
		event(&deps[1], "read", at(11))
		produced(&deps[1], 11)
		event(&deps[1], "dropped", at(11))
		event(&deps[1], "refused_consumed", at(12))
	}
	journalEvent(readings, "status", "service", at(13), "done", "", "status=sent")
	if renewed != nil && len(deps) > 1 {
		// The second line asks for a new link: refused once, then done.
		journalEvent(readings, "secret_renew", "alice", at(18), "failed", "nouveau code absent", "line_no=2")
		of := deps[1]
		row := map[string]string{"kind": "deposit", "campaign_id": campaign, "ms_id": renewed["ms_id"], "recipient_email": renewed["recipient_email"],
			"link_id": "r" + randHex(11), "content": "code", "sealed_sha256": randHex(32), "sealed_size": "77",
			"exact_message_hash": randHex(32), "message_hash": renewed["message_hash"],
			"max_reads": "1", "expires_at": stamp(t0.Add(30 * 24 * time.Hour)), "deposited_at": stamp(at(19))}
		row["leaf"] = leafv.FromMap(leafv.SecretDeposit, leafv.SecretDepositFields, row)
		row["tree"], row["index"] = readings.name, strconv.Itoa(len(readings.leaves))
		readings.leaves = append(readings.leaves, row["leaf"])
		emit(row)
		order := map[string]string{"kind": "renewal", "campaign_id": campaign, "ms_id": of.ms, "recipient_email": renewed["recipient_email"], "renewal_no": "1",
			"former_ms_id": of.ms, "former_link_id": of.link, "new_ms_id": renewed["ms_id"], "new_link_id": row["link_id"], "new_deposit_leaf": row["leaf"],
			"requested_by": "alice", "requested_at": stamp(at(19)), "send_after": stamp(at(19)), "notice": "none"}
		order["leaf"] = leafv.FromMap(leafv.SecretRenewal, leafv.SecretRenewalFields, order)
		order["tree"], order["index"] = readings.name, strconv.Itoa(len(readings.leaves))
		readings.leaves = append(readings.leaves, order["leaf"])
		emit(order)
		journalEvent(readings, "secret_renew", "alice", at(19), "done", "", "line_no=2")
	}
	if err := b.anchor(readings, t0.Add(30*time.Minute)); err != nil {
		return nil, nil, nil, nil, err
	}
	meta := map[string]any{"file": "codes.csv", "deposit_prefix": leafv.SecretDeposit, "deposit_fields": leafv.SecretDepositFields,
		"reading_prefix": leafv.SecretReading, "reading_fields": leafv.SecretReadingFields, "journal_prefix": "msn-secret/journal:v1",
		"journal_public_key": hex.EncodeToString(pub), "journal_key": keySHA,
		"renewal_prefix": leafv.SecretRenewal, "renewal_fields": leafv.SecretRenewalFields,
		"campaign_journal_file": "journal-campagne.csv", "campaign_journal_prefix": leafv.CampaignEvent, "campaign_journal_fields": leafv.CampaignEventFields}
	if generated {
		meta["moa_group_key"] = groupKey
		if b.Attestations, err = json.MarshalIndent(map[string]any{"format": "mailstone-notify/fingerprint-attestations/v1", "campaign_id": campaign,
			"group_key": groupKey, "lines": attested}, "", " "); err != nil {
			return nil, nil, nil, nil, err
		}
	}
	jsonData, err = json.MarshalIndent(meta, "", "  ")
	return out.Bytes(), jsonData, journal.Bytes(), []*tree{deposits, readings}, err
}

// link puts the link leaf to prev at index 0.
func (t *tree) link(prev *tree) {
	t.prevTree, t.prevRoot, t.prevTSASHA = prev.name, prev.root, prev.tsaSHA
	t.leaves = []string{leafv.Hash(leafv.Link, []string{strconv.Itoa(prev.seq), prev.root, prev.tsaSHA})}
}

// anchor closes the tree: root, token, token file.
func (b *Bundle) anchor(t *tree, at time.Time) error {
	if t.root == "" {
		root, err := merklev.Root(t.leaves)
		if err != nil {
			return err
		}
		t.root = root
	}
	tok, serial, err := b.Authority.Token(t.root, at)
	if err != nil {
		return err
	}
	t.tsaFile, t.tsaSHA, t.tsaSerial, t.tsaTime, t.closedAt = "tsa/"+t.name+".tsr", sha(tok), serial, at.UTC().Format("2006-01-02T15:04:05.000Z"), stamp(at.Add(-time.Second))
	return write(b.Dir, t.tsaFile, tok)
}

func writeRecord(dir, name, kind, prefix string, fields []string, facts map[string]string, leaf string, t *tree) error {
	rec := map[string]any{"kind": kind, "prefix": prefix, "fields": fields, "facts": facts, "leaf_hash": leaf,
		"tree": map[string]any{"name": t.name, "root": t.root, "tsa_file": t.tsaFile, "tsa_provider": "Autorité de test", "tsa_serial": t.tsaSerial, "tsa_time": t.tsaTime,
			"stellar_network": "testnet", "stellar_tx": "", "stellar_ledger": 0, "stellar_time": "", "status": "anchored"}}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return write(dir, name, data)
}

// message composes the message of a line: the stored form (attachment
// bodies replaced by their marker) and the exact form (bodies encoded).
func message(campaign string, l Line, msgID string, at time.Time, pieces []msgv.Piece) (stored, exact []byte) {
	var h bytes.Buffer
	h.WriteString("From: Exemple <noreply@example.test>\r\n")
	h.WriteString("To: " + l.Recipient + "\r\n")
	h.WriteString("Subject: Avis de test\r\n")
	h.WriteString("Date: " + at.UTC().Format(time.RFC1123Z) + "\r\n")
	h.WriteString("Message-ID: <" + msgID + ">\r\n")
	h.WriteString("X-MailStone-Id: " + l.MsID + "\r\n")
	h.WriteString("X-MailStone-Campaign: " + campaign + "\r\n")
	h.WriteString("MIME-Version: 1.0\r\n")
	body := "Bonjour " + l.Name + ",\r\n\r\nCeci est un avis de test.\r\n"
	if len(pieces) == 0 {
		h.WriteString("Content-Type: text/plain; charset=utf-8\r\n\r\n" + body)
		return h.Bytes(), h.Bytes()
	}
	boundary := "msn-" + randHex(8)
	h.WriteString("Content-Type: multipart/mixed; boundary=\"" + boundary + "\"\r\n\r\n")
	h.WriteString("--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body + "\r\n")
	var s, e bytes.Buffer
	s.Write(h.Bytes())
	e.Write(h.Bytes())
	for _, p := range pieces {
		part := "--" + boundary + "\r\nContent-Type: text/plain; name=\"" + p.Name + "\"\r\nContent-Disposition: attachment; filename=\"" + p.Name + "\"\r\nContent-Transfer-Encoding: base64\r\n\r\n"
		s.WriteString(part)
		e.WriteString(part)
		s.WriteString(msgv.MarkerPrefix + p.SHA256 + " " + strconv.FormatInt(p.Size, 10) + "\r\n")
		data, _ := os.ReadFile(filepath.Join(pieceDir, p.SHA256))
		e.Write(msgv.Encode(data))
	}
	s.WriteString("--" + boundary + "--\r\n")
	e.WriteString("--" + boundary + "--\r\n")
	return s.Bytes(), e.Bytes()
}

// pieceDir is where message reads attachment bodies back (set by Build).
var pieceDir string

func reportPDF(campaign string, lines int) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddPage()
	pdf.SetFont("Helvetica", "B", 16)
	pdf.Cell(0, 10, "MailStone Notify - rapport de campagne (dossier de test)")
	pdf.Ln(12)
	pdf.SetFont("Helvetica", "", 11)
	pdf.Cell(0, 8, "Campagne "+campaign)
	pdf.Ln(8)
	pdf.Cell(0, 8, fmt.Sprintf("%d destinataires, adresses example.test, autorite d'horodatage de test.", lines))
	pdf.Ln(8)
	pdf.Cell(0, 8, "Ce rapport n'est pas cachete : il sert aux tests du verificateur.")
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
