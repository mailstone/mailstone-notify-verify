package verify

import "sort"

// TimelineItem is one anchored tree of the campaign, placed in time by the
// date its timestamp token carries: the opening record, the emission and
// delivery trees, the closing record.
type TimelineItem struct {
	Name     string `json:"name"`
	Stage    string `json:"stage"` // open, emission, delivery, close
	Seq      int    `json:"seq"`
	Leaves   int    `json:"leaves"`   // leaves of the tree, the link leaf at index 0 included
	Messages int    `json:"messages"` // facts in the tree: the leaves without the link leaf (0 for the records)
	Time     string `json:"time"`     // tsa_time, the authority's date
	ClosedAt string `json:"closedAt"` // closed_at, the service's own date (trees.csv only)
	Root     string `json:"root"`
	TSA      string `json:"tsa"`
	Serial   string `json:"serial"`
	Stellar  string `json:"stellar"`
	Ledger   int64  `json:"ledger"`
	Status   string `json:"status"`
}

// Timeline lists the trees of a proof archive in the order of their
// timestamp tokens. Nothing is verified here: VerifyBundle does.
func (w *Workspace) Timeline() []TimelineItem {
	if w.Bundle == nil {
		return nil
	}
	var out []TimelineItem
	for _, t := range w.Bundle.Trees {
		it := TimelineItem{Name: t.Name, Stage: t.Stage, Seq: t.Seq, Leaves: t.LeafCount, Time: t.TSATime, ClosedAt: t.ClosedAt,
			Root: t.Root, TSA: t.TSAProvider, Serial: t.TSASerial, Stellar: t.StellarTx, Ledger: t.StellarLedger, Status: t.Status}
		if (t.Stage == "emission" || t.Stage == "delivery") && t.LeafCount > 0 {
			it.Messages = t.LeafCount - 1
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Time != out[j].Time {
			return out[i].Time < out[j].Time
		}
		if out[i].Stage != out[j].Stage {
			return out[i].Stage < out[j].Stage
		}
		return out[i].Seq < out[j].Seq
	})
	return out
}
