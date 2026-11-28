package verify

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/tsav"
)

// TokenReport is one timestamp token of the archive, read and verified
// against the root of its tree.
type TokenReport struct {
	Tree          string `json:"tree"`  // "" for a token file no tree names
	Stage         string `json:"stage"` // open, emission, delivery, close
	Seq           int    `json:"seq"`
	File          string `json:"file"`
	SHA256        string `json:"sha256"`
	SHA256Listed  bool   `json:"sha256Listed"` // trees.csv names the file with this hash
	Root          string `json:"root"`
	Serial        string `json:"serial"`
	Time          string `json:"time"`
	Signer        string `json:"signer"`
	Issuer        string `json:"issuer"`
	Anchor        string `json:"anchor"`
	CoversRoot    bool   `json:"coversRoot"`
	SignatureOK   bool   `json:"signatureOk"`
	SignatureNote string `json:"signatureNote"`
	ChainOK       bool   `json:"chainOk"`
	ChainNote     string `json:"chainNote"`
	OK            bool   `json:"ok"` // covers the root, signature and chain hold, hash as listed
	Error         string `json:"error,omitempty"`
}

// Tokens reads every timestamp token of the proof archive: the token of
// each tree against that tree's root, in the order of the tokens, then the
// token files no tree names.
func (w *Workspace) Tokens(ctx context.Context) ([]TokenReport, error) {
	if w.Kind != Proof {
		return nil, ErrNotProof
	}
	b := w.Bundle
	var out []TokenReport
	seen := map[string]bool{}
	for _, t := range b.Trees {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r := TokenReport{Tree: t.Name, Stage: t.Stage, Seq: t.Seq, File: t.TSAFile, Root: t.Root}
		if t.TSAFile == "" {
			r.Error = "aucun jeton nommé pour cet arbre"
			out = append(out, r)
			continue
		}
		seen[filepath.ToSlash(t.TSAFile)] = true
		data, err := os.ReadFile(filepath.Join(b.Dir, filepath.FromSlash(t.TSAFile)))
		if err != nil {
			r.Error = err.Error()
			out = append(out, r)
			continue
		}
		r.SHA256 = leafv.SHA256Hex(data)
		r.SHA256Listed = t.TSASHA == "" || t.TSASHA == r.SHA256
		fill(&r, data, t.Root)
		r.OK = r.Error == "" && r.CoversRoot && r.SignatureOK && r.ChainOK && r.SHA256Listed
		out = append(out, r)
	}
	// Token files no tree names: read for what they are.
	entries, _ := os.ReadDir(filepath.Join(b.Dir, "tsa"))
	for _, e := range entries {
		name := "tsa/" + e.Name()
		if e.IsDir() || seen[name] || !strings.HasSuffix(strings.ToLower(e.Name()), ".tsr") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(b.Dir, "tsa", e.Name()))
		if err != nil {
			continue
		}
		r := TokenReport{File: name, SHA256: leafv.SHA256Hex(data), SHA256Listed: true}
		fill(&r, data, "")
		r.OK = r.Error == "" && r.SignatureOK && r.ChainOK
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Tree == "" || out[j].Tree == "" {
			return out[i].Tree != "" // named trees first
		}
		if out[i].Time != out[j].Time {
			return out[i].Time < out[j].Time
		}
		return out[i].Seq < out[j].Seq
	})
	return out, nil
}

func fill(r *TokenReport, data []byte, root string) {
	res, err := tsav.Verify(data, root)
	if err != nil {
		if r2, err2 := tsav.VerifyToken(data, root); err2 == nil {
			res = r2
		} else {
			r.Error = err.Error()
			return
		}
	}
	r.Serial, r.Time, r.Signer, r.Issuer, r.Anchor = res.Serial, res.GenTime.UTC().Format(time.RFC3339), res.Signer, res.Issuer, res.Anchor
	r.CoversRoot, r.SignatureOK, r.SignatureNote, r.ChainOK, r.ChainNote = res.CoversHash, res.SignatureOK, res.SignatureNote, res.ChainOK, res.ChainNote
}
