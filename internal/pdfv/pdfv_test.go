package pdfv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func exec() Execution {
	now := time.Date(2026, 10, 15, 9, 30, 0, 0, time.UTC)
	return Execution{Tool: "msn-verify", Version: "test", Host: "poste", User: "jre", Dir: "/tmp/relevé",
		Command: "msn-verify bundle relevé --stellar", Started: now, Finished: now.Add(1500 * time.Millisecond), Stellar: true, Horizon: "https://horizon-testnet.stellar.org"}
}

func TestWriteBundle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pv.pdf")
	doc := BundleDoc{Campaign: "ae06e196-f4cf-4915-8f6a-9c60a081dec7", Exec: exec(),
		Lines: 25, LinesOK: 24, LinesKO: 1, Trees: 4, TreesOK: 4, Tokens: 4, TokensOK: 4, Stellar: 4, StellarOK: 4,
		ClosingChecked: true, ClosingOK: false, Problems: []string{"line ae06e196-0000001: emission leaf differs from the recomputation", "closing: preuve.csv has changed since the closing leaf was anchored"},
		TreeRows: []TreeRow{{Name: "open-1", Leaves: 1, Root: strings.Repeat("a", 64), RootOK: true, TSAProvider: "InternalTSA", TSASerial: "33", TSATime: "2026-10-14T21:27:29Z", TokenOK: true, TokenAnchor: "UANATACA CA1 2021", StellarTx: strings.Repeat("b", 64), StellarLedger: 5197933, StellarNote: "confirmée"}},
		Files:    []FileRow{{Name: "preuve.csv", Size: 20298, SHA256: strings.Repeat("c", 64)}, {Name: "tsa/open-1.tsr", Size: 1200, SHA256: strings.Repeat("d", 64)}}}
	if err := WriteBundle(path, doc); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), "%PDF") || len(data) < 2000 {
		t.Fatalf("pdf not written properly: %v, %d bytes", err, len(data))
	}
}

func TestWriteLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preuve.pdf")
	doc := LineDoc{MsID: "ae06e196-0000001", Campaign: "ae06e196-f4cf-4915-8f6a-9c60a081dec7", Exec: exec(), OK: true,
		Verdict: "Ligne conforme : feuilles recalculées, racines reconstruites, jetons valides",
		Leaves: []Leaf{{Title: "Feuille d'émission", Fields: []string{"campaign_id", "ms_id"}, Facts: map[string]string{"campaign_id": "ae06e196-f4cf-4915-8f6a-9c60a081dec7", "ms_id": "ae06e196-0000001"},
			Hash: strings.Repeat("e", 64), Tree: "emission-1", Index: 1, Root: strings.Repeat("f", 64), PathOK: true, TSATime: "2026-10-14T21:27:29Z", TSASerial: "34", TSASign: "CMS signature verified", TSAOK: true,
			Stellar: strings.Repeat("1", 64), Ledger: 5198104, StellarOK: "confirmée, mémo = racine"}},
		Files: []FileRow{{Name: "preuve.csv", Size: 20298, SHA256: strings.Repeat("c", 64)}}}
	if err := WriteLine(path, doc); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), "%PDF") || len(data) < 1500 {
		t.Fatalf("pdf not written properly: %v, %d bytes", err, len(data))
	}
}
