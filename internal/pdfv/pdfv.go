// Package pdfv writes the two documents msn-verify leaves behind: the
// procès-verbal of a whole-bundle verification, and the proof document of
// one line. Both record where, when, by whom and on which exact files
// (SHA-256) the tool ran, so that an execution can be kept as evidence.
package pdfv

import (
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"github.com/mailstone/mailstone-notify-verify/internal/merklev"
)

// Execution describes one run of the tool.
type Execution struct {
	Tool, Version, Host, User, Dir, Command string
	Archive                                 string // SHA-256 of the zip archive, when the deliverable was read in place from one
	Exe                                     string // SHA-256 of the executable that ran, to compare with the published sums
	Started, Finished                       time.Time
	Stellar                                 bool
	Horizon                                 string
}

// FileRow is a verified file and its hash.
type FileRow struct {
	Name   string
	Size   int64
	SHA256 string
}

// TreeRow is the outcome of one tree.
type TreeRow struct {
	Name                            string
	Leaves                          int
	Root                            string
	RootOK                          bool
	TSAProvider, TSASerial, TSATime string
	TokenNote                       string
	TokenOK                         bool
	TokenAnchor                     string // trust anchor the chain was verified up to
	StellarTx                       string
	StellarLedger                   int64
	StellarNote                     string
}

// SealRow describes the electronic seal of the report.
type SealRow struct {
	Present    bool
	OK         bool
	Signer     string // subject of the seal certificate
	Issuer     string
	SignedAt   string // from the embedded timestamp token
	Note       string
	FilesNamed int // files named under the seal and compared to the bundle
}

// BundleDoc is the content of the procès-verbal of a bundle verification.
type BundleDoc struct {
	Campaign                   string
	Seal                       SealRow
	Exec                       Execution
	Lines, LinesOK, LinesKO    int
	Trees, TreesOK, TreesKO    int
	Tokens, TokensOK, TokensKO int
	// Tokens whose signer is not under a trusted timestamping authority, and those signers.
	TokensUntrusted           int
	UntrustedSigners          []string
	Stellar, StellarOK        int
	ClosingChecked, ClosingOK bool
	// Messages: the lines that carry a message, when the messages archive
	// was at hand (MessagesChecked); Received: the files of recu/.
	MessagesChecked bool
	// SMS: the campaign was sent by SMS; Texts counts the lines that carry a
	// text, TextsOK those whose text is the one their emission leaf seals.
	SMS            bool
	Texts, TextsOK int
	// OptOuts: what was found of the opposition list of the carrier (nil:
	// nothing tells of one).
	OptOuts                                          *OptOuts
	Messages, MessagesOK, MessagesKO, MessagesAbsent int
	ReceivedChecked, ReceivedOK                      bool
	// OriginalSHA256: the fingerprint of the customer's original file, when
	// the opening leaf seals one (stated, to be compared by the reader).
	OriginalSHA256 string
	// Result: resultat.csv compared with the proven facts; Corrections:
	// lines whose outcome a later sealed event corrected; TokenOrderOK: the
	// tokens follow the order of the trees.
	ResultChecked, ResultOK bool
	ResultRows, Corrections int
	TokenOrderOK            bool
	// Codes: the deposits and reading events of a campaign of confidential
	// codes (CodesChecked), and the key that signs the reading journal.
	CodesChecked, CodesOK                                      bool
	CodeDeposits, CodeDepositsOK, CodeReadings, CodeReadingsOK int
	CodeLinksRead                                              int
	// By recipient: those who have a link, those who read it, those whose
	// link was renewed; the attempts refused and the links revoked.
	CodeRecipients, CodeRecipientsRead, CodeRecipientsRenewed int
	CodeRefused, CodeRevoked                                  int
	// Confirmation by SMS: the codes asked for, those handed to the carrier,
	// those typed and recognised, those refused, those that could not be sent.
	SMSRequested, SMSSent, SMSConfirmed, SMSRefused, SMSFailed int
	// Renewed links: the orders of renewal and the messages that carry the
	// new links; then the events of the journal of the campaign.
	CodeRenewals, CodeRenewalsOK, CodeRenewalLines, CodeRenewalLinesOK int
	CampaignEvents, CampaignEventsOK                                   int
	CodeJournalKey                                                     string
	// Codes produced by MOA Network: their links, the verification
	// fingerprints deposited, the key of the group (SHA-256), and the
	// attestations of the group when files of attestations were given.
	CodeGenerated, CodeFingerprints                   int
	CodeGroupKey                                      string
	CodeGroupKnown, CodeGroupAdded                    bool
	CodeGroupName                                     string
	AttestationsChecked                               bool
	Attestations, AttestationsOK, AttestationsMissing int
	// AttestationSources: the files the issuer gave, named SHA256 included.
	AttestationSources []FileRow
	Problems           []string
	TreeRows           []TreeRow
	Files              []FileRow
	OK                 bool
}

// Leaf is one verified leaf of a line.
type Leaf struct {
	Title string
	// Kind names the fact: emission, delivery, correction, then for a
	// confidential link secret_deposit, secret_reading, secret_renewal,
	// renewal_emission and renewal_delivery (the message of a renewed link).
	Kind string
	// Renewed: the fact is about a link that replaced the one of the line.
	Renewed bool
	// Journal, of a reading: what the check of the event of the reading
	// journal behind the leaf found, and whether it holds.
	Journal   string
	JournalOK bool
	Fields    []string
	Facts     map[string]string
	Hash      string
	HashOK    bool // the leaf recomputed from the facts equals Hash
	Tree      string
	Index     int
	LeafCount int
	Root      string
	Path      []merklev.Sibling
	// Nodes are the hashes met from the leaf to the root (the leaf first,
	// the root last): with Path, enough to redo or draw every step.
	Nodes     []string
	PathOK    bool
	TSATime   string
	TSASign   string
	TSASerial string
	TSAOK     bool
	Stellar   string
	Ledger    int64
	StellarOK string
}

// PieceRow is one file carried by the message of a line: attached, or
// displayed in the body (Inline).
type PieceRow struct {
	Name   string
	Size   int64
	SHA256 string
	Inline bool
}

// MessageDoc is what was found about the message of a line.
type MessageDoc struct {
	Provided bool // the messages archive was at hand
	Composed bool // the line carries a message_hash (a message was composed)
	// MsID is set for the message of a renewed link, which is not the one of the line.
	MsID     string
	Source   string // the delivered file the message was rebuilt from
	Written  string // where the exact message was written
	Size     int
	SHA256   string // of the rebuilt message
	Expected string // message_hash of the proof file
	OK       bool
	To       string
	Pieces   []PieceRow
	Problems []string
}

// LinkEvent is one fact about the confidential link of a line, in clear.
type LinkEvent struct {
	At      string // RFC 3339, as the leaf has it
	Kind    string // deposit, renewal, renewal_emission, renewal_delivery, or the nature of the journal event
	Label   string
	Renewed bool // about a link that replaced the one of the line
	OK      bool // its leaf, tree, token and journal event hold
}

// LinkDoc is the account of the confidential link of a line: what was
// deposited for it, whether its content was handed over, what was refused.
type LinkDoc struct {
	Content                string // code, document, both, generated
	MaxReads               int
	ExpiresAt, DepositedAt string
	// Reads counts the handovers of the content, FirstRead dates the first.
	Reads     int
	FirstRead string
	// Refused counts the attempts the reading service turned down.
	Refused int
	// Revoked: the issuer revoked the link without renewing it.
	Revoked    bool
	Renewals   int
	JournalKey string // SHA-256 of the key that signs the reading journal
	// Messages are the messages that carried a renewed link, rebuilt and
	// compared with their line like the message of the line itself.
	Messages []MessageDoc
	Events   []LinkEvent
	OK       bool
}

// SMSDoc is what was found about the text of a line sent by SMS.
type SMSDoc struct {
	Composed  bool // false: the line was set aside before sending
	Recipient string
	Sender    string
	Text      string
	SHA256    string // of the text
	Expected  string // text_hash of the emission leaf
	Segments  int    // recounted
	Stated    string // segments of the emission leaf
	OK        bool
	Problems  []string
}

// LineDoc is the content of the proof document of one line.
type LineDoc struct {
	MsID, Campaign string
	Exec           Execution
	Message        MessageDoc
	// SMS is set for a line of a campaign sent by SMS, which has no message
	// file: Message is then empty.
	SMS *SMSDoc
	// Link is set for a line of a campaign of confidential codes.
	Link    *LinkDoc
	Leaves  []Leaf
	Verdict string
	OK      bool
	Files   []FileRow
}

var (
	navy   = [3]int{48, 65, 101}
	ink    = [3]int{31, 41, 55}
	muted  = [3]int{107, 114, 128}
	line   = [3]int{229, 231, 235}
	fill   = [3]int{243, 244, 246}
	okInk  = [3]int{22, 101, 52}
	okFill = [3]int{220, 245, 230}
	koInk  = [3]int{153, 27, 27}
	koFill = [3]int{253, 226, 225}
)

type doc struct {
	pdf *fpdf.Fpdf
	tr  func(string) string
}

func newDoc(title string) *doc {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetTitle(title, true)
	pdf.SetMargins(18, 16, 18)
	pdf.SetAutoPageBreak(true, 16)
	d := &doc{pdf: pdf, tr: pdf.UnicodeTranslatorFromDescriptor("")}
	pdf.SetFooterFunc(func() {
		pdf.SetY(-11)
		d.font("", 7, muted)
		pdf.CellFormat(87, 5, d.tr(title), "", 0, "L", false, 0, "")
		pdf.CellFormat(87, 5, d.tr(fmt.Sprintf("page %d", pdf.PageNo())), "", 0, "R", false, 0, "")
	})
	pdf.AddPage()
	return d
}

// WriteBundle renders the procès-verbal.
func WriteBundle(path string, b BundleDoc) error {
	d := newDoc("msn-verify · procès-verbal de vérification · " + short(b.Campaign, 8))
	pdf := d.pdf
	d.font("B", 16, navy)
	pdf.CellFormat(0, 9, d.tr("Procès-verbal de vérification d'un relevé de preuve"), "", 1, "L", false, 0, "")
	d.font("", 9, muted)
	pdf.MultiCell(0, 4.6, d.tr(fmt.Sprintf("Campagne %s · %s %s · %s", b.Campaign, b.Exec.Tool, b.Exec.Version, b.Exec.Finished.Format("02/01/2006 15:04:05 MST"))), "", "L", false)
	pdf.Ln(2)
	if b.OK {
		stellar := ""
		// An archive may carry no Stellar anchor at all: saying "0 confirmed"
		// would read as a failure.
		if b.Exec.Stellar && b.Stellar > 0 {
			stellar = ", " + q(b.StellarOK, "transaction Stellar confirmée", "transactions Stellar confirmées")
		} else if b.Exec.Stellar {
			stellar = ", aucun ancrage Stellar dans cette archive"
		}
		messages := ""
		if b.MessagesChecked {
			messages = q(b.MessagesOK, "message reconstitué", "messages reconstitués") + ", "
		}
		if b.SMS {
			messages = q(b.TextsOK, "texte de SMS vérifié", "textes de SMS vérifiés") + ", "
		}
		d.band(true, "CONFORME : "+messages+q(b.LinesOK, "ligne", "lignes")+", "+q(b.TreesOK, "arbre", "arbres")+", "+q(b.TokensOK, "jeton d'horodatage", "jetons d'horodatage")+stellar)
	} else {
		messages := q(b.MessagesKO+b.MessagesAbsent, "message en échec ou absent", "messages en échec ou absents")
		if b.SMS {
			messages = q(b.Texts-b.TextsOK, "texte de SMS en échec", "textes de SMS en échec")
		}
		d.band(false, "NON CONFORME : "+q(b.LinesKO, "ligne", "lignes")+" en échec, "+messages+", "+
			q(b.TreesKO, "arbre", "arbres")+" en échec, "+q(b.TokensKO, "jeton", "jetons")+" en échec, "+q(len(b.Problems), "anomalie listée", "anomalies listées"))
	}

	d.h2("Exécution")
	d.execution(b.Exec)

	d.h2("Résultats")
	d.checksHead()
	num := func(total, ok int) [3]string { return [3]string{n(total), n(ok), n(total - ok)} }
	word := func(ok bool, good string) [3]string {
		if ok {
			return [3]string{"", good, ""}
		}
		return [3]string{"", "EN ÉCHEC", ""}
	}
	state := func(ok bool) int {
		if ok {
			return checkOK
		}
		return checkKO
	}

	d.group("Messages et destinataires")
	if b.SMS {
		d.check(state(b.Texts == b.TextsOK), "Textes des SMS", "empreinte du texte = text_hash, segments recomptés, émetteur", nil, num(b.Texts, b.TextsOK))
		if o := b.OptOuts; o != nil {
			ok := o.Lines
			if !o.OK {
				ok = 0
			}
			var more []detail
			method := "lignes écartées avant l'envoi, recoupées entre le journal de campagne, preuve.csv et oppositions.csv"
			switch {
			case !o.Event:
				method = "lignes écartées avant l'envoi, prouvées par leurs feuilles ; le journal de cette campagne ne nomme pas la liste lue"
			case !o.Listed:
				more = []detail{{text: "Le prestataire SMS " + o.Carrier + " ne tient pas de liste d'opposition (journal de campagne)."}}
			default:
				more = []detail{{text: "Liste du prestataire SMS " + o.Carrier + " lue le " + o.ReadAt + " : " + q(o.Numbers, "numéro", "numéros") + "."},
					{text: "SHA-256 de la liste : " + o.ListSHA256, mono: true}}
			}
			d.check(state(o.OK), "Liste d'opposition", method, more, num(o.Lines, ok))
		}
	} else if b.MessagesChecked {
		d.check(state(b.MessagesKO+b.MessagesAbsent == 0), "Messages", "reconstitués octet pour octet, empreinte = message_hash, destinataire, pièces", nil,
			[3]string{n(b.Messages), n(b.MessagesOK), n(b.MessagesKO + b.MessagesAbsent)})
	} else {
		d.check(checkNone, "Messages", "", []detail{{text: "Archive des messages non fournie : contrôle non fait."}}, [3]string{})
	}
	if b.ReceivedChecked {
		what := "recu/ et pieces.csv contre la feuille d'ouverture"
		if b.SMS {
			what = "liste et texte de recu/ contre la feuille d'ouverture"
		}
		d.check(state(b.ReceivedOK), "Fichiers reçus du client", what, nil, word(b.ReceivedOK, "vérifiés"))
	}
	if b.OriginalSHA256 != "" {
		d.check(checkInfo, "Fichier d'origine du client", "empreinte scellée à l'ouverture, à comparer avec celle du fichier d'origine", []detail{{text: b.OriginalSHA256, mono: true}}, [3]string{"", "relevée", ""})
	}
	var corrections []detail
	if b.Corrections > 0 {
		corrections = []detail{{text: "Dont " + q(b.Corrections, "ligne corrigée", "lignes corrigées") + " par un événement postérieur, scellé à son tour."}}
	}
	leaves := "feuilles d'émission et d'acheminement recalculées, place dans l'arbre"
	if b.SMS {
		leaves = "feuilles d'émission et de remise recalculées, place dans l'arbre"
	}
	d.check(state(b.LinesKO == 0), "Faits de chaque destinataire", leaves, corrections, [3]string{n(b.Lines), n(b.LinesOK), n(b.LinesKO)})
	if b.ResultChecked {
		d.check(state(b.ResultOK), "Fichier de résultat", "statut et date de chaque ligne conformes aux faits prouvés, lignes annoncées au complet", nil,
			[3]string{n(b.ResultRows), word(b.ResultOK, "conforme")[1], ""})
	}

	if b.CodesChecked {
		d.group("Codes confidentiels")
		d.check(state(b.CodeDeposits == b.CodeDepositsOK), "Dépôts des liens", "feuilles recalculées, message de la ligne", nil, num(b.CodeDeposits, b.CodeDepositsOK))
		d.check(state(b.CodeReadings == b.CodeReadingsOK && b.CodesOK), "Événements de lecture", "feuilles recalculées, événements signés par le service de lecture",
			[]detail{{text: q(b.CodeLinksRead, "lien lu", "liens lus") + "."}}, num(b.CodeReadings, b.CodeReadingsOK))
		d.check(checkInfo, "Lecture par destinataire", "", []detail{
			{text: q(b.CodeRecipientsRead, "a lu son lien", "ont lu leur lien") + ", " + q(b.CodeRecipients-b.CodeRecipientsRead, "ne l'a pas lu", "ne l'ont pas lu") + "."},
			{text: q(b.CodeRefused, "tentative refusée", "tentatives refusées") + " · " + q(b.CodeRevoked, "lien révoqué", "liens révoqués") + " par l'émetteur · " + q(b.CodeRecipientsRenewed, "destinataire", "destinataires") + " au lien renouvelé."},
		}, [3]string{n(b.CodeRecipients), "", ""})
		if b.SMSRequested+b.SMSSent+b.SMSConfirmed+b.SMSRefused+b.SMSFailed > 0 {
			d.check(checkInfo, "Confirmation par SMS", "", []detail{
				{text: q(b.SMSRequested, "code de confirmation demandé", "codes de confirmation demandés") + ", " + q(b.SMSSent, "remis", "remis") + " à l'opérateur de SMS, " + q(b.SMSConfirmed, "saisi et reconnu", "saisis et reconnus") + "."},
				{text: q(b.SMSRefused, "saisie refusée", "saisies refusées") + " (code incorrect, expiré ou épuisé) · " + q(b.SMSFailed, "envoi échoué", "envois échoués") + "."},
			}, [3]string{n(b.SMSRequested), "", ""})
		}
		if b.CodeRenewals > 0 {
			d.check(state(b.CodeRenewals == b.CodeRenewalsOK), "Liens renouvelés, ordres", "feuilles recalculées, ancien lien et dépôt du nouveau", nil, num(b.CodeRenewals, b.CodeRenewalsOK))
			d.check(state(b.CodeRenewalLines == b.CodeRenewalLinesOK), "Liens renouvelés, messages", "feuilles recalculées", nil, num(b.CodeRenewalLines, b.CodeRenewalLinesOK))
		}
	}

	if b.CodesChecked && b.CodeGroupKey != "" {
		d.group("MOA Network")
		st, said, text := checkOK, "reconnue", "Clé de MOA Network ("+b.CodeGroupName+"), intégrée à l'outil."
		switch {
		case !b.CodeGroupKnown:
			st, said, text = checkKO, "NON RECONNUE", "Clé ni intégrée à l'outil ni ajoutée par l'opérateur : rien ne montre que MOA Network a créé ces codes."
		case b.CodeGroupAdded:
			st, said, text = checkNone, "ajoutée", "Clé ajoutée par l'opérateur ("+b.CodeGroupName+"), non intégrée à l'outil : à réserver à un groupe d'essai."
		}
		d.check(st, "Groupe qui a créé les codes", "clé du groupe inscrite dans l'archive", []detail{{text: text}, {text: "SHA-256 de la clé : " + b.CodeGroupKey, mono: true}}, [3]string{"", said, ""})
		if b.AttestationsChecked {
			var more []detail
			if b.AttestationsMissing > 0 {
				more = append(more, detail{text: q(b.AttestationsMissing, "empreinte déposée ne figure pas", "empreintes déposées ne figurent pas") + " dans les fichiers fournis."})
			} else {
				more = append(more, detail{text: "Toutes les empreintes déposées sont couvertes."})
			}
			for _, f := range b.AttestationSources {
				more = append(more, detail{text: "Fichier fourni par l'émetteur : " + f.Name}, detail{text: "SHA-256 : " + f.SHA256, mono: true})
			}
			d.check(state(b.Attestations == b.AttestationsOK), "Empreintes reçues par l'émetteur", "signature du groupe sur chaque empreinte, pour l'identité inscrite au dépôt du lien", more, num(b.Attestations, b.AttestationsOK))
		}
	}

	d.group("Scellement et horodatage")
	if b.CampaignEvents > 0 {
		d.check(state(b.CampaignEvents == b.CampaignEventsOK), "Journal de campagne", "feuilles recalculées, événements chaînés", nil, num(b.CampaignEvents, b.CampaignEventsOK))
	}
	d.check(state(b.TreesKO == 0), "Arbres de preuve", "racines reconstruites, chaînage de l'un à l'autre", nil, [3]string{n(b.Trees), n(b.TreesOK), n(b.TreesKO)})
	var untrusted []detail
	if b.TokensUntrusted > 0 {
		untrusted = []detail{{text: q(b.TokensUntrusted, "jeton signé", "jetons signés") + " par une autorité que l'outil ne reconnaît pas : " + strings.Join(b.UntrustedSigners, ", ") + "."}}
	}
	d.check(state(b.TokensKO == 0), "Jetons d'horodatage", "RFC 3161 : signature, racine couverte, autorité reconnue", untrusted, [3]string{n(b.Tokens), n(b.TokensOK), n(b.TokensKO)})
	if b.Tokens > 0 {
		d.check(state(b.TokenOrderOK), "Ordre des horodatages", "ouverture, arbres par séquence, clôture", nil, word(b.TokenOrderOK, "vérifié"))
	}
	if b.ClosingChecked {
		d.check(state(b.ClosingOK), "Ouverture et clôture", "feuilles, empreintes des fichiers livrés", nil, word(b.ClosingOK, "vérifiées"))
	}
	switch {
	case b.Exec.Stellar && b.Stellar == 0:
		d.check(checkNone, "Ancrage Stellar", "", []detail{{text: "L'archive ne porte aucune transaction : ancrage Stellar non activé pour cette campagne."}}, [3]string{})
	case b.Exec.Stellar:
		d.check(state(b.Stellar == b.StellarOK), "Ancrage Stellar", "transactions : existence, succès, mémo = racine", nil, num(b.Stellar, b.StellarOK))
	default:
		d.check(checkNone, "Ancrage Stellar", "", []detail{{text: "Transactions non interrogées."}}, [3]string{})
	}
	if b.Seal.Present {
		d.check(state(b.Seal.OK), "Cachet électronique du rapport", "signature, horodatage, fichiers nommés sous le cachet", nil, [3]string{n(b.Seal.FilesNamed), word(b.Seal.OK, "valide")[1], ""})
	} else {
		d.check(checkNone, "Cachet électronique du rapport", "", []detail{{text: "Le rapport ne porte pas de cachet électronique."}}, [3]string{})
	}
	pdf.Ln(3)

	if b.Seal.Present {
		d.h2("Cachet du rapport")
		d.kv("Cachet", b.Seal.Signer)
		d.kv("Émetteur du certificat", b.Seal.Issuer)
		d.kv("Horodaté le (jeton incorporé, UTC)", b.Seal.SignedAt)
		d.kv("Constat", b.Seal.Note)
		d.kv("Limite", "le certificat de cachet n'est pas vérifié jusqu'à une autorité par cet outil ; le rapport est en outre lié, par son empreinte, à la feuille de clôture horodatée et ancrée")
		pdf.Ln(3)
	}

	if len(b.Problems) > 0 {
		d.h2("Anomalies")
		d.font("", 8.5, koInk)
		for _, p := range b.Problems {
			pdf.MultiCell(0, 4.5, d.tr("• "+p), "", "L", false)
		}
		pdf.Ln(3)
	}

	if len(b.TreeRows) > 0 {
		d.h2("Arbres")
		w := []float64{22, 14, 30, 54, 54}
		headers := []string{"Arbre", "Feuilles", "Racine", "Horodatage UTC · autorité · n°", "Transaction Stellar · ledger · état"}
		d.head(w, headers)
		for _, t := range b.TreeRows {
			d.treeRow(w, headers, t)
		}
		if anchors := tokenAnchors(b.TreeRows); len(anchors) > 0 {
			pdf.Ln(1)
			d.font("I", 8, muted)
			pdf.MultiCell(0, 4.5, d.tr("Autorité d'horodatage : la chaîne de certification de chaque jeton a été vérifiée jusqu'à "+strings.Join(anchors, ", ")+" (ancre de confiance embarquée dans l'outil, issue de la liste de confiance européenne eIDAS)."), "", "L", false)
		}
		pdf.Ln(3)
	}

	d.files(b.Files, "Fichiers vérifiés (empreintes SHA-256)")
	d.note("Ce procès-verbal est écrit par msn-verify à la fin de son exécution. Il ne porte aucun cachet : il atteste de ce que l'outil a constaté, à l'instant indiqué, sur les fichiers dont les empreintes figurent ci-dessus. " +
		"À conserver avec l'archive vérifiée. Tout tiers peut refaire la même vérification avec le même outil ou à la main (voir GUIDE-TECHNIQUE.md dans l'archive de preuve).")
	return pdf.OutputFileAndClose(path)
}

// WriteLine renders the proof document of one line.
func WriteLine(path string, l LineDoc) error {
	title := "Preuve d'envoi et d'acheminement"
	if l.SMS != nil {
		title = "Preuve d'envoi et de remise d'un SMS"
	} else if l.Link != nil {
		title = "Preuve d'envoi, d'acheminement et de lecture"
	}
	d := newDoc("msn-verify · " + strings.ToLower(title[:1]) + title[1:] + " · " + l.MsID)
	pdf := d.pdf
	d.font("B", 16, navy)
	pdf.CellFormat(0, 9, d.tr(title), "", 1, "L", false, 0, "")
	d.font("", 9, muted)
	pdf.MultiCell(0, 4.6, d.tr(fmt.Sprintf("Ligne %s · campagne %s · %s %s · %s", l.MsID, l.Campaign, l.Exec.Tool, l.Exec.Version, l.Exec.Finished.Format("02/01/2006 15:04:05 MST"))), "", "L", false)
	pdf.Ln(2)
	d.band(l.OK, l.Verdict)

	d.h2("Exécution")
	d.execution(l.Exec)

	if l.SMS != nil {
		d.h2("Texte du SMS")
		d.sms(*l.SMS)
	} else {
		d.h2("Message")
		d.message(l.Message)
	}
	if l.Link != nil {
		for _, m := range l.Link.Messages {
			d.h2("Message du nouveau lien · " + m.MsID)
			d.message(m)
		}
	}
	d.link(l.Link)

	for _, lf := range l.Leaves {
		d.h2(lf.Title)
		for _, f := range lf.Fields {
			d.kv(f, lf.Facts[f])
		}
		d.kv("feuille (SHA-256)", lf.Hash)
		d.kv("arbre · index", fmt.Sprintf("%s · %d", lf.Tree, lf.Index))
		for i, s := range lf.Path {
			d.kv(fmt.Sprintf("chemin %d (%s)", i+1, s.Position), s.Hash)
		}
		d.kv("racine", lf.Root)
		d.kv("chemin recalculé", yesno(lf.PathOK))
		d.kv("horodatage", fmt.Sprintf("%s · série %s · %s", lf.TSATime, lf.TSASerial, lf.TSASign))
		d.kv("jeton couvre la racine", yesno(lf.TSAOK))
		if lf.Journal != "" {
			d.kv("journal des lectures", lf.Journal)
			d.kv("événement du journal vérifié", yesno(lf.JournalOK))
		}
		if lf.Stellar != "" {
			d.kv("transaction Stellar", fmt.Sprintf("%s · ledger %d · %s", lf.Stellar, lf.Ledger, lf.StellarOK))
		}
		pdf.Ln(2)
	}
	return d.closeLine(path, l)
}

// message writes what the rebuilding of a message found.
func (d *doc) message(m MessageDoc) {
	pdf := d.pdf
	switch {
	case !m.Composed:
		d.kv("message", "aucun : la ligne a été écartée avant l'envoi, rien n'a été composé")
	case !m.Provided:
		d.kv("message", "non fourni à l'outil (archive des messages absente du dossier)")
		d.kv("message_hash", m.Expected+" (pris tel qu'inscrit dans preuve.csv)")
	default:
		d.kv("reconstitué depuis", m.Source)
		if m.Written != "" {
			d.kv("message exact écrit dans", m.Written)
		}
		d.kv("taille", fmt.Sprintf("%s octets", n(m.Size)))
		d.kv("SHA-256 du message", m.SHA256)
		d.kv("message_hash (preuve.csv)", m.Expected)
		d.kv("empreinte identique", yesno(m.SHA256 == m.Expected))
		d.kv("destinataire (To)", m.To)
		for i, p := range m.Pieces {
			kind := "pièce jointe"
			if p.Inline {
				kind = "image intégrée"
			}
			d.kv(fmt.Sprintf("%s %d", kind, i+1), fmt.Sprintf("%s · %s octets · %s", p.Name, n64(p.Size), p.SHA256))
		}
		d.kv("message conforme à la ligne", yesno(m.OK))
		for _, p := range m.Problems {
			d.kv("écart", p)
		}
	}
	pdf.Ln(2)
}

// sms writes what the verification of the text of an SMS found.
func (d *doc) sms(m SMSDoc) {
	d.kv("destinataire", m.Recipient)
	d.kv("émetteur affiché", m.Sender)
	if !m.Composed {
		d.kv("texte", "aucun : la ligne a été écartée avant l'envoi, rien n'a été remis au prestataire SMS")
		d.pdf.Ln(2)
		return
	}
	d.kv("texte remis au prestataire SMS", m.Text)
	d.kv("SHA-256 du texte", m.SHA256)
	d.kv("text_hash (feuille d'émission)", m.Expected)
	d.kv("empreinte identique", yesno(m.SHA256 == m.Expected))
	d.kv("segments recomptés · scellés", fmt.Sprintf("%d · %s", m.Segments, m.Stated))
	d.kv("texte conforme à la ligne", yesno(m.OK))
	for _, p := range m.Problems {
		d.kv("écart", p)
	}
	d.pdf.Ln(2)
}

// closeLine ends the proof document of a line: the files used, the notes.
func (d *doc) closeLine(path string, l LineDoc) error {
	pdf := d.pdf
	d.files(l.Files, "Fichiers utilisés (empreintes SHA-256)")
	if l.Link != nil {
		d.note("Le lien confidentiel : le contenu est déposé scellé au service de lecture, qui tient un journal signé de ce qui arrive à chaque lien. " +
			"Chaque dépôt et chaque événement de ce journal est une feuille, recalculée ici et retrouvée dans son arbre horodaté ; l'empreinte de l'événement est recalculée " +
			"et sa signature Ed25519 vérifiée avec la clé publiée dans codes.json. Une lecture est la remise du contenu à la personne qui a ouvert le lien : " +
			"la preuve porte sur cette remise et sur son instant, pas sur l'identité de la personne.")
	}
	about := "Le message est reconstitué depuis l'archive des messages ; son SHA-256 est le champ message_hash de la feuille d'émission. "
	if l.SMS != nil {
		about = "Le texte du SMS est celui de preuve.csv, tel qu'il a été remis au prestataire SMS ; son SHA-256 est le champ text_hash de la feuille d'émission, " +
			"et ses segments sont recomptés dans l'alphabet GSM 03.38. « Remis » rapporte ce que l'opérateur du destinataire a déclaré ; la preuve ne dit rien de la lecture du SMS. "
	}
	d.note(about +
		"Chaque feuille est le SHA-256 de son préfixe et de ses champs séparés par un saut de ligne ; la racine se reconstruit par SHA-256(gauche || droite) " +
		"le long du chemin ; le jeton RFC 3161 horodate la racine ; la transaction Stellar la porte en mémo. Tout se recalcule sans dépendre de l'émetteur de la campagne ni de son opérateur. " +
		"Ce document est écrit par msn-verify à la fin de son exécution et ne porte aucun cachet.")
	return pdf.OutputFileAndClose(path)
}

// link writes the account of the confidential link of a line: what was
// deposited, whether it was read, then every fact in the order of time.
func (d *doc) link(l *LinkDoc) {
	if l == nil {
		return
	}
	d.h2("Lien confidentiel : dépôt, lecture et tentatives")
	contents := map[string]string{"code": "un code", "document": "un document", "both": "un code et un document",
		"generated": "un code créé par le réseau à l'ouverture du lien"}
	what := contents[l.Content]
	if what == "" {
		what = l.Content
	}
	d.kv("contenu du lien", what)
	d.kv("déposé le", utc(l.DepositedAt))
	d.kv("valable jusqu'au", utc(l.ExpiresAt))
	d.kv("lectures autorisées", n(l.MaxReads))
	if l.Reads > 0 {
		times := "une remise inscrite au journal"
		if l.Reads > 1 {
			times = n(l.Reads) + " remises inscrites au journal, la première à cette date"
		}
		d.kv("lecture", fmt.Sprintf("OUI : contenu remis au destinataire le %s UTC (%s)", utc(l.FirstRead), times))
	} else {
		d.kv("lecture", "NON : aucune remise du contenu n'est inscrite au journal des lectures")
	}
	d.kv("tentatives refusées", n(l.Refused))
	d.kv("renouvellements du lien", n(l.Renewals))
	if l.Revoked {
		d.kv("révocation", "le lien a été révoqué par l'émetteur")
	}
	d.kv("clé du journal (SHA-256)", l.JournalKey)
	d.kv("faits du lien vérifiés", yesno(l.OK))
	d.pdf.Ln(1)
	w := []float64{120, 40, 20}
	d.head(w, []string{"Fait, dans l'ordre du temps", "Date (UTC)", "Vérifié"})
	for _, e := range l.Events {
		label := e.Label
		if e.Renewed {
			label += " (lien renouvelé)"
		}
		d.row(w, []string{label, utc(e.At), yesno(e.OK)}, !e.OK)
	}
	d.pdf.Ln(2)
}

// utc writes a date of a leaf for a reader, in UTC as the leaf has it.
func utc(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return t.UTC().Format("02/01/2006 15:04:05")
}

// ---------------------------------------------------------------- helpers

func (d *doc) execution(e Execution) {
	d.kv("début", e.Started.Format("02/01/2006 15:04:05 MST")+" ("+e.Started.UTC().Format("2006-01-02T15:04:05Z")+")")
	d.kv("fin", e.Finished.Format("02/01/2006 15:04:05 MST")+fmt.Sprintf(" · durée %s", e.Finished.Sub(e.Started).Round(time.Millisecond)))
	d.kv("outil", e.Tool+" "+e.Version)
	if e.Exe != "" {
		d.kv("exécutable (SHA-256)", e.Exe)
	}
	d.kv("machine · utilisateur", e.Host+" · "+e.User)
	if e.Archive != "" {
		d.kv("archive vérifiée", e.Dir)
		d.kv("empreinte de l'archive (SHA-256)", e.Archive)
	} else {
		d.kv("dossier vérifié", e.Dir)
	}
	d.kv("commande", e.Command)
	if e.Stellar {
		d.kv("Stellar", "interrogé via "+e.Horizon)
	} else {
		d.kv("Stellar", "non interrogé (option --stellar absente)")
	}
	d.pdf.Ln(3)
}

func (d *doc) files(files []FileRow, title string) {
	if len(files) == 0 {
		return
	}
	d.h2(title)
	w := []float64{52, 18, 104}
	d.head(w, []string{"Fichier", "Octets", "SHA-256"})
	for i, f := range files {
		d.font("", 8, ink)
		d.pdf.SetFillColor(fill[0], fill[1], fill[2])
		d.pdf.CellFormat(w[0], 5, d.tr(short(f.Name, 34)), "", 0, "L", i%2 == 1, 0, "")
		d.pdf.CellFormat(w[1], 5, d.tr(n64(f.Size)), "", 0, "R", i%2 == 1, 0, "")
		d.pdf.SetFont("Courier", "", 7)
		d.pdf.CellFormat(w[2], 5, "  "+f.SHA256, "", 1, "L", i%2 == 1, 0, "")
	}
	d.pdf.Ln(3)
}

func (d *doc) band(ok bool, text string) {
	if ok {
		d.pdf.SetFillColor(okFill[0], okFill[1], okFill[2])
		d.font("B", 10, okInk)
	} else {
		d.pdf.SetFillColor(koFill[0], koFill[1], koFill[2])
		d.font("B", 10, koInk)
	}
	d.pdf.MultiCell(0, 6, d.tr("  "+text), "", "L", true)
	d.pdf.Ln(3)
}

// h2 opens a section; a heading never stands alone at the foot of a page.
func (d *doc) h2(s string) {
	if _, ph := d.pdf.GetPageSize(); d.pdf.GetY()+24 > ph-16 {
		d.pdf.AddPage()
	}
	d.font("B", 8.5, navy)
	d.pdf.CellFormat(0, 5, d.tr(strings.ToUpper(s)), "", 1, "L", false, 0, "")
	d.pdf.Ln(1)
}

func (d *doc) kv(k, v string) {
	d.font("", 8, muted)
	d.pdf.CellFormat(45, 4.5, d.tr(k), "", 0, "L", false, 0, "")
	d.pdf.SetFont("Courier", "", 8)
	d.pdf.SetTextColor(ink[0], ink[1], ink[2])
	d.pdf.MultiCell(0, 4.5, d.tr(v), "", "L", false)
}

func (d *doc) head(w []float64, cells []string) {
	d.font("B", 7.5, muted)
	d.pdf.SetDrawColor(line[0], line[1], line[2])
	for i, c := range cells {
		align := "L"
		if i > 0 && len(cells) <= 4 {
			align = "R"
		}
		d.pdf.CellFormat(w[i], 5, d.tr(strings.ToUpper(c)), "B", 0, align, false, 0, "")
	}
	d.pdf.Ln(5)
}

// The marks of a check of the results: verified, in failure, not checked
// (or to be read with care), and a plain statement.
const (
	checkOK = iota
	checkKO
	checkNone
	checkInfo
)

// detail is a line under a check; mono for a fingerprint.
type detail struct {
	text string
	mono bool
}

// Widths of the results: the mark, the check, then three counts.
const (
	checkMark  = 7.0
	checkLabel = 95.0
	checkCount = 24.0
)

func (d *doc) checksHead() {
	d.font("B", 7, muted)
	d.pdf.SetDrawColor(line[0], line[1], line[2])
	d.pdf.CellFormat(checkMark+checkLabel, 5, d.tr("CONTRÔLE"), "B", 0, "L", false, 0, "")
	for _, c := range []string{"VÉRIFIÉS", "CONFORMES", "EN ÉCHEC"} {
		d.pdf.CellFormat(checkCount, 5, d.tr(c), "B", 0, "R", false, 0, "")
	}
	d.pdf.Ln(5)
}

// group opens a family of checks; it never stands alone at the foot of a page.
func (d *doc) group(title string) {
	if _, ph := d.pdf.GetPageSize(); d.pdf.GetY()+22 > ph-16 {
		d.pdf.AddPage()
	}
	d.pdf.Ln(1.5)
	d.pdf.SetFillColor(fill[0], fill[1], fill[2])
	d.font("B", 8, navy)
	d.pdf.CellFormat(checkMark+checkLabel+3*checkCount, 5.5, d.tr("  "+title), "", 1, "L", true, 0, "")
}

// check writes one check of the results: its mark, a short name in bold, how
// it is done in small under it, the three counts on the right, then the
// details on the whole width. A check in failure stands on a red ground. It
// never splits across pages.
func (d *doc) check(state int, title, method string, details []detail, counts [3]string) {
	const pad, titleH, methodH, detailH = 1.3, 4.8, 3.6, 3.9
	full := checkLabel + 3*checkCount
	d.font("", 7, muted)
	var methodLines []string
	if method != "" {
		methodLines = d.wrap(method, checkLabel-2)
	}
	type dl struct {
		text string
		mono bool
	}
	var lines []dl
	for _, x := range details {
		if x.mono {
			lines = append(lines, dl{x.text, true})
			continue
		}
		d.font("", 7.5, ink)
		for _, l := range d.wrap(x.text, full-2) {
			lines = append(lines, dl{l, false})
		}
	}
	h := 2*pad + titleH + methodH*float64(len(methodLines)) + detailH*float64(len(lines))
	if _, ph := d.pdf.GetPageSize(); d.pdf.GetY()+h > ph-16 {
		d.pdf.AddPage()
	}
	x, y := d.pdf.GetX(), d.pdf.GetY()
	bad := state == checkKO
	if bad {
		d.pdf.SetFillColor(koFill[0], koFill[1], koFill[2])
		d.pdf.Rect(x, y, checkMark+full, h, "F")
	}
	// The mark.
	if state != checkInfo {
		c := okInk
		switch state {
		case checkKO:
			c = koInk
		case checkNone:
			c = muted
		}
		cx, cy := x+3.2, y+pad+titleH/2
		d.pdf.SetFillColor(c[0], c[1], c[2])
		d.pdf.Circle(cx, cy, 1.9, "F")
		d.pdf.SetDrawColor(255, 255, 255)
		d.pdf.SetLineWidth(0.42)
		switch state {
		case checkOK:
			d.pdf.Line(cx-0.95, cy+0.05, cx-0.3, cy+0.75)
			d.pdf.Line(cx-0.3, cy+0.75, cx+1.0, cy-0.75)
		case checkKO:
			d.pdf.Line(cx-0.75, cy-0.75, cx+0.75, cy+0.75)
			d.pdf.Line(cx-0.75, cy+0.75, cx+0.75, cy-0.75)
		default:
			d.pdf.Line(cx-0.8, cy, cx+0.8, cy)
		}
		d.pdf.SetLineWidth(0.2)
	}
	ink1 := ink
	if bad {
		ink1 = koInk
	}
	// The name and the counts.
	d.font("B", 8.5, ink1)
	d.pdf.SetXY(x+checkMark, y+pad)
	d.pdf.CellFormat(checkLabel, titleH, d.tr(title), "", 0, "L", false, 0, "")
	for i, c := range counts {
		style := ""
		if i > 0 && c != "" && bad {
			style = "B"
		}
		d.font(style, 8.5, ink1)
		d.pdf.SetXY(x+checkMark+checkLabel+checkCount*float64(i), y+pad)
		d.pdf.CellFormat(checkCount, titleH, d.tr(c), "", 0, "R", false, 0, "")
	}
	cy := y + pad + titleH
	d.font("", 7, muted)
	for _, l := range methodLines {
		d.pdf.SetXY(x+checkMark, cy)
		d.pdf.CellFormat(checkLabel, methodH, d.tr(l), "", 0, "L", false, 0, "")
		cy += methodH
	}
	for _, l := range lines {
		d.pdf.SetXY(x+checkMark, cy)
		if l.mono {
			d.pdf.SetFont("Courier", "", 7)
			d.pdf.SetTextColor(ink1[0], ink1[1], ink1[2])
		} else {
			d.font("", 7.5, ink1)
		}
		d.pdf.CellFormat(full, detailH, d.tr(l.text), "", 0, "L", false, 0, "")
		cy += detailH
	}
	d.pdf.SetDrawColor(line[0], line[1], line[2])
	d.pdf.Line(x, y+h, x+checkMark+full, y+h)
	d.pdf.SetXY(x, y+h)
}

// row writes one line of a table. The first cell is wrapped on as many
// lines as its text needs, so that a long label never runs into the next
// column; the other cells sit on the first line.
func (d *doc) row(w []float64, cells []string, bad bool) {
	const lh = 5.5
	if bad {
		d.pdf.SetFillColor(koFill[0], koFill[1], koFill[2])
		d.font("", 8.5, koInk)
	} else {
		d.pdf.SetFillColor(fill[0], fill[1], fill[2])
		d.font("", 8.5, ink)
	}
	lines := d.wrap(cells[0], w[0]-1)
	h := lh * float64(len(lines))
	if _, ph := d.pdf.GetPageSize(); d.pdf.GetY()+h > ph-16 {
		d.pdf.AddPage()
	}
	x, y := d.pdf.GetX(), d.pdf.GetY()
	if bad {
		total := 0.0
		for _, c := range w[:len(cells)] {
			total += c
		}
		d.pdf.Rect(x, y, total, h, "F")
	}
	for i, l := range lines {
		d.pdf.SetXY(x, y+lh*float64(i))
		d.pdf.CellFormat(w[0], lh, d.tr(l), "", 0, "L", false, 0, "")
	}
	cx := x + w[0]
	for i := 1; i < len(cells); i++ {
		align := "L"
		if len(cells) <= 4 {
			align = "R"
		}
		d.pdf.SetXY(cx, y)
		d.pdf.CellFormat(w[i], lh, d.tr(cells[i]), "", 0, align, false, 0, "")
		cx += w[i]
	}
	d.pdf.SetXY(x, y+h)
}

// wrap breaks a text into lines no wider than w, on spaces, measured in the
// current font (the text is translated for the font when measured).
func (d *doc) wrap(text string, w float64) []string {
	var lines []string
	cur := ""
	for _, word := range strings.Fields(text) {
		try := word
		if cur != "" {
			try = cur + " " + word
		}
		if cur != "" && d.pdf.GetStringWidth(d.tr(try)) > w {
			lines = append(lines, cur)
			cur = word
			continue
		}
		cur = try
	}
	if cur != "" || len(lines) == 0 {
		lines = append(lines, cur)
	}
	return lines
}

// rowSmall is a table row in a smaller font, for wide tables.
// treeRow writes one tree on two lines: the facts on the first (leaves, root,
// instant of the timestamp, transaction and ledger), their provenance under
// them (authority and token number, state of the transaction). Nothing runs
// into the next column: what does not fit wraps. A row never splits across
// pages; the header is repeated on a new page.
func (d *doc) treeRow(w []float64, headers []string, t TreeRow) {
	pdf := d.pdf
	bad := !t.RootOK || !t.TokenOK
	if _, ph := pdf.GetPageSize(); pdf.GetY()+12 > ph-16 {
		pdf.AddPage()
		d.head(w, headers)
	}
	root := short(t.Root, 12)
	if !t.RootOK {
		root += " ✗"
	}
	when := "-"
	if t.TSATime != "" {
		when = strings.NewReplacer("T", " ", "Z", " UTC").Replace(t.TSATime)
	}
	who := strings.TrimSpace(t.TSAProvider + " · n° " + t.TSASerial)
	if t.TSAProvider == "" && t.TSASerial == "" {
		who = ""
	}
	if !t.TokenOK {
		who = strings.TrimSpace(who + "\n✗ " + t.TokenNote)
	}
	tx, state := "-", ""
	if t.StellarTx != "" {
		tx = short(t.StellarTx, 12)
		if t.StellarLedger > 0 {
			tx += fmt.Sprintf(" · ledger %d", t.StellarLedger)
		}
		state = t.StellarNote
	}

	if bad {
		pdf.SetFillColor(koFill[0], koFill[1], koFill[2])
		d.font("", 7.5, koInk)
	} else {
		pdf.SetFillColor(fill[0], fill[1], fill[2])
		d.font("", 7.5, ink)
	}
	x0, y0 := pdf.GetX(), pdf.GetY()
	for i, c := range []string{t.Name, n(t.Leaves), root, when, tx} {
		align := "L"
		if i == 1 {
			align = "R"
		}
		pdf.CellFormat(w[i], 5, d.tr(c), "", 0, align, bad, 0, "")
	}
	pdf.Ln(5)

	if bad {
		d.font("", 7, koInk)
	} else {
		d.font("", 7, muted)
	}
	x := x0 + w[0] + w[1] + w[2]
	pdf.SetXY(x, y0+5)
	pdf.MultiCell(w[3], 3.8, d.tr(who), "", "L", false)
	y1 := pdf.GetY()
	pdf.SetXY(x+w[3], y0+5)
	pdf.MultiCell(w[4], 3.8, d.tr(state), "", "L", false)
	if pdf.GetY() < y1 {
		pdf.SetY(y1)
	}
	pdf.SetX(x0)
	pdf.Ln(1.2)
}

// tokenAnchors lists, in first-seen order, the trust anchors the valid
// tokens were verified up to; a token without one (invalid, or verified
// without anchors) names nothing.
func tokenAnchors(rows []TreeRow) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range rows {
		if !t.TokenOK || t.TokenAnchor == "" || seen[t.TokenAnchor] {
			continue
		}
		seen[t.TokenAnchor] = true
		out = append(out, t.TokenAnchor)
	}
	return out
}

func (d *doc) note(s string) {
	d.pdf.Ln(2)
	d.font("I", 7, muted)
	d.pdf.MultiCell(0, 4, d.tr(s), "", "L", false)
}

func (d *doc) font(style string, size float64, c [3]int) {
	d.pdf.SetFont("Helvetica", style, size)
	d.pdf.SetTextColor(c[0], c[1], c[2])
}

// q writes a count with its noun: the singular under two, as French has it
// ("0 tentative refusée", "1 lien lu", "2 liens lus").
// OptOuts is what the verification found of the opposition list of the
// carrier of a campaign sent by SMS. Event: the journal tells which list was
// read; Listed: the carrier keeps one; Lines: the lines set aside for it.
type OptOuts struct {
	Event, Listed               bool
	Carrier, ReadAt, ListSHA256 string
	Numbers, Lines              int
	OK                          bool
}

func q(i int, one, many string) string {
	if i < 2 {
		return n(i) + " " + one
	}
	return n(i) + " " + many
}

// n and n64 format counts the French way, with a no-break space every three digits.
func n(i int) string { return n64(int64(i)) }

func n64(i int64) string {
	s := fmt.Sprint(i)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	for k, r := range s {
		if k > 0 && (len(s)-k)%3 == 0 {
			b.WriteString("\u00a0")
		}
		b.WriteRune(r)
	}
	return b.String()
}

func short(s string, k int) string {
	if len(s) > k {
		return s[:k] + "…"
	}
	return s
}

func yesno(b bool) string {
	if b {
		return "oui"
	}
	return "NON"
}

// GroupLine says, for the reports, whose key signs the attestations of the
// codes the network produced: a group built in the tool, one the operator
// added, or one the verifier does not know.
func GroupLine(known, added bool, name string) string {
	switch {
	case !known:
		return "groupe : clé NON RECONNUE, ni intégrée à l'outil ni ajoutée par l'opérateur"
	case added && name != "":
		return "groupe : clé ajoutée par l'opérateur (" + name + "), non intégrée à l'outil"
	case added:
		return "groupe : clé ajoutée par l'opérateur, non intégrée à l'outil"
	}
	return "groupe MOA Network : " + name + ", clé intégrée à l'outil"
}
