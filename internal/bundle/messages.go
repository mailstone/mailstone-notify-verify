package bundle

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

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

// FindMessages returns the folder holding messages/: the one given (the
// unzipped messages archive), else the bundle itself when the archive was
// unzipped into it, else "".
func (b *Bundle) FindMessages(dir string) string {
	for _, d := range []string{dir, b.Dir} {
		if d == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(d, MessagesDir)); err == nil && info.IsDir() {
			return d
		}
	}
	return ""
}

// Message rebuilds the message of row from the messages archive and checks
// what binds it to the row: message_hash over the exact bytes, then the
// recipient, the identifiers and attachments_hash as the message states them.
func (b *Bundle) Message(row Row) (*Message, error) {
	if b.pieces == nil {
		b.pieces = &msgv.Pieces{Dir: filepath.Join(b.MessagesRoot, PiecesDir), Budget: 256 << 20}
	}
	var stored []byte
	m := &Message{}
	for _, ext := range []string{exactExt, detachedExt} {
		rel := filepath.Join(MessagesDir, row["ms_id"]+ext)
		data, err := os.ReadFile(filepath.Join(b.MessagesRoot, rel))
		if err == nil {
			stored, m.Source = data, filepath.ToSlash(rel)
			break
		}
		if !os.IsNotExist(err) {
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
	dir := filepath.Join(b.MessagesRoot, ReceivedDir)
	if _, err := os.Stat(filepath.Join(dir, "input.csv")); err != nil {
		return
	}
	rep.ReceivedChecked = true
	before := len(rep.Problems)
	for file, key := range map[string]string{"input.csv": "input_sha256", "template.html": "html_sha256", "template.txt": "text_sha256"} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil && !(os.IsNotExist(err) && file == "template.txt") { // no text template: the leaf carries the hash of nothing
			rep.problem("%s/%s: %v", ReceivedDir, file, err)
			continue
		}
		if leafv.SHA256Hex(data) != b.Opening.Facts[key] {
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

// piecesManifest recomputes the attachments manifest of the opening leaf
// from pieces.csv: one "sha256<TAB>name<LF>" per attachment, sorted by hash.
func (b *Bundle) piecesManifest() (string, error) {
	f, err := os.Open(filepath.Join(b.MessagesRoot, "pieces.csv"))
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
