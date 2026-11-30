package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchiveCommandAndOfflineRender(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "accounts.yaml")
	initial := []byte("# profile accounts\naccounts:\n  - username: example\n    label: Example\n    type: professional\n    status: active # freeze this account\n")
	if err := os.WriteFile(path, initial, 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_TOKEN", "")
	for _, args := range [][]string{
		{"archive", "--root", root, "--account", "EXAMPLE"},
		{"render", "--root", root},
		{"status", "--root", root},
	} {
		var output, problems bytes.Buffer
		if code := run(t.Context(), args, &output, &problems); code != 0 {
			t.Fatalf("%s exited %d: %s", args[0], code, &problems)
		}
		if args[0] == "status" && !strings.Contains(output.String(), "archived") {
			t.Fatal("status did not report the archival")
		}
	}
	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(updated, []byte("status: archived # freeze this account")) ||
		!bytes.Contains(updated, []byte("# profile accounts")) {
		t.Fatalf("unexpected config after archival: %s", updated)
	}
}
