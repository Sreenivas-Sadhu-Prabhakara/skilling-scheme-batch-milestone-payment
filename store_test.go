package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/skilling-scheme-batch-milestone-payment/internal/batches"
)

func TestOpenStoreOnNothingLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("opening an empty register created the file")
	}
	store.Read(func(r *batches.Register) {
		if len(r.Profiles) == 0 {
			t.Error("a fresh register has no starting profiles")
		}
		if len(r.Batches) != 0 {
			t.Error("a fresh register invented batches")
		}
	})
}

// A data file that will not parse must stop the tool. Starting again from an
// empty register, having been handed a batch register it could not read, would
// be a failure that looks exactly like a clean start.
func TestABrokenDataFileIsAHardFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, []byte(`{"batches": [ this is not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err == nil {
		t.Fatal("a corrupt data file was accepted as an empty register")
	}
	if store != nil {
		t.Fatal("a store was returned alongside the error")
	}
	if !strings.Contains(err.Error(), "will not parse") {
		t.Fatalf("the message does not say what is wrong: %v", err)
	}
}

func TestAFailedWriteChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(r *batches.Register) error {
		_, err := r.PutBatch(batches.Batch{ID: "b1", Name: "Batch 1"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// A change the domain refuses must not be saved and must not be kept in
	// memory either.
	if err := store.Write(func(r *batches.Register) error {
		_, err := r.PutBatch(batches.Batch{ID: "b2"}) // no name
		return err
	}); err == nil {
		t.Fatal("an invalid batch was accepted")
	}
	store.Read(func(r *batches.Register) {
		if len(r.Batches) != 1 {
			t.Fatalf("the register holds %d batches after a refused change", len(r.Batches))
		}
	})
}

func TestTheDataFileIsRewrittenAtomically(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := store.Write(func(r *batches.Register) error {
			_, err := r.PutBatch(batches.Batch{ID: "b1", Name: "Batch 1", Note: strings.Repeat("x", i+1)})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Fatalf("a temporary file was left behind: %s", e.Name())
		}
	}
	if len(entries) != 1 {
		t.Fatalf("the directory holds %d files, wanted just the data file", len(entries))
	}
}
