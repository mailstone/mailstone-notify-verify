package verify

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/bundle"
	"github.com/mailstone/mailstone-notify-verify/internal/fsx"
	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/merklev"
	"github.com/mailstone/mailstone-notify-verify/internal/pdfv"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
)

// The technical dossier: everything an expert needs to redo the proof of a
// line by hand, assembled from the bundle. Nothing here is new information
// (GUIDE-TECHNIQUE.md in every archive gives the same rules): it is the
// bundle's facts put side by side with what the rules produce from them.

// Rules states, in one sentence each, how the proof is built.
type Rules struct {
	Leaf    string `json:"leaf"`
	Tree    string `json:"tree"`
	Link    string `json:"link"`
	Token   string `json:"token"`
	Stellar string `json:"stellar"`
}

// FormatRules returns the rules and the leaf formats.
func FormatRules() (Rules, []LeafFormat) {
	r := Rules{
		Leaf:    "Une feuille est le SHA-256 (hexadécimal) d'un texte UTF-8 : le préfixe, puis les champs dans l'ordre, séparés par un saut de ligne (LF), sans saut de ligne final.",
		Tree:    "Les feuilles d'un arbre sont rangées par index ; chaque nœud est le SHA-256 des 32 octets du nœud gauche suivis des 32 octets du nœud droit ; un nœud sans voisin est apparié à lui-même ; la racine d'un arbre d'une seule feuille est cette feuille.",
		Link:    "À l'index 0 de chaque arbre d'émission, d'acheminement ou des codes se trouve la feuille de lien : préfixe mailstone-notify/link/v1 et les champs prev_tree_seq, prev_root, prev_tsa_sha256 (SHA-256 du fichier .tsr de l'arbre précédent).",
		Token:   "Le jeton RFC 3161 de l'arbre horodate sa racine : l'empreinte signée (messageImprint) est la racine, octets bruts ; la signature CMS et la chaîne de certificats se vérifient jusqu'à une autorité reconnue.",
		Stellar: "La transaction Stellar de l'arbre porte la racine en mémo (MEMO_HASH, 32 octets) ; elle se lit sur tout serveur Horizon ou explorateur public.",
	}
	return r, []LeafFormat{
		{Kind: "open", Prefix: leafv.Open, Fields: leafv.OpenFields},
		{Kind: "open", Prefix: leafv.OpenV2, Fields: leafv.OpenV2Fields},
		{Kind: "emission", Prefix: leafv.Emission, Fields: leafv.EmissionFields},
		{Kind: "delivery", Prefix: leafv.Delivery, Fields: leafv.DeliveryFields},
		{Kind: "link", Prefix: leafv.Link, Fields: leafv.LinkFields},
		{Kind: "secret_deposit", Prefix: leafv.SecretDeposit, Fields: leafv.SecretDepositFields},
		{Kind: "secret_reading", Prefix: leafv.SecretReading, Fields: leafv.SecretReadingFields},
		{Kind: "close", Prefix: leafv.Close, Fields: leafv.CloseFields},
		{Kind: "open", Prefix: leafv.SMSOpen, Fields: leafv.SMSOpenFields},
		{Kind: "emission", Prefix: leafv.SMSEmission, Fields: leafv.SMSEmissionFields},
		{Kind: "delivery", Prefix: leafv.SMSDelivery, Fields: leafv.SMSDeliveryFields},
	}
}

// LeafFormat is the prefix and field order of one leaf kind.
type LeafFormat struct {
	Kind   string   `json:"kind"`
	Prefix string   `json:"prefix"`
	Fields []string `json:"fields"`
}

// TokenDossier is the timestamp token of a tree, as read.
type TokenDossier struct {
	File          string `json:"file"`
	SHA256        string `json:"sha256"`
	Base64        string `json:"base64"`
	Serial        string `json:"serial,omitempty"`
	Time          string `json:"time,omitempty"`
	Signer        string `json:"signer,omitempty"`
	Issuer        string `json:"issuer,omitempty"`
	HashAlgo      string `json:"hashAlgo,omitempty"`
	Imprint       string `json:"imprint,omitempty"`
	CoversRoot    bool   `json:"coversRoot"`
	SignatureOK   bool   `json:"signatureOk"`
	SignatureNote string `json:"signatureNote,omitempty"`
	ChainOK       bool   `json:"chainOk"`
	ChainNote     string `json:"chainNote,omitempty"`
	Anchor        string `json:"anchor,omitempty"`
	Error         string `json:"error,omitempty"`
}

// StellarDossier is the anchoring transaction of a tree, as the bundle
// states it. It is not queried here: the verification of the line does.
type StellarDossier struct {
	Network      string `json:"network"`
	Tx           string `json:"tx"`
	Ledger       int64  `json:"ledger"`
	ExpectedMemo string `json:"expectedMemo"` // the root, hexadecimal
	Time         string `json:"time,omitempty"`
}

// LinkDossier is the link leaf at index 0 of a tree.
type LinkDossier struct {
	PrevTree      string   `json:"prevTree"`
	PrevTreeSeq   int      `json:"prevTreeSeq"`
	PrevRoot      string   `json:"prevRoot"`
	PrevTSASHA256 string   `json:"prevTsaSha256"`
	Prefix        string   `json:"prefix"`
	Fields        []string `json:"fields"`
	Values        []string `json:"values"`
	Preimage      string   `json:"preimage"`
	Hash          string   `json:"hash"`
}

// VerifierBlock is the Merkle block in the format of the "Merkle Verifier"
// tab of MailStone Verifier, the open-source tool: pasted there with the
// leaf hash, it rebuilds the root independently of this application.
type VerifierBlock struct {
	LeafCount int            `json:"leaf_count"`
	Leaves    []VerifierLeaf `json:"leaves"`
	RootHash  string         `json:"root_hash"`
}

// VerifierLeaf is one leaf of a VerifierBlock.
type VerifierLeaf struct {
	EntityID   string         `json:"entity_id"`
	EntityType string         `json:"entity_type"`
	LeafHash   string         `json:"leaf_hash"`
	LeafIndex  int            `json:"leaf_index"`
	MerklePath []VerifierNode `json:"merkle_path"`
}

// VerifierNode is one step of the audit path.
type VerifierNode struct {
	Level       int    `json:"level"`
	Position    string `json:"position"`
	SiblingHash string `json:"sibling_hash"`
}

// LeafDossier is one leaf of the line, with its tree, token and anchor.
type LeafDossier struct {
	Kind           string            `json:"kind"` // open, emission, delivery, correction, secret_deposit, secret_reading, secret_renewal, renewal_emission, renewal_delivery
	Prefix         string            `json:"prefix"`
	Fields         []string          `json:"fields"`
	Values         []string          `json:"values"`
	Preimage       string            `json:"preimage"`
	Hash           string            `json:"hash"`
	Recomputed     string            `json:"recomputed"`
	HashOK         bool              `json:"hashOk"`
	Tree           string            `json:"tree"`
	Stage          string            `json:"stage"`
	Seq            int               `json:"seq"`
	Index          int               `json:"index"`
	LeafCount      int               `json:"leafCount"`
	Root           string            `json:"root"`
	RootRecomputed string            `json:"rootRecomputed"`
	Path           []merklev.Sibling `json:"path"`
	Nodes          []string          `json:"nodes"` // the hashes met from the leaf to the root, the leaf first
	PathOK         bool              `json:"pathOk"`
	Link           *LinkDossier      `json:"link,omitempty"`
	Token          *TokenDossier     `json:"token,omitempty"`
	Stellar        *StellarDossier   `json:"stellar,omitempty"`
	Verifier       *VerifierBlock    `json:"verifier,omitempty"`
	Journal        *JournalDossier   `json:"journal,omitempty"`
	Error          string            `json:"error,omitempty"`
}

// JournalDossier is the event of the reading journal behind a reading leaf:
// what its fingerprint is recomputed from, its signature and the key.
type JournalDossier struct {
	Seq       string `json:"seq"`
	At        string `json:"at"`
	Kind      string `json:"kind"`
	Link      string `json:"link"`
	Prev      string `json:"prev"`
	Hash      string `json:"hash"`
	Signature string `json:"signature"`
	KeySHA256 string `json:"keySha256"`
	OK        bool   `json:"ok"`
	Note      string `json:"note,omitempty"`
}

// MessageDossier is the message of the line.
type MessageDossier struct {
	MsID    string          `json:"msId,omitempty"` // of the message of a renewed link
	Hash    string          `json:"hash"`
	Source  string          `json:"source,omitempty"`
	Rebuilt bool            `json:"rebuilt"`
	OK      bool            `json:"ok"`
	Size    int             `json:"size,omitempty"`
	Pieces  []pdfv.PieceRow `json:"pieces,omitempty"`
}

// SMSDossier is the text of a line sent by SMS: what was handed to the
// carrier, its fingerprint and its segments, recounted.
type SMSDossier struct {
	Text     string `json:"text"`
	Sender   string `json:"sender"`
	SHA256   string `json:"sha256"`
	Expected string `json:"expected"`
	Segments int    `json:"segments"`
	Stated   string `json:"stated"`
	Composed bool   `json:"composed"`
	OK       bool   `json:"ok"`
}

// LineDossier is the technical dossier of one line.
type LineDossier struct {
	Tool        string         `json:"tool"`
	Version     string         `json:"version"`
	GeneratedAt time.Time      `json:"generatedAt"`
	Bundle      string         `json:"bundle"`
	Campaign    string         `json:"campaign"`
	MsID        string         `json:"msId"`
	Recipient   string         `json:"recipient"`
	Message     MessageDossier `json:"message"`
	// SMS is the text of the line, for a campaign sent by SMS.
	SMS *SMSDossier `json:"sms,omitempty"`
	// RenewalMessages are the messages that carried a renewed link.
	RenewalMessages []MessageDossier `json:"renewalMessages,omitempty"`
	Leaves          []LeafDossier    `json:"leaves"`
	Guide           string           `json:"guide,omitempty"`
	Rules           Rules            `json:"rules"`
}

// LineDossier assembles the technical dossier of a line.
func (w *Workspace) LineDossier(ctx context.Context, msID string) (*LineDossier, error) {
	if w.Kind != Proof {
		return nil, ErrNotProof
	}
	b := w.Bundle
	var target bundle.Row
	// Every row is read: the trees of this line need all their leaves.
	err := b.ForEachRow(func(r bundle.Row) error {
		b.CheckRow(r)
		if r["ms_id"] == msID {
			target = r
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, fmt.Errorf("line %s: %w", msID, ErrLineNotFound)
	}
	// The trees also hold the leaves that preuve.csv does not carry.
	if err := b.PlaceExtras(); err != nil {
		return nil, err
	}
	rules, _ := FormatRules()
	format := b.Format()
	d := &LineDossier{Tool: Tool, Version: Version, GeneratedAt: time.Now(), Bundle: w.Path, Campaign: b.CampaignID(), MsID: msID,
		Recipient: target[format.Recipient], Rules: rules, Message: MessageDossier{Hash: target["message_hash"]}}
	if format.SMS {
		t := b.SMSTextOf(target)
		d.SMS = &SMSDossier{Text: t.Text, Sender: target["sender"], SHA256: t.SHA256, Expected: t.Expected, Segments: t.Segments, Stated: t.Stated, Composed: t.Composed, OK: t.OK()}
	}
	if fsx.Exists(w.FS, "GUIDE-TECHNIQUE.md") {
		d.Guide = "GUIDE-TECHNIQUE.md"
	}
	rebuild := func(md *MessageDossier, row bundle.Row) {
		if b.Messages == nil || row["message_hash"] == "" {
			return
		}
		if m, err := b.Message(row); err == nil {
			md.Rebuilt, md.Source, md.Size, md.OK = true, m.Source, len(m.Raw), m.OK() && m.SHA256 == row["message_hash"]
			for _, p := range m.Info.Pieces {
				md.Pieces = append(md.Pieces, pdfv.PieceRow{Name: p.Name, Size: p.Size, SHA256: p.SHA256, Inline: p.Inline})
			}
		}
	}
	rebuild(&d.Message, target)
	if b.Opening != nil {
		d.Leaves = append(d.Leaves, w.leafDossier(ctx, msID, "open", b.Opening.Prefix, b.Opening.Fields, b.Opening.Facts, b.Opening.LeafHash, b.Opening.Tree.Name, "0"))
	}
	facts := map[string]string(target)
	d.Leaves = append(d.Leaves, w.leafDossier(ctx, msID, "emission", format.EmissionPrefix, format.EmissionFields, facts, target["emission_leaf"], target["emission_tree"], target["emission_index"]))
	if target["delivery_leaf"] != "" {
		d.Leaves = append(d.Leaves, w.leafDossier(ctx, msID, "delivery", format.DeliveryPrefix, format.DeliveryFields, facts, target["delivery_leaf"], target["delivery_tree"], target["delivery_index"]))
	}
	if target["correction_leaf"] != "" {
		d.Leaves = append(d.Leaves, w.leafDossier(ctx, msID, "correction", format.DeliveryPrefix, format.DeliveryFields, format.CorrectionFacts(target), target["correction_leaf"], target["correction_tree"], target["correction_index"]))
	}
	// The confidential link of the line: its deposit, the events of the
	// reading journal, its renewals, in the order of codes.csv.
	lc, err := b.CodesOfLine(msID)
	if err != nil {
		return nil, err
	}
	if lc != nil {
		for _, f := range lc.Facts {
			row := f.Row
			switch f.Kind {
			case "deposit":
				d.Leaves = append(d.Leaves, w.leafDossier(ctx, row["ms_id"], "secret_deposit", leafv.SecretDeposit, leafv.SecretDepositFields, row, row["leaf"], row["tree"], row["index"]))
			case "renewal":
				d.Leaves = append(d.Leaves, w.leafDossier(ctx, row["ms_id"], "secret_renewal", leafv.SecretRenewal, leafv.SecretRenewalFields, row, row["leaf"], row["tree"], row["index"]))
			case "reading":
				l := w.leafDossier(ctx, row["ms_id"], "secret_reading", leafv.SecretReading, leafv.SecretReadingFields, row, row["leaf"], row["tree"], row["index"])
				l.Journal = &JournalDossier{Seq: row["journal_seq"], At: row["event_at"], Kind: row["event_kind"], Link: row["link_id"], Prev: row["journal_prev"],
					Hash: row["journal_event_hash"], Signature: row["journal_sig"], KeySHA256: lc.JournalKey, OK: f.JournalOK, Note: f.JournalNote}
				d.Leaves = append(d.Leaves, l)
			}
		}
		for _, row := range lc.Messages {
			md := MessageDossier{MsID: row["ms_id"], Hash: row["message_hash"]}
			rebuild(&md, row)
			d.RenewalMessages = append(d.RenewalMessages, md)
			d.Leaves = append(d.Leaves, w.leafDossier(ctx, row["ms_id"], "renewal_emission", leafv.Emission, leafv.EmissionFields, row, row["emission_leaf"], row["emission_tree"], row["emission_index"]))
			if row["delivery_leaf"] != "" {
				d.Leaves = append(d.Leaves, w.leafDossier(ctx, row["ms_id"], "renewal_delivery", leafv.Delivery, leafv.DeliveryFields, row, row["delivery_leaf"], row["delivery_tree"], row["delivery_index"]))
			}
		}
	}
	return d, nil
}

func (w *Workspace) leafDossier(ctx context.Context, msID, kind, prefix string, fields []string, facts map[string]string, hash, tree, index string) LeafDossier {
	b := w.Bundle
	values := leafv.Values(fields, facts)
	l := LeafDossier{Kind: kind, Prefix: prefix, Fields: fields, Values: values, Preimage: leafv.Preimage(prefix, values), Hash: hash, Tree: tree}
	l.Recomputed = leafv.Hash(prefix, values)
	l.HashOK = l.Recomputed == hash
	l.Index, _ = strconv.Atoi(index)
	t := b.Trees[tree]
	if t == nil {
		l.Error = "arbre inconnu : " + tree
		return l
	}
	l.Stage, l.Seq, l.Root = t.Stage, t.Seq, t.Root
	all, err := b.LeavesOf(t)
	if err != nil {
		l.Error = err.Error()
		return l
	}
	l.LeafCount = len(all)
	l.RootRecomputed, _ = merklev.Root(all)
	l.Path, _ = merklev.Path(all, l.Index)
	l.Nodes, _ = merklev.Nodes(all, l.Index)
	l.PathOK = l.RootRecomputed == t.Root && merklev.Verify(hash, l.Path, t.Root)
	if t.Stage != "open" && t.Stage != "close" {
		prev := b.Trees[t.PrevTree]
		seq := 0
		if prev != nil {
			seq = prev.Seq
		} else if b.Opening != nil && t.PrevTree == b.Opening.Tree.Name {
			seq = 1
		}
		lv := []string{strconv.Itoa(seq), t.PrevRoot, t.PrevTSASHA}
		l.Link = &LinkDossier{PrevTree: t.PrevTree, PrevTreeSeq: seq, PrevRoot: t.PrevRoot, PrevTSASHA256: t.PrevTSASHA,
			Prefix: leafv.Link, Fields: leafv.LinkFields, Values: lv, Preimage: leafv.Preimage(leafv.Link, lv), Hash: all[0]}
	}
	if t.TSAFile != "" {
		tok := &TokenDossier{File: t.TSAFile}
		if data, err := b.ReadFile(t.TSAFile); err != nil {
			tok.Error = err.Error()
		} else {
			tok.SHA256, tok.Base64 = leafv.SHA256Hex(data), base64.StdEncoding.EncodeToString(data)
			if r, err := tsav.Verify(data, t.Root); err != nil {
				tok.Error = err.Error()
			} else {
				tok.Serial, tok.Time, tok.Signer, tok.Issuer, tok.HashAlgo, tok.Imprint = r.Serial, r.GenTime.Format(time.RFC3339), r.Signer, r.Issuer, r.HashAlgo, r.Imprint
				tok.CoversRoot, tok.SignatureOK, tok.SignatureNote, tok.ChainOK, tok.ChainNote, tok.Anchor = r.CoversHash, r.SignatureOK, r.SignatureNote, r.ChainOK, r.ChainNote, r.Anchor
			}
		}
		l.Token = tok
	}
	if t.StellarTx != "" {
		l.Stellar = &StellarDossier{Network: t.StellarNet, Tx: t.StellarTx, Ledger: t.StellarLedger, ExpectedMemo: t.Root, Time: t.StellarTime}
	}
	nodes := make([]VerifierNode, len(l.Path))
	for i, p := range l.Path {
		nodes[i] = VerifierNode{Level: i, Position: p.Position, SiblingHash: p.Hash}
	}
	l.Verifier = &VerifierBlock{LeafCount: len(all), RootHash: t.Root, Leaves: []VerifierLeaf{{EntityID: msID, EntityType: kind, LeafHash: hash, LeafIndex: l.Index, MerklePath: nodes}}}
	return l
}

// LeafRef is one leaf of an exported tree: its hash, and the line and
// fact it comes from, so that a reader goes from the tree to preuve.csv.
type LeafRef struct {
	Index int    `json:"index"`
	Hash  string `json:"hash"`
	MsID  string `json:"msId,omitempty"` // the line, for an emission, delivery or correction leaf
	Kind  string `json:"kind"`           // link, open, close, emission, delivery, correction
}

// RecordExport is the opening or closing leaf in clear: its facts and the
// exact text hashed.
type RecordExport struct {
	Kind     string   `json:"kind"`
	Tree     string   `json:"tree"`
	Prefix   string   `json:"prefix"`
	Fields   []string `json:"fields"`
	Values   []string `json:"values"`
	Preimage string   `json:"preimage"`
	Hash     string   `json:"hash"`
}

// TreeExport is one anchored tree with every leaf, for the export of a
// campaign's trees.
type TreeExport struct {
	Name           string    `json:"name"`
	Stage          string    `json:"stage"`
	Seq            int       `json:"seq"`
	LeafCount      int       `json:"leafCount"`
	Root           string    `json:"root"`
	RootRecomputed string    `json:"rootRecomputed"`
	PrevTree       string    `json:"prevTree,omitempty"`
	PrevRoot       string    `json:"prevRoot,omitempty"`
	PrevTSASHA256  string    `json:"prevTsaSha256,omitempty"`
	TSAFile        string    `json:"tsaFile,omitempty"`
	TSASHA256      string    `json:"tsaSha256,omitempty"`
	TSAProvider    string    `json:"tsaProvider,omitempty"`
	TSASerial      string    `json:"tsaSerial,omitempty"`
	TSATime        string    `json:"tsaTime,omitempty"`
	TSABase64      string    `json:"tsaBase64,omitempty"`
	StellarNetwork string    `json:"stellarNetwork,omitempty"`
	StellarTx      string    `json:"stellarTx,omitempty"`
	StellarLedger  int64     `json:"stellarLedger,omitempty"`
	Status         string    `json:"status,omitempty"`
	Leaves         []LeafRef `json:"leaves"` // by index; index 0 is the link leaf of an emission or delivery tree
	Error          string    `json:"error,omitempty"`
}

// TreesExport is the export of every tree of the campaign: the trees, their
// tokens and anchors, the opening and closing leaves in clear, and the
// hashes of the delivered files. The facts of each line (what produces an
// emission, delivery or correction leaf) stay in preuve.csv, named here by
// its hash; the technical dossier of a recipient carries them for one line.
type TreesExport struct {
	Tool        string            `json:"tool"`
	Version     string            `json:"version"`
	GeneratedAt time.Time         `json:"generatedAt"`
	Bundle      string            `json:"bundle"`
	Campaign    string            `json:"campaign"`
	Scope       string            `json:"scope"`
	Opening     *RecordExport     `json:"opening,omitempty"`
	Closing     *RecordExport     `json:"closing,omitempty"`
	Files       map[string]string `json:"files"` // delivered file → SHA-256
	Trees       []TreeExport      `json:"trees"`
	Rules       Rules             `json:"rules"`
}

// TreesExport assembles every tree of the campaign with its leaves, token
// and anchor, in the order of the tokens.
func (w *Workspace) TreesExport(ctx context.Context) (*TreesExport, error) {
	if w.Kind != Proof {
		return nil, ErrNotProof
	}
	b := w.Bundle
	// Which line and fact each leaf comes from.
	type origin struct{ msID, kind string }
	origins := map[string]map[int]origin{}
	note := func(tree, index, msID, kind string) {
		if tree == "" {
			return
		}
		i, err := strconv.Atoi(index)
		if err != nil {
			return
		}
		if origins[tree] == nil {
			origins[tree] = map[int]origin{}
		}
		origins[tree][i] = origin{msID, kind}
	}
	if err := b.ForEachRow(func(r bundle.Row) error {
		b.CheckRow(r)
		note(r["emission_tree"], r["emission_index"], r["ms_id"], "emission")
		if r["delivery_leaf"] != "" {
			note(r["delivery_tree"], r["delivery_index"], r["ms_id"], "delivery")
		}
		if r["correction_leaf"] != "" {
			note(r["correction_tree"], r["correction_index"], r["ms_id"], "correction")
		}
		return ctx.Err()
	}); err != nil {
		return nil, err
	}
	rules, _ := FormatRules()
	out := &TreesExport{Tool: Tool, Version: Version, GeneratedAt: time.Now(), Bundle: w.Path, Campaign: b.CampaignID(), Rules: rules, Files: map[string]string{},
		Scope: "Tous les arbres de la campagne avec leurs feuilles (empreintes), leurs jetons et leurs ancrages, les feuilles d'ouverture et de clôture en clair, et les empreintes des fichiers livrés. Les faits de chaque destinataire, qui produisent ses feuilles, sont dans preuve.csv (empreinte ci-dessous) ou dans le dossier technique du destinataire."}
	record := func(r *bundle.Record) *RecordExport {
		if r == nil {
			return nil
		}
		vals := leafv.Values(r.Fields, r.Facts)
		return &RecordExport{Kind: r.Kind, Tree: r.Tree.Name, Prefix: r.Prefix, Fields: r.Fields, Values: vals, Preimage: leafv.Preimage(r.Prefix, vals), Hash: r.LeafHash}
	}
	out.Opening, out.Closing = record(b.Opening), record(b.Closing)
	for _, name := range []string{"resultat.csv", "preuve.csv", "trees.csv", "rapport.pdf", "opening.json", "closing.json", "pieces.csv", "GUIDE-TECHNIQUE.md"} {
		if sha, _, err := fsx.HashFile(b.FS, name); err == nil {
			out.Files[name] = sha
		}
	}
	for _, t := range b.Trees {
		e := TreeExport{Name: t.Name, Stage: t.Stage, Seq: t.Seq, LeafCount: t.LeafCount, Root: t.Root, PrevTree: t.PrevTree, PrevRoot: t.PrevRoot, PrevTSASHA256: t.PrevTSASHA,
			TSAFile: t.TSAFile, TSASHA256: t.TSASHA, TSAProvider: t.TSAProvider, TSASerial: t.TSASerial, TSATime: t.TSATime,
			StellarNetwork: t.StellarNet, StellarTx: t.StellarTx, StellarLedger: t.StellarLedger, Status: t.Status}
		if leaves, err := b.LeavesOf(t); err != nil {
			e.Error = err.Error()
		} else {
			e.LeafCount = len(leaves)
			e.RootRecomputed, _ = merklev.Root(leaves)
			for i, h := range leaves {
				ref := LeafRef{Index: i, Hash: h, Kind: t.Stage}
				if o, ok := origins[t.Name][i]; ok {
					ref.MsID, ref.Kind = o.msID, o.kind
				} else if i == 0 && (t.Stage == "emission" || t.Stage == "delivery") {
					ref.Kind = "link"
				}
				e.Leaves = append(e.Leaves, ref)
			}
		}
		if t.TSAFile != "" {
			if data, err := b.ReadFile(t.TSAFile); err == nil {
				e.TSABase64 = base64.StdEncoding.EncodeToString(data)
				if e.TSASHA256 == "" {
					e.TSASHA256 = leafv.SHA256Hex(data)
				}
			}
		}
		out.Trees = append(out.Trees, e)
	}
	sort.Slice(out.Trees, func(i, j int) bool {
		if out.Trees[i].TSATime != out.Trees[j].TSATime {
			return out.Trees[i].TSATime < out.Trees[j].TSATime
		}
		return out.Trees[i].Seq < out.Trees[j].Seq
	})
	if len(out.Trees) == 0 {
		return nil, errors.New("aucun arbre")
	}
	return out, nil
}
