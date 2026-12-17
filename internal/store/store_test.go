package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPersistenceAndProcessExclusion(t *testing.T) {
	path := filepath.Join(t.TempDir(), databaseFilename)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Put(context.Background(), testSample, map[string]int{testN: sampleCount7}); err != nil {
		t.Fatal(err)
	}
	check := func(expected string) {
		t.Helper()
		cmd := exec.Command(os.Args[firstIndex], testTestRunTestStoreLockChild)
		cmd.Env = append(os.Environ(), envStoreTESTPATH+path, envStoreTESTExpect+expected)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf(msgChild, output, err)
		}
	}
	check(testBlocked)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	check(testOpen)
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	var value map[string]int
	if err = db.Get(context.Background(), testSample, &value); err != nil || value[testN] != wantCount7 {
		t.Fatalf(msgLostDurableSetting, value, err)
	}
}

func TestStoreLockChild(t *testing.T) {
	path := os.Getenv(envStoreTESTPATHStoreLockChild)
	if path == emptyString {
		t.Skip(msgSubprocessHelper)
	}
	db, err := Open(path)
	if os.Getenv(envStoreTESTExpectStoreLockChild) == testBlocked {
		if err == nil {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
			t.Fatal(msgSecondProcessObtainedWriteOwnership)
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
