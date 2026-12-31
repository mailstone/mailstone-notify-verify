package verify

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/bundle"
	"github.com/mailstone/mailstone-notify-verify/internal/pdfv"
)

// BundleResult is the outcome of the verification of a proof archive.
type BundleResult struct {
	Report   *bundle.Report
	Doc      pdfv.BundleDoc // the procès-verbal, ready to write
	Started  time.Time
	Finished time.Time
	// Summary is the account of the verification, one line per subject
	// (messages, received files, lines, trees, tokens, Stellar, seal, notes,
	// problems, verdict): what the command prints.
	Summary []string
}

// OK reports whether everything checked.
func (r *BundleResult) OK() bool { return r.Report.OK() }

// VerifyBundle runs every check of the proof archive and prepares the
// procès-verbal. The progress callback receives the messages of the checks.
// When the file hashes of the procès-verbal cannot be computed, the result
// still carries the report and the summary, with the error.
func (w *Workspace) VerifyBundle(ctx context.Context, opts Options, progress Progress) (*BundleResult, error) {
	if w.Kind != Proof {
		return nil, ErrNotProof
	}
	started := time.Now()
	horizon := w.horizon(opts)
	b := w.Bundle
	rep, err := b.Verify(ctx, opts.Stellar, horizon, func(s string) { progress.emit(Event{Step: "verify", Message: s}) })
	if err != nil {
		return nil, err
	}
	res := &BundleResult{Report: rep, Started: started, Summary: bundleSummary(rep, opts.Stellar)}
	files, err := b.FileHashes()
	if err != nil {
		return res, fmt.Errorf("procès-verbal: %w", err)
	}
	res.Finished = time.Now()
	res.Doc = bundleDoc(b, rep, files, execution(w, started, res.Finished, opts, horizon))
	return res, nil
}

// WriteProcesVerbal writes the procès-verbal of a verification.
func (r *BundleResult) WriteProcesVerbal(path string) error {
	return pdfv.WriteBundle(path, r.Doc)
}

// DefaultProcesVerbalName is the file written when the caller names none.
func (r *BundleResult) DefaultProcesVerbalName() string {
	return DefaultOutName(Short8(r.Doc.Campaign), r.Started, "pdf")
}

func bundleSummary(rep *bundle.Report, withStellar bool) []string {
	var out []string
	if o := rep.OptOuts; o != nil {
		out = append(out, optOutLines(o)...)
	}
	if rep.SMS {
		out = append(out, fmt.Sprintf("textes   %d SMS · %d dont le texte est celui de la feuille d'émission (empreinte, segments, émetteur) · %d non conformes", rep.Texts, rep.TextsOK, rep.Texts-rep.TextsOK))
	} else if rep.MessagesChecked {
		out = append(out, fmt.Sprintf("messages %d reconstitués · %d conformes à leur ligne · %d non conformes · %d absents", rep.Messages, rep.MessagesOK, rep.MessagesKO, rep.MessagesAbsent))
	} else {
		out = append(out, "messages non fournis (archive des messages absente du dossier) : les empreintes message_hash sont prises telles quelles")
	}
	if rep.ReceivedChecked {
		state := "conformes à la feuille d'ouverture"
		if !rep.ReceivedOK {
			state = "NON CONFORMES à la feuille d'ouverture"
		}
		files := "fichiers de recu/ et pieces.csv "
		if rep.SMS {
			files = "liste et texte de recu/ "
		}
		out = append(out, "reçus    "+files+state)
	}
	if rep.OriginalSHA256 != "" {
		out = append(out, "origine  empreinte du fichier d'origine scellée à l'ouverture : "+rep.OriginalSHA256,
			"  · à comparer au SHA-256 du fichier remis par le client (sha256sum <fichier>) ; le fichier lui-même n'est pas dans l'archive")
	}
	lignes := fmt.Sprintf("lignes   %d vérifiées · %d conformes · %d non conformes", rep.Lines, rep.LinesOK, rep.LinesKO)
	if rep.Corrections > 0 {
		lignes += fmt.Sprintf(" · %d corrigées par un événement postérieur", rep.Corrections)
	}
	out = append(out, lignes)
	if c := rep.Codes; c != nil {
		state := "feuilles recalculées, événements signés par le service de lecture"
		if !c.OK {
			state = "NON CONFORME"
		}
		out = append(out, fmt.Sprintf("codes    %d dépôts · %d événements de lecture · %d liens lus · %s", c.Deposits, c.Readings, c.LinksRead, state))
		out = append(out, fmt.Sprintf("  · lecture par destinataire : %d ont lu leur lien, %d ne l'ont pas lu (sur %d) · %d tentatives refusées · %d liens révoqués par l'émetteur",
			c.RecipientsRead, c.Recipients-c.RecipientsRead, c.Recipients, c.Refused, c.Revoked))
		if c.ByContent["document"]+c.ByContent["both"] > 0 {
			out = append(out, fmt.Sprintf("  · contenu des liens : %d code seul, %d document seul, %d code et document",
				c.ByContent["code"], c.ByContent["document"], c.ByContent["both"]))
		}
		if c.ByContent["generated"] > 0 {
			out = append(out, fmt.Sprintf("  · %d liens dont le code est créé à la lecture (aucun code déposé)", c.ByContent["generated"]))
		}
		if len(c.ByEvent) > 0 {
			kinds := make([]string, 0, len(c.ByEvent))
			for k := range c.ByEvent {
				kinds = append(kinds, k)
			}
			sort.Strings(kinds)
			parts := make([]string, 0, len(kinds))
			for _, k := range kinds {
				parts = append(parts, fmt.Sprintf("%s %d", k, c.ByEvent[k]))
			}
			out = append(out, "  · événements : "+strings.Join(parts, ", "))
		}
		if c.JournalKey != "" {
			out = append(out, "  · clé du journal des lectures (SHA-256) : "+c.JournalKey)
		}
		if c.Generated > 0 {
			switch {
			case !c.AttestationsChecked:
				out = append(out, fmt.Sprintf("  · attestations du réseau : contrôle facultatif non demandé (%d empreintes de vérification déposées ; --attestations pour contrôler celles reçues par l'émetteur)", c.Fingerprints))
			case c.AttestationsMissing > 0:
				out = append(out, fmt.Sprintf("  · attestations du réseau : %d empreintes présentées, %d attestées par le groupe pour l'identité de leur dépôt ; %d empreintes déposées absentes des fichiers fournis",
					c.Attestations, c.AttestationsOK, c.AttestationsMissing))
			default:
				out = append(out, fmt.Sprintf("  · attestations du réseau : %d empreintes présentées, %d attestées par le groupe pour l'identité de leur dépôt ; toutes les empreintes déposées sont couvertes",
					c.Attestations, c.AttestationsOK))
			}
			if c.GroupKey != "" {
				out = append(out, "  · "+pdfv.GroupLine(c.GroupKnown, c.GroupAdded, c.GroupName)+" (SHA-256 de la clé : "+c.GroupKey+")")
			}
		}
		if c.Renewals > 0 {
			out = append(out, fmt.Sprintf("  · liens renouvelés : %d ordres de renouvellement, %d conformes ; %d messages de nouveau lien, %d conformes",
				c.Renewals, c.RenewalsOK, rep.RenewalLines, rep.RenewalLinesOK))
		}
	}
	if rep.JournalEvents > 0 {
		out = append(out, fmt.Sprintf("journal  %d événements de campagne chaînés · %d conformes", rep.JournalEvents, rep.JournalEventsOK))
	}
	out = append(out, fmt.Sprintf("arbres   %d · %d racines reconstruites · %d en échec", rep.Trees, rep.TreesOK, rep.TreesKO))
	out = append(out, fmt.Sprintf("jetons   %d · %d valides et couvrant leur racine · %d en échec", rep.Tokens, rep.TokensOK, rep.TokensKO))
	if rep.TokensUntrusted > 0 {
		out = append(out, fmt.Sprintf("  · %d jetons signés par une autorité d'horodatage que l'outil ne reconnaît pas : %s (pour une archive d'essai, donner son certificat par --tsa-anchors)", rep.TokensUntrusted, strings.Join(rep.UntrustedSigners, ", ")))
	}
	if rep.Tokens > 0 {
		if rep.TokenOrderOK {
			out = append(out, "ordre    horodatages dans l'ordre des arbres : ouverture, séquences, clôture")
		} else {
			out = append(out, "ordre    horodatages EN DÉSORDRE par rapport aux arbres")
		}
	}
	if rep.ResultChecked {
		state := "statut et date de chaque ligne conformes aux faits prouvés, lignes annoncées au complet"
		if !rep.ResultOK {
			state = "NON CONFORME aux faits prouvés"
		}
		out = append(out, fmt.Sprintf("résultat %d lignes · %s", rep.ResultRows, state))
	}
	if withStellar && rep.Stellar == 0 {
		out = append(out, "stellar  aucune transaction dans cette archive : ancrage Stellar non activé pour cette campagne")
	} else if withStellar {
		out = append(out, fmt.Sprintf("stellar  %d transactions · %d confirmées avec le bon mémo", rep.Stellar, rep.StellarOK))
	}
	if rep.Seal != nil && rep.Seal.Signed {
		state := "valide"
		if !rep.SealOK {
			state = "EN ÉCHEC"
		}
		when := "sans jeton d'horodatage"
		if t := rep.Seal.SignedAt(); !t.IsZero() {
			when = "horodaté le " + t.Format("2006-01-02 15:04:05 UTC")
		}
		out = append(out, fmt.Sprintf("cachet   rapport.pdf cacheté par « %s » (%s), %s, %d fichiers nommés sous le cachet · %s", rep.Seal.Signer, rep.Seal.Issuer, when, rep.SealFiles, state))
	} else if rep.Seal != nil {
		out = append(out, "cachet   rapport.pdf sans cachet électronique")
	}
	for _, n := range rep.Notes {
		out = append(out, "  · "+n)
	}
	for _, p := range rep.Problems {
		out = append(out, "  ✗ "+p)
	}
	if rep.OK() {
		out = append(out, "VERDICT  conforme")
	} else {
		out = append(out, "VERDICT  NON CONFORME")
	}
	return out
}

// optOutLines says what was found of the opposition list of the carrier.
func optOutLines(o *bundle.OptOutReport) []string {
	state := "conformes"
	if !o.OK {
		state = "NON CONFORMES"
	}
	switch {
	case !o.Event:
		return []string{fmt.Sprintf("opposit. %d lignes écartées pour opposition, prouvées par leurs feuilles (campagne préparée avant que le journal nomme la liste lue)", o.Proven)}
	case !o.Listed:
		return []string{fmt.Sprintf("opposit. le prestataire SMS %s ne tient pas de liste d'opposition (journal de campagne) · %s", o.Carrier, state)}
	}
	return []string{
		fmt.Sprintf("opposit. %d lignes écartées pour opposition · journal, preuve.csv et %s %s", o.Proven, bundle.OptOutsFile, state),
		fmt.Sprintf("  · liste du prestataire SMS %s lue le %s : %d numéros, empreinte SHA-256 %s", o.Carrier, o.ReadAt, o.Numbers, o.ListSHA256),
	}
}

// optOutDoc gives the same to the procès-verbal.
func optOutDoc(o *bundle.OptOutReport) *pdfv.OptOuts {
	if o == nil {
		return nil
	}
	return &pdfv.OptOuts{Event: o.Event, Listed: o.Listed, Carrier: o.Carrier, ReadAt: o.ReadAt, ListSHA256: o.ListSHA256, Numbers: o.Numbers, Lines: o.Proven, OK: o.OK}
}

func bundleDoc(b *bundle.Bundle, rep *bundle.Report, files []bundle.FileHash, exec pdfv.Execution) pdfv.BundleDoc {
	doc := pdfv.BundleDoc{Campaign: b.CampaignID(), Exec: exec,
		Lines: rep.Lines, LinesOK: rep.LinesOK, LinesKO: rep.LinesKO, Trees: rep.Trees, TreesOK: rep.TreesOK, TreesKO: rep.TreesKO,
		Tokens: rep.Tokens, TokensOK: rep.TokensOK, TokensKO: rep.TokensKO, TokensUntrusted: rep.TokensUntrusted, UntrustedSigners: rep.UntrustedSigners, Stellar: rep.Stellar, StellarOK: rep.StellarOK,
		ClosingChecked: b.Closing != nil, ClosingOK: rep.ClosingOK, Problems: rep.Problems, OK: rep.OK(),
		SMS: rep.SMS, Texts: rep.Texts, TextsOK: rep.TextsOK, OptOuts: optOutDoc(rep.OptOuts),
		MessagesChecked: rep.MessagesChecked, Messages: rep.Messages, MessagesOK: rep.MessagesOK, MessagesKO: rep.MessagesKO, MessagesAbsent: rep.MessagesAbsent,
		ReceivedChecked: rep.ReceivedChecked, ReceivedOK: rep.ReceivedOK, OriginalSHA256: rep.OriginalSHA256,
		ResultChecked: rep.ResultChecked, ResultOK: rep.ResultOK, ResultRows: rep.ResultRows, Corrections: rep.Corrections, TokenOrderOK: rep.TokenOrderOK}
	if c := rep.Codes; c != nil {
		doc.CodesChecked, doc.CodesOK, doc.CodeDeposits, doc.CodeDepositsOK = true, c.OK, c.Deposits, c.DepositsOK
		doc.CodeReadings, doc.CodeReadingsOK, doc.CodeLinksRead, doc.CodeJournalKey = c.Readings, c.ReadingsOK, c.LinksRead, c.JournalKey
		doc.CodeRecipients, doc.CodeRecipientsRead, doc.CodeRefused, doc.CodeRevoked, doc.CodeRecipientsRenewed = c.Recipients, c.RecipientsRead, c.Refused, c.Revoked, c.RecipientsRenewed
		doc.CodeRenewals, doc.CodeRenewalsOK, doc.CodeRenewalLines, doc.CodeRenewalLinesOK = c.Renewals, c.RenewalsOK, rep.RenewalLines, rep.RenewalLinesOK
		doc.SMSRequested, doc.SMSSent, doc.SMSConfirmed = c.ByEvent["sms_requested"], c.ByEvent["sms_sent"], c.ByEvent["sms_confirmed"]
		doc.SMSRefused, doc.SMSFailed = c.ByEvent["sms_refused"]+c.ByEvent["sms_exhausted"], c.ByEvent["sms_failed"]
		doc.CodeGenerated, doc.CodeFingerprints, doc.CodeGroupKey = c.Generated, c.Fingerprints, c.GroupKey
		doc.CodeGroupKnown, doc.CodeGroupAdded, doc.CodeGroupName = c.GroupKnown, c.GroupAdded, c.GroupName
		doc.AttestationsChecked, doc.Attestations, doc.AttestationsOK, doc.AttestationsMissing = c.AttestationsChecked, c.Attestations, c.AttestationsOK, c.AttestationsMissing
		for i, name := range c.AttestationNames {
			row := pdfv.FileRow{Name: name}
			if i < len(c.AttestationHashes) {
				row.SHA256 = c.AttestationHashes[i]
			}
			doc.AttestationSources = append(doc.AttestationSources, row)
		}
	}
	doc.CampaignEvents, doc.CampaignEventsOK = rep.JournalEvents, rep.JournalEventsOK
	if rep.Seal != nil && rep.Seal.Signed {
		doc.Seal = pdfv.SealRow{Present: true, OK: rep.SealOK, Signer: rep.Seal.Signer + " (" + rep.Seal.SignerOrg + ")", Issuer: rep.Seal.Issuer,
			SignedAt: "-", FilesNamed: rep.SealFiles, Note: rep.Seal.SignatureNote}
		if t := rep.Seal.SignedAt(); !t.IsZero() {
			doc.Seal.SignedAt = t.Format("2006-01-02 15:04:05")
		}
		if rep.SealOK {
			doc.Seal.Note = "signature vérifiée sur tout le fichier, jeton d'horodatage valide, fichiers nommés conformes"
		}
	}
	for _, t := range rep.TreeResults {
		doc.TreeRows = append(doc.TreeRows, pdfv.TreeRow{Name: t.Name, Leaves: t.Leaves, Root: t.Root, RootOK: t.RootOK,
			TSAProvider: t.TSAProvider, TSASerial: t.TSASerial, TSATime: t.TSATime, TokenNote: t.TokenNote, TokenOK: t.TokenOK, TokenAnchor: t.TokenAnchor,
			StellarTx: t.StellarTx, StellarLedger: t.StellarLedger, StellarNote: t.StellarNote})
	}
	for _, f := range files {
		doc.Files = append(doc.Files, pdfv.FileRow{Name: f.Name, Size: f.Size, SHA256: f.SHA256})
	}
	return doc
}
