// Package stellarv checks an anchoring transaction on Horizon: its hash
// exists, it succeeded, and its MEMO_HASH is the Merkle root.
package stellarv

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Result describes a checked transaction.
type Result struct {
	Hash       string
	Ledger     int64
	CreatedAt  time.Time
	Successful bool
	MemoOK     bool
}

// Check queries horizon for tx and compares its memo with rootHex.
func Check(ctx context.Context, horizon, tx, rootHex string) (*Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(horizon, "/")+"/transactions/"+tx, nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("horizon: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Hash       string `json:"hash"`
		Ledger     int64  `json:"ledger"`
		CreatedAt  string `json:"created_at"`
		Successful bool   `json:"successful"`
		MemoType   string `json:"memo_type"`
		Memo       string `json:"memo"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	r := &Result{Hash: body.Hash, Ledger: body.Ledger, Successful: body.Successful}
	r.CreatedAt, _ = time.Parse(time.RFC3339, body.CreatedAt)
	if body.MemoType == "hash" {
		if b, err := base64.StdEncoding.DecodeString(body.Memo); err == nil {
			r.MemoOK = strings.EqualFold(hex.EncodeToString(b), rootHex)
		}
	}
	return r, nil
}
