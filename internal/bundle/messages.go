package bundle

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/mailstone/mailstone-notify-verify/internal/fsx"
	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/msgv"
)

// Names of the messages archive, once unzipped.
const (
	MessagesDir = "messages"
	PiecesDir   = "pieces"
	ReceivedDir = "recu"
	exactExt    = ".eml"
	detachedExt = ".eml.sans-pieces"
)

// ErrNoMessage: the messages archive holds no message for this line.
var ErrNoMessage = errors.New("message absent from the messages archive")

// Message is the message of one line, rebuilt and compared with its row.
type Message struct {
	Source   string // the delivered file, relative to the messages root
	Raw      []byte // the exact message, as handed to the relay
	SHA256   string
	Info     msgv.Info
	Problems []string
}

// OK reports whether the message matches its row.
func (m *Message) OK() bool { return len(m.Problems) == 0 }

// FindMessages returns where messages/ is: the folder given (the unzipped
// messages archive), else the deliverable itself when it holds the
// messages, else nil.
func (b *Bundle) FindMessages(dir string) fs.FS {
	if dir != "" {
		if f := os.DirFS(dir); fsx.Exists(f, MessagesDir) {
			return f
		}
		return nil
	}
	if fsx.Exists(b.FS, MessagesDir) {
		return b.FS
	}
	return nil
}

// Piece returns the bytes of an attachment of the messages archive, by its
// hash, as stored (not checked here: Pieces.Encoded does when a message is
// rebuilt).
func (b *Bundle) Piece(sha string) ([]byte, error) {
	if b.Messages == nil {
		return nil, ErrNoMessage
	}
	return fsx.ReadFile(b.Messages, PiecesDir+"/"+sha)
}

// Message rebuilds the message of row from the messages archive and checks
// what binds it to the row: message_hash over the exact bytes, then the
// recipient, the identifiers and attachments_hash as the message states them.
func (b *Bundle) Message(row Row) (*Message, error) {
	if b.Messages == nil {
		return nil, ErrNoMessage
	}
	if b.pieces == nil {
		sub, err := fs.Sub(b.Messages, PiecesDir)
		if err != nil {
			return nil, err
		}
		b.pieces = &msgv.Pieces{FS: sub, Budget: 256 << 20}
	}
	var stored []byte
	m := &Message{}
	for _, ext := range []string{exactExt, detachedExt} {
		rel := MessagesDir + "/" + row["ms_id"] + ext
		data, err := fsx.ReadFile(b.Messages, rel)
		if err == nil {
			stored, m.Source = data, rel
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	if m.Source == "" {
		return nil, ErrNoMessage
	}
	raw, err := msgv.Rebuild(stored, b.pieces.Encoded)
	if err != nil {
		return nil, err
	}
	m.Raw, m.SHA256, m.Info = raw, leafv.SHA256Hex(raw), msgv.Inspect(stored)
	if m.SHA256 != row["message_hash"] {
		m.Problems = append(m.Problems, "the SHA-256 of the message differs from message_hash")
	}
	for _, c := range []struct{ what, got, want string }{
		{"recipient (To)", m.Info.To, row["recipient_email"]},
		{"Message-ID", m.Info.MessageID, row["message_id"]},
		{"X-MailStone-Id", m.Info.MsID, row["ms_id"]},
		{"X-MailStone-Campaign", m.Info.Campaign, row["campaign_id"]},
	} {
		if c.got != c.want {
			m.Problems = append(m.Problems, fmt.Sprintf("%s of the message is %q, the proof file says %q", c.what, c.got, c.want))
		}
	}
	if msgv.AttachmentsHash(m.Info.Pieces) != row["attachments_hash"] {
		m.Problems = append(m.Problems, "the attachments of the message do not recompute attachments_hash")
	}
	return m, nil
}

// checkReceived compares the files of recu/ and pieces.csv with what the
// opening leaf sealed before the first message left.
func (b *Bundle) checkReceived(rep *Report) {
	if !fsx.Exists(b.Messages, ReceivedDir+"/input.csv") {
		return
	}
	rep.ReceivedChecked = true
	before := len(rep.Problems)
	for file, key := range map[string]string{"input.csv": "input_sha256", "template.html": "html_sha256", "template.txt": "text_sha256"} {
		got, _, err := fsx.HashFile(b.Messages, ReceivedDir+"/"+file)
		if err != nil {
			if !(errors.Is(err, fs.ErrNotExist) && file == "template.txt") { // no text template: the leaf carries the hash of nothing
				rep.problem("%s/%s: %v", ReceivedDir, file, err)
				continue
			}
			got = leafv.SHA256Hex(nil)
		}
		if got != b.Opening.Facts[key] {
			rep.problem("%s/%s is not the file the opening leaf sealed (%s)", ReceivedDir, file, key)
		}
	}
	if manifest, err := b.piecesManifest(); err != nil {
		rep.problem("pieces.csv: %v", err)
	} else if manifest != b.Opening.Facts["attachments_manifest_sha256"] {
		rep.problem("pieces.csv does not recompute the attachments manifest of the opening leaf")
	}
	rep.ReceivedOK = len(rep.Problems) == before
}

// checkReceivedSMS compares the files of recu/ of a campaign sent by SMS
// (the list and the text template) with what the opening leaf sealed. They
// are in the proof archive itself: an SMS has no messages archive.
func (b *Bundle) checkReceivedSMS(rep *Report) {
	if !fsx.Exists(b.FS, ReceivedDir+"/input.csv") {
		return
	}
	rep.ReceivedChecked = true
	before := len(rep.Problems)
	for _, c := range [][2]string{{"input.csv", "input_sha256"}, {"template.txt", "text_sha256"}} {
		got, _, err := fsx.HashFile(b.FS, ReceivedDir+"/"+c[0])
		if err != nil {
			rep.problem("%s/%s: %v", ReceivedDir, c[0], err)
			continue
		}
		if got != b.Opening.Facts[c[1]] {
			rep.problem("%s/%s is not the file the opening leaf sealed (%s)", ReceivedDir, c[0], c[1])
		}
	}
	rep.ReceivedOK = len(rep.Problems) == before
}

// piecesManifest recomputes the attachments manifest of the opening leaf
// from pieces.csv: one "sha256<TAB>name<LF>" per attachment, sorted by hash.
func (b *Bundle) piecesManifest() (string, error) {
	f, err := b.Messages.Open("pieces.csv")
	if err != nil {
		return "", err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = ';'
	recs, err := r.ReadAll()
	if err != nil {
		return "", err
	}
	var lines []string
	for _, rec := range recs[min(1, len(recs)):] {
		if len(rec) >= 2 {
			lines = append(lines, rec[0]+"\t"+rec[1]+"\n")
		}
	}
	if len(lines) == 0 {
		return "none", nil
	}
	sort.Strings(lines)
	return leafv.SHA256Hex([]byte(strings.Join(lines, ""))), nil
}
