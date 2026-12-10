package bundle

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/moav"
)

// AttestationsFormat names a file of attestations: what the issuer saves once
// their file of fingerprints is opened with their key. For each code the
// network produced, it gives the link, the identity the network signed, the
// verification fingerprint and the signature of the group on both. Nothing in
// it is sealed any more: the attestations are checked without any key.
const AttestationsFormat = "mailstone-notify/fingerprint-attestations/v1"

// AttestationsSource is a file of attestations given with the deliverable.
type AttestationsSource struct {
	Name string
	Open func() (io.ReadCloser, error)
	// CSV: the file is the readable file of fingerprints the issuer loads
	// into their system, whose last two columns are the link and the
	// signature of the group. It names no identity: the one of the deposit
	// leaf of the link is the one the signature is checked for.
	CSV bool
}

// FingerprintsCSVColumns end the heading of the readable file of
// fingerprints, whatever the language of its other columns.
const FingerprintsCSVColumns = ";link_id;attestation"

// IsFingerprintsCSV tells whether the first bytes of a file are those of the
// readable file of fingerprints, attestations included.
func IsFingerprintsCSV(head []byte) bool {
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	line, _, _ := bytes.Cut(head, []byte("\n"))
	return bytes.HasSuffix(bytes.TrimRight(line, "\r"), []byte(FingerprintsCSVColumns))
}

// IsFingerprintsPath tells whether the file at path is one the verifier
// checks the fingerprints of the issuer with: the file of attestations, or
// the readable file of fingerprints.
func IsFingerprintsPath(path string) bool {
	open := func() (io.ReadCloser, error) { return os.Open(path) }
	return isAttestationsFile(open) || isFingerprintsCSV(open)
}

func isFingerprintsCSV(open func() (io.ReadCloser, error)) bool {
	f, err := open()
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	return IsFingerprintsCSV(head[:n])
}

// readFingerprintsCSV reads the readable file of fingerprints: line,
// reference, recipient, fingerprint, state, link, attestation.
func readFingerprintsCSV(r io.Reader, line func(AttestationLine)) error {
	cr := csv.NewReader(bufio.NewReader(r))
	cr.Comma, cr.FieldsPerRecord, cr.LazyQuotes = ';', -1, true
	if _, err := cr.Read(); err != nil {
		return err
	}
	for row := 2; ; row++ {
		rec, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if len(rec) != 7 {
			return fmt.Errorf("row %d has %d columns, 7 are expected", row, len(rec))
		}
		n, _ := strconv.Atoi(rec[0])
		line(AttestationLine{Line: n, Fingerprint: rec[3], LinkID: rec[5], Attestation: rec[6]})
	}
}

// AttestationLine is one line of a file of attestations.
type AttestationLine struct {
	Line        int    `json:"line"`
	LinkID      string `json:"link_id"`
	Identity    string `json:"identity"`
	Fingerprint string `json:"fingerprint"`
	Attestation string `json:"attestation"`
	Revoked     bool   `json:"revoked"`
}

// attestationsHead is what a file of attestations says before its lines.
type attestationsHead struct {
	Format     string
	CampaignID string
	GroupKey   string
}

// IsAttestations tells whether the first bytes of a JSON file are those of a
// file of attestations.
func IsAttestations(head []byte) bool {
	return bytes.Contains(head, []byte(`"`+AttestationsFormat+`"`))
}

// FindAttestations returns the files of attestations to verify. When paths
// are given, each must be one. Otherwise they are looked for where the issuer
// would have put them: in the deliverable itself, and beside it (dir is the
// folder that holds the archive, "" for none).
func (b *Bundle) FindAttestations(paths []string, dir string) ([]AttestationsSource, error) {
	var out []AttestationsSource
	if len(paths) > 0 {
		for _, p := range paths {
			open := func() (io.ReadCloser, error) { return os.Open(p) }
			switch {
			case isAttestationsFile(open):
				out = append(out, AttestationsSource{Name: filepath.Base(p), Open: open})
			case isFingerprintsCSV(open):
				out = append(out, AttestationsSource{Name: filepath.Base(p), Open: open, CSV: true})
			default:
				return nil, fmt.Errorf("%s is neither a file of attestations (%s) nor the readable file of fingerprints of the issuer", p, AttestationsFormat)
			}
		}
		return out, nil
	}
	look := func(fsys fs.FS) {
		entries, err := fs.ReadDir(fsys, ".")
		if err != nil {
			return
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() {
				continue
			}
			open := func() (io.ReadCloser, error) { return fsys.Open(name) }
			switch lower := strings.ToLower(name); {
			case strings.HasSuffix(lower, ".json") && isAttestationsFile(open):
				out = append(out, AttestationsSource{Name: name, Open: open})
			case strings.HasSuffix(lower, ".csv") && isFingerprintsCSV(open):
				out = append(out, AttestationsSource{Name: name, Open: open, CSV: true})
			}
		}
	}
	look(b.FS)
	if dir != "" {
		look(os.DirFS(dir))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func isAttestationsFile(open func() (io.ReadCloser, error)) bool {
	f, err := open()
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	return IsAttestations(head[:n])
}

// readAttestations reads a file of attestations as a stream: a campaign may
// hold hundreds of thousands of lines. The fields before "lines" are handed
// to head, which may refuse the file; then each line goes to line.
func readAttestations(r io.Reader, head func(attestationsHead) error, line func(AttestationLine)) error {
	dec := json.NewDecoder(r)
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return fmt.Errorf("not a JSON object")
	}
	var h attestationsHead
	seen := false
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := t.(string)
		switch key {
		case "format":
			err = dec.Decode(&h.Format)
		case "campaign_id":
			err = dec.Decode(&h.CampaignID)
		case "group_key":
			err = dec.Decode(&h.GroupKey)
		case "lines":
			if seen {
				return fmt.Errorf("two lists of lines")
			}
			seen = true
			if err := head(h); err != nil {
				return err
			}
			if t, err := dec.Token(); err != nil || t != json.Delim('[') {
				return fmt.Errorf("lines is not a list")
			}
			for dec.More() {
				var l AttestationLine
				if err := dec.Decode(&l); err != nil {
					return err
				}
				line(l)
			}
			_, err = dec.Token()
		default:
			var skip json.RawMessage
			err = dec.Decode(&skip)
		}
		if err != nil {
			return err
		}
	}
	if !seen {
		return fmt.Errorf("no lines")
	}
	return nil
}

// generatedLink is what codes.csv says of a link whose code the network
// produces: the identity of its deposit leaf, and whether the reading journal
// holds the deposit of its verification fingerprint.
type generatedLink struct {
	identity    string
	fingerprint bool
	// attested holds the fingerprint already checked for the link, when
	// several files name it.
	attested string
}

// checkAttestations verifies the files of attestations given with the
// deliverable. Each line must name a link of the campaign whose code the
// network produced, carry the identity written in the deposit leaf of that
// link (a leaf placed in a timestamped tree before the link was opened), and
// a signature of the group, for the key of codes.json, on that identity and
// the fingerprint. The reading journal must hold the deposit of a fingerprint
// for the link. A file may hold a part of the campaign only: the links it
// does not name are counted, not refused.
func (b *Bundle) checkAttestations(rep *Report, cr *CodesReport, groupKey string, links map[string]*generatedLink, problem func(string, ...any)) {
	cr.Generated = len(links)
	for _, l := range links {
		if l.fingerprint {
			cr.Fingerprints++
		}
	}
	if len(links) == 0 {
		if len(b.Attestations) > 0 {
			problem("%s: a file of attestations was given, and no code of this campaign was produced by the network", b.Attestations[0].Name)
		}
		return
	}
	key, err := moav.ParseGroupKey(groupKey)
	if err != nil {
		problem("%s: moa_group_key: %v (codes of this campaign were produced by the network)", CodesKeysFile, err)
		return
	}
	raw, _ := hex.DecodeString(groupKey)
	cr.GroupKey = leafv.SHA256Hex(raw)
	if g, ok := moav.Known(groupKey); ok {
		cr.GroupKnown, cr.GroupAdded, cr.GroupName = true, g.Added, g.Name
	} else {
		cr.GroupProblems++
		problem("%s: moa_group_key: the key of this group (SHA-256 %s) is not one of MOA Network that this verifier knows; nothing shows that the network produced these codes (the key of a test group is given with --moa-group-keys)", CodesKeysFile, cr.GroupKey)
	}
	if len(b.Attestations) == 0 {
		return
	}
	cr.AttestationsChecked = true
	campaign := b.CampaignID()

	// The lines are read here and their signatures checked by the workers:
	// both report anomalies.
	var mu sync.Mutex
	locked := func(format string, a ...any) { mu.Lock(); problem(format, a...); mu.Unlock() }

	type job struct {
		file string
		l    AttestationLine
	}
	type result struct {
		job
		ok bool
	}
	jobs, results := make(chan job, 256), make(chan result, 256)
	var workers sync.WaitGroup
	for i := 0; i < max(1, runtime.NumCPU()); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for j := range jobs {
				results <- result{j, key.VerifyAttestation(j.l.Identity, j.l.Fingerprint, j.l.Attestation)}
			}
		}()
	}
	var collect sync.WaitGroup
	collect.Add(1)
	go func() {
		defer collect.Done()
		for r := range results {
			if r.ok {
				cr.AttestationsOK++
			} else {
				locked("%s: line %d (%s): the signature of the group is not valid for this identity and this fingerprint", r.file, r.l.Line, r.l.LinkID)
			}
		}
	}()

	for _, src := range b.Attestations {
		cr.AttestationFiles++
		cr.AttestationNames = append(cr.AttestationNames, src.Name)
		raw, err := src.Open()
		if err != nil {
			cr.AttestationHashes = append(cr.AttestationHashes, "")
			locked("%s: %v", src.Name, err)
			continue
		}
		// The file is hashed as it is read: the report names what was checked.
		sum := sha256.New()
		f := io.TeeReader(raw, sum)
		line := func(l AttestationLine) {
			cr.Attestations++
			g := links[l.LinkID]
			if src.CSV && g != nil {
				l.Identity = g.identity
			}
			switch {
			case g == nil:
				locked("%s: line %d (%s): not a link of this campaign whose code the network produced", src.Name, l.Line, l.LinkID)
			case l.Identity != g.identity:
				locked("%s: line %d (%s): the identity is not the one of the deposit leaf of the link", src.Name, l.Line, l.LinkID)
			case !g.fingerprint:
				locked("%s: line %d (%s): the reading journal holds no deposit of a fingerprint for this link", src.Name, l.Line, l.LinkID)
			case g.attested != "" && g.attested != l.Fingerprint:
				locked("%s: line %d (%s): another fingerprint was already given for this link", src.Name, l.Line, l.LinkID)
			case g.attested != "":
				// The same line in two files (a complete file after a partial one): checked once.
				cr.Attestations--
			default:
				g.attested = l.Fingerprint
				jobs <- job{src.Name, l}
			}
		}
		if src.CSV {
			err = readFingerprintsCSV(f, line)
		} else {
			err = readAttestations(f, func(h attestationsHead) error {
				switch {
				case h.Format != AttestationsFormat:
					return fmt.Errorf("format %q is not one this verifier knows", h.Format)
				case h.CampaignID != campaign && campaign != "":
					return fmt.Errorf("it belongs to another campaign (%s)", h.CampaignID)
				case h.GroupKey != groupKey:
					return fmt.Errorf("its key of the group is not the one of %s", CodesKeysFile)
				}
				return nil
			}, line)
		}
		_, _ = io.Copy(io.Discard, f)
		raw.Close()
		cr.AttestationHashes = append(cr.AttestationHashes, hex.EncodeToString(sum.Sum(nil)))
		if err != nil {
			locked("%s: %v", src.Name, err)
		}
	}
	close(jobs)
	workers.Wait()
	close(results)
	collect.Wait()
	for _, g := range links {
		if g.fingerprint && g.attested == "" {
			cr.AttestationsMissing++
		}
	}
}
