package verify

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/mailstone/mailstone-notify-verify/internal/leafv"
	"github.com/mailstone/mailstone-notify-verify/internal/sealv"
)

// FileCheck is a file named under the seal of the report, compared with the
// file of the deliverable.
type FileCheck struct {
	Name     string
	Present  bool
	OK       bool
	Expected string // SHA-256 under the seal
	Actual   string // SHA-256 of the file at hand
	Size     int64
}

// SynthesisResult is the outcome of the verification of a summary archive:
// what can be checked without the proof, the electronic seal of rapport.pdf
// and the files it names.
type SynthesisResult struct {
	Seal     *sealv.Result
	Files    []FileCheck
	OK       bool
	Problems []string
	Notes    []string
	Summary  []string
	Started  time.Time
	Finished time.Time
}

func (r *SynthesisResult) problem(format string, a ...any) {
	r.Problems = append(r.Problems, fmt.Sprintf(format, a...))
}

// VerifySynthesis checks the seal of rapport.pdf and the files it names.
// The summary holds no proof: the result says so, and the proof archive is
// what VerifyBundle needs.
func (w *Workspace) VerifySynthesis(ctx context.Context) (*SynthesisResult, error) {
	res := &SynthesisResult{Started: time.Now()}
	data, err := os.ReadFile(filepath.Join(w.Dir, "rapport.pdf"))
	if err != nil {
		return nil, fmt.Errorf("rapport.pdf: %w", err)
	}
	seal, err := sealv.Verify(data)
	res.Seal = seal
	switch {
	case err != nil:
		res.problem("rapport.pdf : cachet : %v", err)
	case !seal.Signed:
		res.problem("rapport.pdf sans cachet électronique : rien dans la synthèse n'est vérifiable sans l'archive de preuve")
	default:
		if !seal.SignatureOK {
			res.problem("rapport.pdf : cachet %s", seal.SignatureNote)
		}
		if !seal.CoversWhole {
			res.problem("rapport.pdf : le cachet ne couvre pas tout le fichier")
		}
		if seal.Timestamp != nil && !seal.TimestampOK {
			res.problem("rapport.pdf : le jeton d'horodatage du cachet ne se vérifie pas (%s)", seal.Timestamp.SignatureNote)
		}
		for name, want := range seal.Files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			fc := FileCheck{Name: name, Expected: want}
			fd, err := os.ReadFile(filepath.Join(w.Dir, filepath.FromSlash(name)))
			if err == nil {
				fc.Present, fc.Size, fc.Actual = true, int64(len(fd)), leafv.SHA256Hex(fd)
				fc.OK = fc.Actual == want
			}
			res.Files = append(res.Files, fc)
			switch {
			case !fc.Present:
				res.Notes = append(res.Notes, fmt.Sprintf("%s est nommé sous le cachet mais absent de la synthèse (il est dans l'archive de preuve)", name))
			case !fc.OK:
				res.problem("%s nommé sous le cachet avec une autre empreinte : le fichier a changé depuis le cachet du rapport", name)
			}
		}
	}
	res.OK = len(res.Problems) == 0
	res.Finished = time.Now()
	res.Summary = synthesisSummary(res)
	return res, nil
}

func synthesisSummary(r *SynthesisResult) []string {
	var out []string
	if r.Seal != nil && r.Seal.Signed {
		state := "valide"
		if !r.OK {
			state = "EN ÉCHEC"
		}
		when := "sans jeton d'horodatage"
		if t := r.Seal.SignedAt(); !t.IsZero() {
			when = "horodaté le " + t.Format("2006-01-02 15:04:05 UTC")
		}
		present := 0
		for _, f := range r.Files {
			if f.Present {
				present++
			}
		}
		out = append(out, fmt.Sprintf("cachet   rapport.pdf cacheté par « %s » (%s), %s, %d fichiers nommés sous le cachet dont %d présents · %s", r.Seal.Signer, r.Seal.Issuer, when, len(r.Files), present, state))
	} else {
		out = append(out, "cachet   rapport.pdf sans cachet électronique")
	}
	for _, n := range r.Notes {
		out = append(out, "  · "+n)
	}
	for _, p := range r.Problems {
		out = append(out, "  ✗ "+p)
	}
	if r.OK {
		out = append(out, "VERDICT  synthèse conforme à son cachet (la preuve elle-même se vérifie sur l'archive <campagne>-preuve.zip)")
	} else {
		out = append(out, "VERDICT  synthèse NON CONFORME")
	}
	return out
}
