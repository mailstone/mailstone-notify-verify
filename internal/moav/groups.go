package moav

import (
	"bufio"
	"bytes"
	"fmt"
	"strings"
	"sync"
)

// Group is a group of MOA Network whose public key the verifier trusts.
type Group struct {
	// Name says which group it is, in the reports.
	Name string
	// Key is its public key (hexadecimal, compressed G2).
	Key string
	// Added tells a key given by the operator from a built-in one.
	Added bool
}

// The groups built in the tool. An attestation proves that a group produced
// a code; it proves that MOA Network did only when the key of that group is
// one of these. The key of the production group is written here once the
// group is created (it does not exist before its ceremony): until then the
// list is empty and only the keys the operator gives are accepted.
var builtin = []Group{}

var (
	groupsMu sync.RWMutex
	groups   = index(builtin)
)

func index(list []Group) map[string]Group {
	m := make(map[string]Group, len(list))
	for _, g := range list {
		if _, err := ParseGroupKey(g.Key); err != nil {
			panic("moav: built-in group " + g.Name + ": " + err.Error())
		}
		m[strings.ToLower(g.Key)] = g
	}
	return m
}

// Known returns the group whose public key is key, when the verifier trusts
// it.
func Known(key string) (Group, bool) {
	groupsMu.RLock()
	defer groupsMu.RUnlock()
	g, ok := groups[strings.ToLower(key)]
	return g, ok
}

// AddGroups trusts the keys of data in addition to the built-in ones: one
// key per line (hexadecimal, compressed G2), optionally followed by a name;
// empty lines and lines starting with # are skipped. A built-in key stays
// built in.
func AddGroups(data []byte) error {
	var list []Group
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, name, _ := strings.Cut(line, " ")
		if _, err := ParseGroupKey(key); err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		list = append(list, Group{Name: strings.TrimSpace(name), Key: strings.ToLower(key), Added: true})
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if len(list) == 0 {
		return fmt.Errorf("no key of a group in the file")
	}
	groupsMu.Lock()
	defer groupsMu.Unlock()
	for _, g := range list {
		if _, ok := groups[g.Key]; !ok {
			groups[g.Key] = g
		}
	}
	return nil
}

// SetGroups replaces the trusted groups (tests).
func SetGroups(list ...Group) {
	groupsMu.Lock()
	defer groupsMu.Unlock()
	groups = index(list)
}
