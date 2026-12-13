// Command msn-verify checks a Notify deliverable independently of whoever
// sent the campaign and whoever operates the service:
// it rebuilds every message (when the messages archive is at hand) and
// compares it with its line, recomputes every leaf from the proof file,
// rebuilds every tree, opens every timestamp token and, on request, checks
// the Stellar transactions.
// Every run writes a PDF (procès-verbal of a bundle, proof document of a
// line) that records when, where, by whom and on which exact files it ran.
// The verification itself lives in internal/verify, shared with the desktop
// application: this program parses the command line and prints.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mailstone/mailstone-notify-verify/internal/verify"
)

// version is set at build time (-ldflags "-X main.version=…").
var version = "dev"

func main() {
	verify.Version = version
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "bundle":
		os.Exit(runBundle(os.Args[2:]))
	case "line":
		os.Exit(runLine(os.Args[2:]))
	case "version":
		fmt.Println("msn-verify", version)
	default:
		usage()
	}
}

// reorder puts flags before positionals so "line <dir> <id> --out x" works.
func reorder(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if len(a) > 1 && a[0] == '-' {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") && !isBoolFlag(a) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

func isBoolFlag(a string) bool { return strings.TrimLeft(a, "-") == "stellar" }

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  msn-verify bundle <dir|zip> [--messages DIR] [--attestations FILE]... [--moa-group-keys FILE] [--stellar] [--horizon URL] [--out proces-verbal.pdf]
  msn-verify line <dir|zip> <ms_id> [--messages DIR] [--eml message.eml] [--stellar] [--horizon URL] [--out preuve.pdf]
  msn-verify version

<dir|zip> is the proof archive (<campaign>-preuve.zip), given as the archive
itself or as the folder it was unzipped into. An archive is read in place,
without extraction; the documents record its SHA-256. The messages
(messages/, pieces/, recu/) are read from the bundle, or from the folder
named by --messages. With them, every message is rebuilt and its SHA-256
compared with message_hash; "line" also writes the exact message
(msn-verify-<ms_id>-<date>.eml, or the file named by --eml).

A campaign sent by SMS has no message file: the text of each SMS is in
preuve.csv; its SHA-256 is compared with text_hash and its segments are
recounted (GSM 03.38).

For codes produced by MOA Network, "bundle" also checks the attestation of
the network on each verification fingerprint, when the issuer gives the file
of attestations they saved from their customer area: it is read from the
bundle, from beside the archive, or from the files named by --attestations.
No key is needed. The public key of the group that signs them must be one
of MOA Network, built in the tool; --moa-group-keys names a file of the keys
of other groups to accept (a test group), one per line.

Given the summary (<campaign>-synthese.zip), "bundle" checks what the summary
can prove on its own: the electronic seal of rapport.pdf and the files it
names. The proof itself needs the proof archive.

Each run writes a PDF in the current directory (msn-verify-<id>-<date>.pdf)
unless --out names the file.`)
	os.Exit(2)
}

// command is how this run was invoked, recorded in the documents.
func command() string {
	args := append([]string{filepath.Base(os.Args[0])}, os.Args[1:]...)
	return strings.Join(args, " ")
}

// open reads the deliverable; an archive is read in place and its
// fingerprint said.
func open(path, messages, tsaAnchors string, attestations ...string) (*verify.Workspace, error) {
	if err := verify.AddAnchorsFile(tsaAnchors); err != nil {
		return nil, err
	}
	w, err := verify.Open(context.Background(), path, verify.OpenOptions{Messages: messages, Attestations: attestations})
	if err != nil {
		return nil, err
	}
	if w.Archive {
		fmt.Fprintln(os.Stderr, "archive lue en place, sans extraction · SHA-256", w.ArchiveSHA256)
	}
	return w, nil
}

func fail(prefix string, err error) int {
	fmt.Fprintln(os.Stderr, prefix, err)
	return 2
}

func runBundle(args []string) int {
	fs := flag.NewFlagSet("bundle", flag.ExitOnError)
	withStellar := fs.Bool("stellar", false, "check the Stellar transactions on Horizon")
	horizon := fs.String("horizon", "", "Horizon server (default: chosen from the network named in trees.csv)")
	out := fs.String("out", "", "where to write the procès-verbal (default: msn-verify-<campaign>-<date>.pdf here)")
	messages := fs.String("messages", "", "folder of the unzipped messages archive (default: the bundle itself, when it holds messages/)")
	tsaAnchors := fs.String("tsa-anchors", "", "PEM file of additional timestamping authorities to trust (the eIDAS-listed Uanataca authorities are built in)")
	groupKeys := fs.String("moa-group-keys", "", "file of public keys of additional groups to trust for the codes the network produced, one per line (a test group; the groups of MOA Network are built in)")
	var attestations []string
	fs.Func("attestations", "file of attestations of MOA Network on the verification fingerprints, saved by the issuer (may be repeated; default: those found in the bundle or beside the archive)",
		func(v string) error { attestations = append(attestations, v); return nil })
	fs.Parse(reorder(args))
	if fs.NArg() != 1 {
		usage()
	}
	if err := verify.AddGroupsFile(*groupKeys); err != nil {
		return fail("error:", err)
	}
	w, err := open(fs.Arg(0), *messages, *tsaAnchors, attestations...)
	if err != nil {
		return fail("error:", err)
	}
	defer w.Close()
	if w.Kind == verify.Synthesis {
		return runSynthesis(w)
	}
	opts := verify.Options{Stellar: *withStellar, Horizon: *horizon, Command: command()}
	res, err := w.VerifyBundle(context.Background(), opts, func(e verify.Event) { fmt.Fprintln(os.Stderr, e.Message) })
	if res != nil {
		for _, l := range res.Summary {
			fmt.Println(l)
		}
	}
	if err != nil {
		return fail("error:", err)
	}
	code := 1
	if res.OK() {
		code = 0
	}
	path := *out
	if path == "" {
		path = res.DefaultProcesVerbalName()
	}
	if err := res.WriteProcesVerbal(path); err != nil {
		return fail("procès-verbal:", err)
	}
	fmt.Println("procès-verbal", path)
	return code
}

// runSynthesis checks what the summary archive can prove on its own.
func runSynthesis(w *verify.Workspace) int {
	res, err := w.VerifySynthesis(context.Background())
	if err != nil {
		return fail("error:", err)
	}
	for _, l := range res.Summary {
		fmt.Println(l)
	}
	fmt.Println("procès-verbal non écrit : la synthèse ne porte pas la preuve, donnez l'archive <campagne>-preuve.zip")
	if res.OK {
		return 0
	}
	return 1
}

func runLine(args []string) int {
	fs := flag.NewFlagSet("line", flag.ExitOnError)
	var out string
	fs.StringVar(&out, "out", "", "where to write the proof document (default: msn-verify-<ms_id>-<date>.pdf here)")
	fs.StringVar(&out, "pdf", "", "same as --out")
	withStellar := fs.Bool("stellar", false, "check the Stellar transactions on Horizon")
	horizon := fs.String("horizon", "", "Horizon server (default: chosen from the network named in trees.csv)")
	messages := fs.String("messages", "", "folder of the unzipped messages archive (default: the bundle itself, when it holds messages/)")
	emlOut := fs.String("eml", "", "where to write the exact message (default: msn-verify-<ms_id>-<date>.eml here)")
	tsaAnchors := fs.String("tsa-anchors", "", "PEM file of additional timestamping authorities to trust (the eIDAS-listed Uanataca authorities are built in)")
	fs.Parse(reorder(args))
	if fs.NArg() != 2 {
		usage()
	}
	w, err := open(fs.Arg(0), *messages, *tsaAnchors)
	if err != nil {
		return fail("error:", err)
	}
	defer w.Close()
	if w.Kind == verify.Synthesis {
		return fail("error:", verify.ErrNotProof)
	}
	opts := verify.LineOptions{Options: verify.Options{Stellar: *withStellar, Horizon: *horizon, Command: command()}, WriteEML: true, EMLOut: *emlOut}
	res, err := w.VerifyLine(context.Background(), fs.Arg(1), opts)
	if res != nil {
		for _, l := range res.Trace {
			fmt.Println(l)
		}
		for _, l := range res.Warnings {
			fmt.Fprintln(os.Stderr, l)
		}
	}
	if err != nil {
		if errors.Is(err, verify.ErrLineNotFound) {
			fmt.Fprintln(os.Stderr, "line", fs.Arg(1), "not found in preuve.csv")
			return 2
		}
		return fail("error:", err)
	}
	path := out
	if path == "" {
		path = res.DefaultDocumentName()
	}
	if err := res.WriteDocument(path); err != nil {
		return fail("document:", err)
	}
	fmt.Println("document", path)
	if res.OK {
		return 0
	}
	return 1
}
