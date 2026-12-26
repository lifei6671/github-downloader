package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestIconIndexBoundsAndDigests(t *testing.T) {
	const (
		testID  = "96893f84-8b64-4537-aec9-70cef06f4ec2"
		padding = "x"
		tail    = "end"
	)
	head := bytes.Repeat([]byte(padding), IconPartBytes)
	last := []byte(tail)
	all := append(bytes.Clone(head), last...)
	index := iconIndex{Version: iconIndexVersion, ID: testID, Snapshot: Digest(nil), Size: len(all), SHA: Digest(all), Parts: []string{Digest(head), Digest(last)}}
	requests := zero
	check := func(m iconIndex, expected error) {
		t.Helper()
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		data, err := JoinIconParts(raw, testID, index.Snapshot, nil, func(n int, hash string) ([]byte, error) {
			if hash != m.Parts[n] {
				t.Fatal(n, hash)
			}
			requests++
			return [][]byte{head, last}[n], nil
		})
		if !errors.Is(err, expected) || (expected == nil && !bytes.Equal(data, all)) || (expected != nil && data != nil) {
			t.Fatal(m, err)
		}
	}
	for _, change := range []func(*iconIndex){
		func(i *iconIndex) { i.Size = MaxIconsBytes + one },
		func(i *iconIndex) { i.Size = IconPartBytes },
		func(i *iconIndex) { i.Snapshot = i.SHA },
		func(i *iconIndex) { i.ID = empty },
		func(i *iconIndex) { i.Version++ },
		func(i *iconIndex) { i.Parts = i.Parts[:one] },
		func(i *iconIndex) { i.Parts = []string{Digest(head), tail} },
	} {
		bad := index
		change(&bad)
		check(bad, ErrInvalid)
	}
	if requests != zero {
		t.Fatal(requests)
	}
	bad := index
	bad.SHA = Digest(last)
	check(bad, ErrChanged)
	bad = index
	bad.Parts = []string{Digest(last), Digest(head)}
	check(bad, ErrChanged)
	check(index, nil)
}
