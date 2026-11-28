// Package merklev rebuilds a MailStone Merkle root from its leaves and
// produces inclusion paths: SHA-256(left || right) over the raw hashes, an
// odd node paired with itself, root of one leaf = the leaf.
package merklev

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

// Sibling is one step of a path.
type Sibling struct {
	Hash     string `json:"hash"`
	Position string `json:"position"` // LEFT or RIGHT
}

// Root rebuilds the root of leaves.
func Root(leaves []string) (string, error) {
	level, err := decodeAll(leaves)
	if err != nil {
		return "", err
	}
	for len(level) > 1 {
		next := make([][]byte, 0, (len(level)+1)/2)
		for i := 0; i < len(level); i += 2 {
			l := level[i]
			r := l
			if i+1 < len(level) {
				r = level[i+1]
			}
			s := sha256.Sum256(append(append([]byte{}, l...), r...))
			next = append(next, s[:])
		}
		level = next
	}
	return hex.EncodeToString(level[0]), nil
}

// Path returns the siblings from leaf index i to the root.
func Path(leaves []string, i int) ([]Sibling, error) {
	level, err := decodeAll(leaves)
	if err != nil {
		return nil, err
	}
	if i < 0 || i >= len(level) {
		return nil, errors.New("merklev: index out of range")
	}
	var path []Sibling
	for len(level) > 1 {
		if i%2 == 0 {
			j := i + 1
			if j >= len(level) {
				j = i
			}
			path = append(path, Sibling{Hash: hex.EncodeToString(level[j]), Position: "RIGHT"})
		} else {
			path = append(path, Sibling{Hash: hex.EncodeToString(level[i-1]), Position: "LEFT"})
		}
		next := make([][]byte, 0, (len(level)+1)/2)
		for k := 0; k < len(level); k += 2 {
			l := level[k]
			r := l
			if k+1 < len(level) {
				r = level[k+1]
			}
			s := sha256.Sum256(append(append([]byte{}, l...), r...))
			next = append(next, s[:])
		}
		level = next
		i /= 2
	}
	return path, nil
}

// Nodes returns the hashes met on the way from leaf i to the root: the leaf
// first, then the parent at each level, the root last (len(Path)+1 hashes).
// With Path, they let a reader redo each step by hand or draw the way.
func Nodes(leaves []string, i int) ([]string, error) {
	level, err := decodeAll(leaves)
	if err != nil {
		return nil, err
	}
	if i < 0 || i >= len(level) {
		return nil, errors.New("merklev: index out of range")
	}
	nodes := []string{hex.EncodeToString(level[i])}
	for len(level) > 1 {
		next := make([][]byte, 0, (len(level)+1)/2)
		for k := 0; k < len(level); k += 2 {
			l := level[k]
			r := l
			if k+1 < len(level) {
				r = level[k+1]
			}
			s := sha256.Sum256(append(append([]byte{}, l...), r...))
			next = append(next, s[:])
		}
		level = next
		i /= 2
		nodes = append(nodes, hex.EncodeToString(level[i]))
	}
	return nodes, nil
}

// Verify walks a path from a leaf and compares with root.
func Verify(leaf string, path []Sibling, root string) bool {
	cur, err := hex.DecodeString(leaf)
	if err != nil || len(cur) != 32 {
		return false
	}
	for _, s := range path {
		h, err := hex.DecodeString(s.Hash)
		if err != nil || len(h) != 32 {
			return false
		}
		var sum [32]byte
		if s.Position == "LEFT" {
			sum = sha256.Sum256(append(append([]byte{}, h...), cur...))
		} else {
			sum = sha256.Sum256(append(append([]byte{}, cur...), h...))
		}
		cur = sum[:]
	}
	return hex.EncodeToString(cur) == root
}

func decodeAll(leaves []string) ([][]byte, error) {
	if len(leaves) == 0 {
		return nil, errors.New("merklev: no leaves")
	}
	out := make([][]byte, len(leaves))
	for i, l := range leaves {
		b, err := hex.DecodeString(l)
		if err != nil || len(b) != 32 {
			return nil, errors.New("merklev: leaf is not a 32-byte hex hash")
		}
		out[i] = b
	}
	return out, nil
}
