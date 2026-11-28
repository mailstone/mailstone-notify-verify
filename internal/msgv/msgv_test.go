package msgv

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// message returns a message as the engine composes it (exact) and as the
// messages archive delivers it (attachment bodies replaced by a marker).
func message(pieces map[string][]byte, order []string) (exact, stored []byte) {
	head := "From: avis@exemple.fr\r\nTo: m.durand@exemple.fr\r\nSubject: Avis\r\nMessage-ID: <ae06e196.ae06e196-0000012.a1b2c3@exemple.fr>\r\n" +
		"MIME-Version: 1.0\r\nX-MailStone-Campaign: ae06e196-f4cf-4915-8f6a-9c60a081dec7\r\nX-MailStone-Id: ae06e196-0000012\r\n" +
		"Content-Type: multipart/mixed; boundary=\"=_msn_mixed_ae06e196-0000012\"\r\n\r\n--=_msn_mixed_ae06e196-0000012\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nBonjour\r\n"
	var e, s bytes.Buffer
	e.WriteString(head)
	s.WriteString(head)
	for _, name := range order {
		part := "\r\n--=_msn_mixed_ae06e196-0000012\r\nContent-Type: application/pdf; name=\"" + name + "\"\r\nContent-Transfer-Encoding: base64\r\n" +
			"Content-Disposition: attachment; filename=\"" + name + "\"\r\n\r\n"
		e.WriteString(part)
		s.WriteString(part)
		e.Write(Encode(pieces[name]))
		s.WriteString(MarkerPrefix + sha(pieces[name]) + " " + itoa(len(pieces[name])) + "\r\n")
	}
	e.WriteString("--=_msn_mixed_ae06e196-0000012--\r\n")
	s.WriteString("--=_msn_mixed_ae06e196-0000012--\r\n")
	return e.Bytes(), s.Bytes()
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestEncodeLineLengths(t *testing.T) {
	for _, n := range []int{0, 1, 56, 57, 58, 114, 115, 300} {
		enc := string(Encode(bytes.Repeat([]byte{0xA5}, n)))
		if !strings.HasSuffix(enc, "\r\n") {
			t.Fatalf("%d bytes: no final CRLF", n)
		}
		lines := strings.Split(strings.TrimSuffix(enc, "\r\n"), "\r\n")
		for i, l := range lines {
			if len(l) > 76 || (i < len(lines)-1 && len(l) != 76) {
				t.Fatalf("%d bytes: line %d has %d characters", n, i, len(l))
			}
		}
	}
}

func TestRebuildInspectAndAttachmentsHash(t *testing.T) {
	pieces := map[string][]byte{"conditions.pdf": bytes.Repeat([]byte("%PDF common "), 40), "avis-012.pdf": []byte("%PDF-1.7 avis 12")}
	order := []string{"conditions.pdf", "avis-012.pdf"}
	exact, stored := message(pieces, order)
	dir := t.TempDir()
	for _, p := range pieces {
		os.WriteFile(filepath.Join(dir, sha(p)), p, 0o644)
	}
	store := &Pieces{FS: os.DirFS(dir), Budget: 1 << 20}
	got, err := Rebuild(stored, store.Encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, exact) {
		t.Fatal("the rebuilt message is not the exact message")
	}
	// A second run takes the encoded attachments from the cache: same bytes.
	if again, err := Rebuild(stored, store.Encoded); err != nil || !bytes.Equal(again, exact) {
		t.Fatal("rebuild from the cache differs", err)
	}
	in := Inspect(stored)
	if in.To != "m.durand@exemple.fr" || in.MsID != "ae06e196-0000012" || in.Campaign != "ae06e196-f4cf-4915-8f6a-9c60a081dec7" ||
		in.MessageID != "ae06e196.ae06e196-0000012.a1b2c3@exemple.fr" {
		t.Fatalf("headers %+v", in)
	}
	if len(in.Pieces) != 2 || in.Pieces[0].Name != "conditions.pdf" || in.Pieces[1].SHA256 != sha(pieces["avis-012.pdf"]) || in.Pieces[1].Size != 16 {
		t.Fatalf("pieces %+v", in.Pieces)
	}
	want := sha([]byte("conditions.pdf\t" + sha(pieces["conditions.pdf"]) + "\n" + "avis-012.pdf\t" + sha(pieces["avis-012.pdf"]) + "\n"))
	if AttachmentsHash(in.Pieces) != want || AttachmentsHash(nil) != "none" {
		t.Fatal("attachments_hash")
	}
	// A message without attachment is delivered exact: returned unchanged.
	plain := []byte("From: a@b.fr\r\nTo: c@d.fr\r\n\r\nBonjour\r\n")
	if same, err := Rebuild(plain, store.Encoded); err != nil || !bytes.Equal(same, plain) {
		t.Fatal("a message without marker must come back unchanged", err)
	}
}

func TestRebuildRefusesAForeignPiece(t *testing.T) {
	pieces := map[string][]byte{"avis.pdf": []byte("%PDF-1.7 avis")}
	_, stored := message(pieces, []string{"avis.pdf"})
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, sha(pieces["avis.pdf"])), []byte("%PDF-1.7 autre contenu"), 0o644)
	if _, err := Rebuild(stored, (&Pieces{FS: os.DirFS(dir)}).Encoded); err == nil {
		t.Fatal("a file in pieces/ that does not match its name must be refused")
	}
	if _, err := Rebuild(stored, (&Pieces{FS: os.DirFS(t.TempDir())}).Encoded); err == nil {
		t.Fatal("a missing attachment must be an error")
	}
}

func TestInspectDecodesAnAccentedFileName(t *testing.T) {
	stored := []byte("To: a@b.fr\r\n\r\nContent-Disposition: attachment; filename=\"=?utf-8?q?relev=C3=A9.pdf?=\"\r\n\r\n" + MarkerPrefix + strings.Repeat("ab", 32) + " 12\r\n")
	if in := Inspect(stored); len(in.Pieces) != 1 || in.Pieces[0].Name != "relevé.pdf" {
		t.Fatalf("pieces %+v", in.Pieces)
	}
}

func TestInspectReadsInlineImagesInMessageOrder(t *testing.T) {
	logo, doc := []byte("\x89PNG fake logo"), []byte("%PDF-1.7 doc")
	stored := []byte("To: a@b.fr\r\nX-MailStone-Id: ae06e196-0000012\r\n\r\n" +
		"Content-Type: multipart/related; boundary=\"=_msn_rel_ae06e196-0000012\"; type=\"multipart/alternative\"\r\n\r\n" +
		"--=_msn_rel_ae06e196-0000012\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n<img src=\"cid:logo.png@ae06e196-0000012.exemple.fr\">\r\n" +
		"--=_msn_rel_ae06e196-0000012\r\nContent-Type: image/png; name=\"logo.png\"\r\nContent-Transfer-Encoding: base64\r\n" +
		"Content-ID: <logo.png@ae06e196-0000012.exemple.fr>\r\nContent-Disposition: inline; filename=\"logo.png\"\r\n\r\n" +
		MarkerPrefix + sha(logo) + " " + itoa(len(logo)) + "\r\n--=_msn_rel_ae06e196-0000012--\r\n" +
		"\r\n--=_msn_mixed_ae06e196-0000012\r\nContent-Type: application/pdf; name=\"doc.pdf\"\r\nContent-Transfer-Encoding: base64\r\n" +
		"Content-Disposition: attachment; filename=\"doc.pdf\"\r\n\r\n" + MarkerPrefix + sha(doc) + " " + itoa(len(doc)) + "\r\n")
	in := Inspect(stored)
	if len(in.Pieces) != 2 || !in.Pieces[0].Inline || in.Pieces[0].Name != "logo.png" || in.Pieces[0].SHA256 != sha(logo) ||
		in.Pieces[1].Inline || in.Pieces[1].Name != "doc.pdf" {
		t.Fatalf("pieces %+v", in.Pieces)
	}
	// The inline image counts in attachments_hash like any piece, in message order.
	if AttachmentsHash(in.Pieces) != sha([]byte("logo.png\t"+sha(logo)+"\ndoc.pdf\t"+sha(doc)+"\n")) {
		t.Fatal("attachments_hash must cover the inline image first")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, sha(logo)), logo, 0o644)
	os.WriteFile(filepath.Join(dir, sha(doc)), doc, 0o644)
	if raw, err := Rebuild(stored, (&Pieces{FS: os.DirFS(dir), Budget: 1 << 20}).Encoded); err != nil || !bytes.Contains(raw, Encode(logo)) {
		t.Fatal("the inline image must be rebuilt from pieces/", err)
	}
}
