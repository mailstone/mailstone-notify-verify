// Package msgv rebuilds the exact bytes of a message from the form it is
// delivered in (messages/ and pieces/ of the messages archive) and reads
// from it what binds it to its line of the proof file.
package msgv

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io/fs"
	"mime"
	"strconv"
	"strings"

	"github.com/mailstone/mailstone-notify-verify/internal/fsx"
)

// MarkerPrefix starts the line that stands for an attachment body in a
// message delivered with detached attachments: "<sha256> <size>" follows.
const MarkerPrefix = "X-MailStone-Blob: "

// Piece is one file carried by a message, in the order of the message: a
// document attached (Content-Disposition: attachment) or an image displayed
// in the body (Content-Disposition: inline, referenced by its Content-ID).
type Piece struct {
	Name   string
	SHA256 string
	Size   int64
	Inline bool
}

// Info is what a message says about itself.
type Info struct {
	To, MessageID, MsID, Campaign string
	Pieces                        []Piece
}

// Encode returns data in base64, 76 characters per line, CRLF after every
// line including the last: the encoding of an attachment body in a message.
func Encode(data []byte) []byte {
	enc := base64.StdEncoding.EncodeToString(data)
	var b bytes.Buffer
	b.Grow(len(enc) + len(enc)/76*2 + 2)
	for len(enc) > 76 {
		b.WriteString(enc[:76])
		b.WriteString("\r\n")
		enc = enc[76:]
	}
	b.WriteString(enc)
	b.WriteString("\r\n")
	return b.Bytes()
}

// Rebuild returns the exact message: every marker line of the stored form is
// replaced by the encoded body of the attachment it names. A message stored
// without marker is returned unchanged.
func Rebuild(stored []byte, encoded func(sha string, size int64) ([]byte, error)) ([]byte, error) {
	var out bytes.Buffer
	out.Grow(len(stored))
	rest := stored
	for len(rest) > 0 {
		i := bytes.IndexByte(rest, '\n')
		var line []byte
		if i < 0 {
			line, rest = rest, nil
		} else {
			line, rest = rest[:i+1], rest[i+1:]
		}
		if !bytes.HasPrefix(line, []byte(MarkerPrefix)) {
			out.Write(line)
			continue
		}
		sha, size, err := parseMarker(line)
		if err != nil {
			return nil, err
		}
		body, err := encoded(sha, size)
		if err != nil {
			return nil, err
		}
		out.Write(body)
	}
	return out.Bytes(), nil
}

func parseMarker(line []byte) (string, int64, error) {
	fields := strings.Fields(strings.TrimPrefix(strings.TrimRight(string(line), "\r\n"), MarkerPrefix))
	if len(fields) != 2 {
		return "", 0, fmt.Errorf("malformed attachment marker %q", strings.TrimRight(string(line), "\r\n"))
	}
	size, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return "", 0, fmt.Errorf("malformed attachment marker %q", strings.TrimRight(string(line), "\r\n"))
	}
	return fields[0], size, nil
}

// Inspect reads the top headers of a stored message and its pieces (name
// and disposition from the part's Content-Disposition, hash and size from
// its marker).
func Inspect(stored []byte) Info {
	var in Info
	header, name, inline := true, "", false
	dec := new(mime.WordDecoder)
	for _, raw := range strings.Split(string(stored), "\n") {
		line := strings.TrimRight(raw, "\r")
		if header {
			switch {
			case line == "":
				header = false
			case strings.HasPrefix(line, "To: "):
				in.To = line[len("To: "):]
			case strings.HasPrefix(line, "Message-ID: "):
				in.MessageID = strings.Trim(line[len("Message-ID: "):], "<>")
			case strings.HasPrefix(line, "X-MailStone-Id: "):
				in.MsID = line[len("X-MailStone-Id: "):]
			case strings.HasPrefix(line, "X-MailStone-Campaign: "):
				in.Campaign = line[len("X-MailStone-Campaign: "):]
			}
			continue
		}
		const attached, displayed = `Content-Disposition: attachment; filename="`, `Content-Disposition: inline; filename="`
		if strings.HasPrefix(line, attached) || strings.HasPrefix(line, displayed) {
			inline = strings.HasPrefix(line, displayed)
			name = strings.TrimSuffix(line[strings.Index(line, `filename="`)+len(`filename="`):], `"`)
			if d, err := dec.DecodeHeader(name); err == nil {
				name = d
			}
			continue
		}
		if strings.HasPrefix(line, MarkerPrefix) {
			if sha, size, err := parseMarker([]byte(line)); err == nil {
				in.Pieces = append(in.Pieces, Piece{Name: name, SHA256: sha, Size: size, Inline: inline})
			}
		}
	}
	return in
}

// AttachmentsHash recomputes the attachments_hash of a line: the SHA-256 of
// one "name<TAB>sha256<LF>" per attachment, in the order of the message, or
// "none" without attachment.
func AttachmentsHash(pieces []Piece) string {
	if len(pieces) == 0 {
		return "none"
	}
	var b strings.Builder
	for _, p := range pieces {
		b.WriteString(p.Name + "\t" + p.SHA256 + "\n")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// Pieces reads attachments from a pieces/ folder (a folder on disk or the
// one inside the archive), checks each against the hash and size its
// message names, and keeps the encoded form of the ones shared by many
// messages (up to Budget bytes).
type Pieces struct {
	FS     fs.FS
	Budget int
	cache  map[string][]byte
	used   int
}

// Encoded returns the encoded body of the attachment sha.
func (p *Pieces) Encoded(sha string, size int64) ([]byte, error) {
	if b, ok := p.cache[sha]; ok {
		return b, nil
	}
	data, err := fsx.ReadFile(p.FS, sha)
	if err != nil {
		return nil, fmt.Errorf("attachment %s: %w", sha, err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != sha || int64(len(data)) != size {
		return nil, fmt.Errorf("attachment %s: the file in pieces/ does not match the hash and size its message names", sha)
	}
	enc := Encode(data)
	if p.used+len(enc) <= p.Budget {
		if p.cache == nil {
			p.cache = map[string][]byte{}
		}
		p.cache[sha] = enc
		p.used += len(enc)
	}
	return enc, nil
}
