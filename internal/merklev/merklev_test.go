package merklev

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
)

func TestRootPathVerify(t *testing.T) {
	var leaves []string
	for i := 0; i < 101; i++ {
		s := sha256.Sum256([]byte(fmt.Sprint(i)))
		leaves = append(leaves, hex.EncodeToString(s[:]))
	}
	root, err := Root(leaves)
	if err != nil {
		t.Fatal(err)
	}
	for i := range leaves {
		p, err := Path(leaves, i)
		if err != nil || !Verify(leaves[i], p, root) {
			t.Fatalf("leaf %d: path does not verify (%v)", i, err)
		}
		if Verify(leaves[(i+1)%len(leaves)], p, root) {
			t.Fatalf("leaf %d: path must not verify another leaf", i)
		}
	}
	if r, _ := Root(leaves[:1]); r != leaves[0] {
		t.Fatal("single leaf root")
	}
	a := sha256.Sum256([]byte("a"))
	b := sha256.Sum256([]byte("b"))
	want := sha256.Sum256(append(a[:], b[:]...))
	if r, _ := Root([]string{hex.EncodeToString(a[:]), hex.EncodeToString(b[:])}); r != hex.EncodeToString(want[:]) {
		t.Fatal("two-leaf root")
	}
}
