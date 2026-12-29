package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The archived v1 split remains reproducible from its seed and original
// sixteen task directories, even as the active benchmark grows.
func TestSplitFileMatchesDraw(t *testing.T) {
	path := filepath.Join("..", "..", "tasks", "split-v1.json")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		t.Skip("tasks/split-v1.json not drawn yet")
	}
	if err != nil {
		t.Fatal(err)
	}
	var got Split
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	ids, err := taskIDs(filepath.Join("..", "..", "tasks"))
	if err != nil {
		t.Fatal(err)
	}
	original := ids[:0]
	for _, id := range ids {
		if id[:3] <= "016" {
			original = append(original, id)
		}
	}
	ids = original
	want, err := Draw(got.Seed, ids, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("split-v1.json does not match the draw for seed %d:\n got %+v\nwant %+v", got.Seed, got, want)
	}
	// Every task is in exactly one of dev and held_out.
	seen := map[string]int{}
	for _, id := range append(append([]string{}, got.Dev...), got.HeldOut...) {
		seen[id]++
	}
	for _, id := range ids {
		if seen[id] != 1 {
			t.Errorf("task %s appears %d times", id, seen[id])
		}
	}
}

func TestV2ExtendsV1WithoutRelabeling(t *testing.T) {
	root := filepath.Join("..", "..", "tasks")
	old, err := os.ReadFile(filepath.Join(root, "split-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(filepath.Join(root, "split.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v1 Split
	var v2 struct {
		Version int      `json:"version"`
		BasedOn string   `json:"based_on"`
		BaseSHA string   `json:"base_split_sha256"`
		Dev     []string `json:"dev"`
		HeldOut []string `json:"held_out"`
	}
	if err := json.Unmarshal(old, &v1); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(current, &v2); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(old)
	if v2.Version != 2 || v2.BasedOn != "split-v1.json" || v2.BaseSHA != hex.EncodeToString(sum[:]) {
		t.Errorf("v2 does not identify its frozen base: %+v", v2)
	}
	if !reflect.DeepEqual(v2.Dev, v1.Dev) || len(v2.HeldOut) != len(v1.HeldOut)+6 ||
		!reflect.DeepEqual(v2.HeldOut[:len(v1.HeldOut)], v1.HeldOut) {
		t.Fatal("v2 changed the historical task assignment")
	}
	ids, err := taskIDs(root)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, id := range append(append([]string{}, v2.Dev...), v2.HeldOut...) {
		seen[id]++
	}
	for _, id := range ids {
		if seen[id] != 1 {
			t.Errorf("task %s appears %d times in v2", id, seen[id])
		}
	}
	if len(seen) != len(ids) {
		t.Errorf("v2 lists %d tasks but found %d directories", len(seen), len(ids))
	}
}

// The same seed always gives the same draw; the rule's group sizes hold.
func TestDraw(t *testing.T) {
	var ids []string
	for _, id := range []string{"001-a", "002-a", "003-a", "004-a", "005-a", "006-a", "007-a", "008-a", "009-a", "010-a", "011-a", "012-a", "013-a", "014-a", "015-a", "016-a"} {
		ids = append(ids, id)
	}
	a, err := Draw(42, ids, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Draw(42, ids, io.Discard)
	if !reflect.DeepEqual(a, b) {
		t.Error("the same seed gave two different draws")
	}
	if len(a.Dev) != 5+2+2 || len(a.HeldOut) != 4+3 {
		t.Errorf("dev %d held_out %d, want 9 and 7", len(a.Dev), len(a.HeldOut))
	}
	if _, err := Draw(42, append(ids, "017-extra"), io.Discard); err == nil {
		t.Error("a task outside every group should be an error")
	}
}

// write never overwrites an existing split.
func TestWriteRefusesToOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "split.json")
	if err := write(path, Split{Seed: 1}); err != nil {
		t.Fatal(err)
	}
	if err := write(path, Split{Seed: 2}); err == nil {
		t.Error("second write should fail: the split is frozen")
	}
}
