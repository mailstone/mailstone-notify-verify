package merklev

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
)

// TestNodesFollowThePath: the nodes of the way from a leaf to the root are
// the leaf, then at each level the hash of the pair formed with the sibling
// the path names, and finally the root.
func TestNodesFollowThePath(t *testing.T) {
	var leaves []string
	for i := 0; i < 7; i++ {
		s := sha256.Sum256([]byte(fmt.Sprintf("leaf %d", i)))
		leaves = append(leaves, hex.EncodeToString(s[:]))
	}
	root, _ := Root(leaves)
	for i := range leaves {
		path, _ := Path(leaves, i)
		nodes, err := Nodes(leaves, i)
		if err != nil || len(nodes) != len(path)+1 || nodes[0] != leaves[i] || nodes[len(nodes)-1] != root {
			t.Fatalf("leaf %d: %v nodes %d path %d", i, err, len(nodes), len(path))
		}
		for k, s := range path {
			cur, _ := hex.DecodeString(nodes[k])
			sib, _ := hex.DecodeString(s.Hash)
			var sum [32]byte
			if s.Position == "LEFT" {
				sum = sha256.Sum256(append(append([]byte{}, sib...), cur...))
			} else {
				sum = sha256.Sum256(append(append([]byte{}, cur...), sib...))
			}
			if hex.EncodeToString(sum[:]) != nodes[k+1] {
				t.Fatalf("leaf %d level %d: parent differs", i, k)
			}
		}
	}
	if _, err := Nodes(leaves, 7); err == nil {
		t.Fatal("index out of range must fail")
	}
	// A single leaf: the leaf is the root, no step.
	if nodes, err := Nodes(leaves[:1], 0); err != nil || len(nodes) != 1 || nodes[0] != leaves[0] {
		t.Fatalf("single leaf: %v %v", err, nodes)
	}
}
