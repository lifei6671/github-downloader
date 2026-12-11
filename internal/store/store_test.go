package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPersistenceAndProcessExclusion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Put(context.Background(), "sample", map[string]int{"n": 7}); err != nil {
		t.Fatal(err)
	}
	check := func(expected string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestStoreLockChild$")
		cmd.Env = append(os.Environ(), "GHD_STORE_TEST_PATH="+path, "GHD_STORE_TEST_EXPECT="+expected)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("child: %s %v", output, err)
		}
	}
	check("blocked")
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	check("open")
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var value map[string]int
	if err = db.Get(context.Background(), "sample", &value); err != nil || value["n"] != 7 {
		t.Fatalf("lost durable setting: %v %v", value, err)
	}
}

func TestStoreLockChild(t *testing.T) {
	path := os.Getenv("GHD_STORE_TEST_PATH")
	if path == "" {
		t.Skip("subprocess helper")
	}
	db, err := Open(path)
	if os.Getenv("GHD_STORE_TEST_EXPECT") == "blocked" {
		if err == nil {
			db.Close()
			t.Fatal("second process obtained write ownership")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
}
