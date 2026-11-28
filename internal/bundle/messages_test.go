package bundle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/msgv"
)

// folder lays out a bundle directory with the messages archive unzipped in
// it: one message with a detached attachment, one delivered exact.
func folder(t *testing.T) (b *Bundle, withPiece, exact Row) {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{MessagesDir, PiecesDir, ReceivedDir} {
		os.MkdirAll(filepath.Join(dir, d), 0o755)
	}
	piece := []byte("%PDF-1.7 avis 12")
	sha := leafv.SHA256Hex(piece)
	os.WriteFile(filepath.Join(dir, PiecesDir, sha), piece, 0o644)
	head := func(id, to string) string {
		return "From: avis@exemple.fr\r\nTo: " + to + "\r\nMessage-ID: <" + id + "@exemple.fr>\r\nX-MailStone-Campaign: ae06e196-f4cf\r\nX-MailStone-Id: " + id + "\r\n"
	}
	part := "Content-Type: multipart/mixed; boundary=\"b\"\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nBonjour\r\n\r\n--b\r\n" +
		"Content-Disposition: attachment; filename=\"avis-012.pdf\"\r\n\r\n"
	stored := head("ae06e196-0000012", "m.durand@exemple.fr") + part + msgv.MarkerPrefix + sha + " 16\r\n--b--\r\n"
	full := head("ae06e196-0000012", "m.durand@exemple.fr") + part + string(msgv.Encode(piece)) + "--b--\r\n"
	os.WriteFile(filepath.Join(dir, MessagesDir, "ae06e196-0000012.eml.sans-pieces"), []byte(stored), 0o644)
	plain := head("ae06e196-0000013", "c.martin@exemple.fr") + "\r\nBonjour\r\n"
	os.WriteFile(filepath.Join(dir, MessagesDir, "ae06e196-0000013.eml"), []byte(plain), 0o644)

	withPiece = Row{"ms_id": "ae06e196-0000012", "campaign_id": "ae06e196-f4cf", "recipient_email": "m.durand@exemple.fr",
		"message_id": "ae06e196-0000012@exemple.fr", "message_hash": leafv.SHA256Hex([]byte(full)),
		"attachments_hash": msgv.AttachmentsHash([]msgv.Piece{{Name: "avis-012.pdf", SHA256: sha}})}
	exact = Row{"ms_id": "ae06e196-0000013", "campaign_id": "ae06e196-f4cf", "recipient_email": "c.martin@exemple.fr",
		"message_id": "ae06e196-0000013@exemple.fr", "message_hash": leafv.SHA256Hex([]byte(plain)), "attachments_hash": "none"}
	b = &Bundle{Dir: dir}
	b.MessagesRoot = b.FindMessages("")
	return b, withPiece, exact
}

func TestMessageRebuiltAndBoundToItsRow(t *testing.T) {
	b, withPiece, exact := folder(t)
	if b.MessagesRoot != b.Dir {
		t.Fatalf("the messages unzipped in the bundle were not found (%q)", b.MessagesRoot)
	}
	for _, row := range []Row{withPiece, exact} {
		m, err := b.Message(row)
		if err != nil || !m.OK() || m.SHA256 != row["message_hash"] {
			t.Fatalf("%s: %v %+v", row["ms_id"], err, m)
		}
	}
	// The same message under another line's proof: every binding fails.
	other := Row{}
	for k, v := range withPiece {
		other[k] = v
	}
	other["recipient_email"], other["message_hash"], other["attachments_hash"] = "autre@exemple.fr", strings.Repeat("0", 64), "none"
	m, err := b.Message(other)
	if err != nil || len(m.Problems) != 3 {
		t.Fatalf("expected the hash, the recipient and the attachments to differ: %v %+v", err, m)
	}
	// A line whose message was not delivered.
	if _, err := b.Message(Row{"ms_id": "ae06e196-0000099"}); err != ErrNoMessage {
		t.Fatalf("missing message: %v", err)
	}
}

func TestFileHashesLeaveMessagesAndPiecesOut(t *testing.T) {
	b, _, _ := folder(t)
	os.WriteFile(filepath.Join(b.Dir, "preuve.csv"), []byte("abc"), 0o644)
	os.WriteFile(filepath.Join(b.Dir, ReceivedDir, "input.csv"), []byte("a;b"), 0o644)
	files, err := b.FileHashes()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Name != "preuve.csv" || files[1].Name != "recu/input.csv" {
		t.Fatalf("files %+v", files)
	}
}

func TestReceivedFilesAgainstTheOpeningLeaf(t *testing.T) {
	b, _, _ := folder(t)
	input, html := []byte("ref;email\r\nA1;a@b.fr\r\n"), []byte("<p>Bonjour</p>")
	os.WriteFile(filepath.Join(b.Dir, ReceivedDir, "input.csv"), input, 0o644)
	os.WriteFile(filepath.Join(b.Dir, ReceivedDir, "template.html"), html, 0o644) // no text template
	sha := leafv.SHA256Hex([]byte("%PDF-1.7 avis 12"))
	os.WriteFile(filepath.Join(b.Dir, "pieces.csv"), []byte("sha256;nom;taille\r\n"+sha+";avis-012.pdf;16\r\n"), 0o644)
	b.Opening = &Record{Facts: map[string]string{"input_sha256": leafv.SHA256Hex(input), "html_sha256": leafv.SHA256Hex(html),
		"text_sha256": leafv.SHA256Hex(nil), "attachments_manifest_sha256": leafv.SHA256Hex([]byte(sha + "\tavis-012.pdf\n"))}}
	rep := &Report{}
	if b.checkReceived(rep); !rep.ReceivedChecked || !rep.ReceivedOK {
		t.Fatalf("received files should match: %v", rep.Problems)
	}
	os.WriteFile(filepath.Join(b.Dir, ReceivedDir, "input.csv"), append(input, "A2;c@d.fr\r\n"...), 0o644)
	rep = &Report{}
	if b.checkReceived(rep); rep.ReceivedOK || len(rep.Problems) != 1 {
		t.Fatalf("a changed input file must be reported: %v", rep.Problems)
	}
}
