package render

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IzaanAnwar/IzaanAnwar/internal/archive"
	"github.com/IzaanAnwar/IzaanAnwar/internal/config"
)

func snapshot(t *testing.T, id, login string, days map[string]int) archive.Snapshot {
	t.Helper()
	sync, err := time.Parse(time.RFC3339, "2026-06-02T09:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	return archive.Snapshot{SchemaVersion: 1, AccountID: id, Username: login, Year: 2026,
		AccountCreatedDate: "2026-01-01", LastSuccessfulSync: sync, Source: archive.Source,
		Coverage: archive.Coverage(days), Contributions: days}
}

func TestOfflineRenderingWithArchivedAccountAndUnknownDates(t *testing.T) {
	root := t.TempDir()
	config := config.Config{Accounts: []config.Account{
		{Username: "primary", Label: "Personal & public", Status: "active"},
		{Username: "other", Label: "Past employer", Status: "archived"},
	}}
	store, err := archive.Load(filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	for _, snap := range []archive.Snapshot{
		snapshot(t, "first", "primary", map[string]int{
			"2026-05-27": 3, "2026-05-28": 1, "2026-05-29": 0, "2026-05-31": 2, "2026-06-01": 1,
		}),
		snapshot(t, "second", "other", map[string]int{
			"2026-05-28": 2, "2026-05-29": 0, "2026-05-31": 3,
		}),
	} {
		if err := store.Save(snap.Username, snap); err != nil {
			t.Fatal(err)
		}
	}
	store, err = archive.Load(store.Root)
	if err != nil {
		t.Fatal(err)
	}
	accounts, err := Accounts(config, store)
	if err != nil {
		t.Fatal(err)
	}
	data := summarize(accounts)
	if data.lifetime != 12 || data.annual[2026] != 12 || data.longest != 2 || data.current != 2 || data.activeDays != 4 {
		t.Fatalf("unexpected aggregate: %+v", data)
	}
	if data.dates["2026-05-29"] != (dateCount{0, false}) ||
		data.dates["2026-05-30"] != (dateCount{0, true}) ||
		data.dates["2026-06-01"] != (dateCount{1, true}) {
		t.Fatal("zero and unknown were conflated")
	}

	readme := filepath.Join(root, "README.md")
	preserved := []byte("# Existing profile\n\n  Original content. \n")
	if err := os.WriteFile(readme, preserved, 0644); err != nil {
		t.Fatal(err)
	}
	if err := Render(root, accounts); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, path := range []string{"README.md", "assets/contributions.svg", "assets/contributions-dark.svg", "assets/lifetime-stats.svg", "assets/lifetime-stats-dark.svg"} {
		content, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		files[path] = content
		if filepath.Ext(path) == ".svg" {
			decoder := xml.NewDecoder(bytes.NewReader(content))
			for {
				_, err := decoder.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("invalid SVG in %s: %v", path, err)
				}
			}
		}
	}
	if !bytes.HasPrefix(files["README.md"], preserved) ||
		!strings.Contains(string(files["README.md"]), "prefers-color-scheme: dark") ||
		!strings.Contains(string(files["assets/lifetime-stats-dark.svg"]), "Archived") ||
		!strings.Contains(string(files["assets/lifetime-stats-dark.svg"]), "Personal &amp; public") {
		t.Fatal("missing README content, theme support, escaping, or archival status")
	}
	if err := Render(root, accounts); err != nil {
		t.Fatal(err)
	}
	for path, before := range files {
		after, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("offline rendering changed %s", path)
		}
	}
}
