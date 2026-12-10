package verify

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/bundle"
	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/pdfv"
)

// refusals are the events of the reading journal that turn an attempt down.
var refusals = map[string]bool{"refused_consumed": true, "refused_proof": true, "locked": true, "refused_expired": true,
	"refused_revoked": true, "sms_refused": true, "sms_exhausted": true}

// eventLabels says each event of the reading journal in clear.
var eventLabels = map[string]string{
	"read":             "Contenu remis au destinataire : le lien a été ouvert et son contenu lu",
	"refused_consumed": "Tentative refusée : le lien avait déjà été utilisé",
	"refused_proof":    "Tentative refusée : preuve d'accès incorrecte",
	"locked":           "Lien verrouillé après trop d'essais incorrects",
	"refused_expired":  "Tentative refusée : hors de la période de validité du lien",
	"refused_revoked":  "Tentative refusée : le lien était révoqué",
	"revoked":          "Lien révoqué par l'émetteur",
	"dropped":          "Contenu scellé effacé du service de lecture",
	"interrupted":      "Transfert du document interrompu : cette ouverture ne compte pas comme une lecture",
	"sms_requested":    "Code de confirmation par SMS demandé",
	"sms_sent":         "Code de confirmation remis à l'opérateur de SMS",
	"sms_failed":       "Code de confirmation non envoyé : cette demande ne compte pas",
	"sms_confirmed":    "Code de confirmation par SMS saisi et reconnu",
	"sms_refused":      "Tentative refusée : code de confirmation par SMS incorrect ou expiré",
	"sms_exhausted":    "Tentative refusée : plus de code de confirmation disponible pour ce lien",
	"fingerprint":      "Empreinte de vérification du code déposée (code créé par le réseau à l'ouverture)",
}

var contentLabels = map[string]string{"code": "un code", "document": "un document", "both": "un code et un document",
	"generated": "un code créé par le réseau à l'ouverture du lien"}

// EventLabel says a nature of event of the reading journal in clear.
func EventLabel(kind string) string {
	if s := eventLabels[kind]; s != "" {
		return s
	}
	return "Événement « " + kind + " »"
}

// lineCodes verifies what the archive holds about the confidential link of
// the line, in the order of time: the leaf of its deposit, the leaf and the
// journal event of everything that happened to it, the order of each
// renewal, the message and the deposit of each new link. It fills res.Link;
// nothing is done for a campaign without codes.
func (w *Workspace) lineCodes(ctx context.Context, res *LineResult, used map[string]bool, horizon string, opts Options) error {
	b := w.Bundle
	lc, err := b.CodesOfLine(res.MsID)
	if err != nil || lc == nil {
		return err
	}
	used[bundle.CodesFile], used[bundle.CodesKeysFile] = true, true
	type item struct {
		at     string
		verify func() pdfv.LinkEvent
	}
	var items []item
	link := &pdfv.LinkDoc{JournalKey: lc.JournalKey}
	// last runs checkLeaf and says whether the leaf it added holds.
	last := func(title, kind, prefix string, fields []string, row bundle.Row, hash, tree, index string, renewed bool) *pdfv.Leaf {
		w.checkLeaf(ctx, res, used, horizon, opts, title, kind, prefix, fields, row, hash, tree, index)
		l := &res.Leaves[len(res.Leaves)-1]
		l.Renewed = renewed
		return l
	}
	holds := func(l *pdfv.Leaf) bool { return l.HashOK && l.PathOK && l.TSAOK }
	suffix := func(renewed bool) string {
		if renewed {
			return " (lien renouvelé)"
		}
		return ""
	}
	for _, f := range lc.Facts {
		f, row := f, f.Row
		switch f.Kind {
		case "deposit":
			if !f.Renewed {
				link.Content, link.ExpiresAt, link.DepositedAt = row["content"], row["expires_at"], row["deposited_at"]
				link.MaxReads, _ = strconv.Atoi(row["max_reads"])
			}
			items = append(items, item{row["deposited_at"], func() pdfv.LinkEvent {
				l := last("Feuille de dépôt du lien confidentiel"+suffix(f.Renewed), "secret_deposit", leafv.SecretDeposit, leafv.SecretDepositFields, row, row["leaf"], row["tree"], row["index"], f.Renewed)
				what := contentLabels[row["content"]]
				if what == "" {
					what = row["content"]
				}
				return pdfv.LinkEvent{At: row["deposited_at"], Kind: "deposit", Renewed: f.Renewed, OK: holds(l),
					Label: fmt.Sprintf("Contenu scellé déposé au service de lecture (%s), lisible %s fois jusqu'au %s", what, row["max_reads"], when(row["expires_at"]))}
			}})
		case "renewal":
			link.Renewals++
			items = append(items, item{row["requested_at"], func() pdfv.LinkEvent {
				l := last("Feuille d'ordre de renouvellement n° "+row["renewal_no"], "secret_renewal", leafv.SecretRenewal, leafv.SecretRenewalFields, row, row["leaf"], row["tree"], row["index"], false)
				return pdfv.LinkEvent{At: row["requested_at"], Kind: "renewal", OK: holds(l),
					Label: "Renouvellement n° " + row["renewal_no"] + " demandé par l'émetteur : le lien précédent est révoqué, un nouveau lien est envoyé"}
			}})
		case "reading":
			kind := row["event_kind"]
			switch {
			case kind == "read":
				link.Reads++
				if link.FirstRead == "" || row["event_at"] < link.FirstRead {
					link.FirstRead = row["event_at"]
				}
			case refusals[kind]:
				link.Refused++
			}
			items = append(items, item{row["event_at"], func() pdfv.LinkEvent {
				l := last("Feuille de lecture : "+EventLabel(kind)+suffix(f.Renewed), "secret_reading", leafv.SecretReading, leafv.SecretReadingFields, row, row["leaf"], row["tree"], row["index"], f.Renewed)
				l.JournalOK = f.JournalOK
				if f.JournalOK {
					l.Journal = "événement n° " + row["journal_seq"] + " du journal des lectures · empreinte recalculée · signature Ed25519 valide pour la clé de codes.json"
				} else {
					l.Journal = "événement n° " + row["journal_seq"] + " du journal des lectures · " + f.JournalNote
				}
				res.say("  journal     %s %s", l.Journal, mark(f.JournalOK))
				res.OK = res.OK && f.JournalOK
				return pdfv.LinkEvent{At: row["event_at"], Kind: kind, Renewed: f.Renewed, OK: holds(l) && f.JournalOK, Label: EventLabel(kind)}
			}})
		}
	}
	link.OK = true
	for _, row := range lc.Messages {
		row := row
		used[bundle.RenewalsProofFile] = true
		// The message that carried the new link is rebuilt and compared with
		// its line, like the message of the line itself.
		m := w.lineMessage(res, "Message du nouveau lien "+row["ms_id"], row, false, "")
		m.MsID = row["ms_id"]
		held := m.OK || !m.Provided || !m.Composed
		res.OK, link.OK = res.OK && held, link.OK && held
		link.Messages = append(link.Messages, m)
		items = append(items, item{row["submitted_at"], func() pdfv.LinkEvent {
			l := last("Feuille d'émission du message du nouveau lien", "renewal_emission", leafv.Emission, leafv.EmissionFields, row, row["emission_leaf"], row["emission_tree"], row["emission_index"], true)
			return pdfv.LinkEvent{At: row["submitted_at"], Kind: "renewal_emission", Renewed: true, OK: holds(l), Label: "Message du nouveau lien remis au relais"}
		}})
		if row["delivery_leaf"] != "" {
			items = append(items, item{row["delivered_at"], func() pdfv.LinkEvent {
				l := last("Feuille de remise du message du nouveau lien", "renewal_delivery", leafv.Delivery, leafv.DeliveryFields, row, row["delivery_leaf"], row["delivery_tree"], row["delivery_index"], true)
				return pdfv.LinkEvent{At: row["delivered_at"], Kind: "renewal_delivery", Renewed: true, OK: holds(l),
					Label: "Message du nouveau lien : réponse du serveur du destinataire (" + row["delivery_status"] + ")"}
			}})
		}
	}
	// A renewal revokes the link it replaces: only a revocation beyond the
	// renewals is the issuer withdrawing the link.
	revoked := 0
	for _, f := range lc.Facts {
		if f.Kind == "reading" && f.Row["event_kind"] == "revoked" {
			revoked++
		}
	}
	link.Revoked = revoked > link.Renewals
	sort.SliceStable(items, func(i, j int) bool { return instant(items[i].at).Before(instant(items[j].at)) })
	res.say("Lien confidentiel")
	for _, it := range items {
		ev := it.verify()
		link.OK = link.OK && ev.OK
		link.Events = append(link.Events, ev)
	}
	switch {
	case link.Reads > 0:
		res.say("LECTURE  contenu remis au destinataire le %s · %d tentative(s) refusée(s) · %d renouvellement(s)", when(link.FirstRead), link.Refused, link.Renewals)
	default:
		res.say("LECTURE  aucune lecture inscrite au journal · %d tentative(s) refusée(s) · %d renouvellement(s)", link.Refused, link.Renewals)
	}
	res.Link = link
	return nil
}

// instant reads a date of a leaf; an unreadable one sorts first.
func instant(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// when writes a date of a leaf for a reader, in UTC as the leaf has it.
func when(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return t.UTC().Format("02/01/2006 15:04:05 UTC")
}
