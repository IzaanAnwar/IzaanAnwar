package tracker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/IzaanAnwar/IzaanAnwar/internal/archive"
	"github.com/IzaanAnwar/IzaanAnwar/internal/config"
	api "github.com/IzaanAnwar/IzaanAnwar/internal/github"
)

type request struct {
	login, id, from, through string
}

type fakeGitHub struct {
	login, id, created string
	years              []int
	days               map[string]int
	omit               string
	fail               error
	loginUnavailable   bool
	calls              []request
}

func date(v string) time.Time {
	d, err := time.Parse(time.DateOnly, v)
	if err != nil {
		panic(err)
	}
	return d
}

func (f *fakeGitHub) Calendar(_ context.Context, login, id string, start, end time.Time) (api.Calendar, error) {
	f.calls = append(f.calls, request{login, id, start.Format(time.DateOnly), end.Format(time.DateOnly)})
	if f.fail != nil {
		return api.Calendar{}, f.fail
	}
	if id == "" && f.loginUnavailable {
		return api.Calendar{}, api.ErrUnavailable
	}
	result := api.Calendar{ID: f.id, Login: f.login, Created: date(f.created), Years: f.years, Days: map[string]int{}}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		key := d.Format(time.DateOnly)
		if key != f.omit {
			result.Days[key] = f.days[key]
			result.Total += int64(f.days[key])
		}
	}
	return result, nil
}

func fixture(t *testing.T, today string) (Engine, *fakeGitHub) {
	t.Helper()
	store, err := archive.Load(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	client := &fakeGitHub{login: "old-login", id: "fixed-id", created: "2023-12-01",
		years: []int{2023, 2024}, days: map[string]int{"2023-12-31": 4, "2024-02-29": 12}}
	cfg := config.Config{Accounts: []config.Account{
		{Username: client.login, ID: client.id, Type: "personal", Label: "Personal", Status: "active"},
	}}
	return Engine{Config: cfg, Store: store, Client: client, Now: date(today), Output: io.Discard}, client
}

func mustRun(t *testing.T, e Engine, mode string) {
	t.Helper()
	if err := e.Run(t.Context(), Options{Mode: mode}); err != nil {
		t.Fatal(err)
	}
}

func TestInitialBackfillIncrementalAndCalendarBoundaries(t *testing.T) {
	e, client := fixture(t, "2024-03-18")
	mustRun(t, e, "sync")
	history := e.Store.ByID("fixed-id")
	if len(history.Years) != 2 || history.Years[2023].Contributions["2023-12-31"] != 4 ||
		history.Years[2024].Contributions["2024-02-29"] != 12 ||
		!reflect.DeepEqual(history.Years[2023].Coverage, []archive.Range{{From: "2023-12-01", Through: "2023-12-31"}}) {
		t.Fatalf("wrong initial history: %+v", history)
	}
	file := filepath.Join(e.Store.Root, "old-login", "2024.json")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	client.calls = nil
	e.Now = e.Now.Add(4 * time.Hour)
	mustRun(t, e, "sync")
	after, err := os.ReadFile(file)
	if err != nil || string(before) != string(after) {
		t.Fatal("a no-op sync changed the persisted snapshot")
	}
	if len(client.calls) != 1 || client.calls[0].from != "2024-02-18" {
		t.Fatalf("expected one 30-day request, received %+v", client.calls)
	}

	client.calls = nil
	client.years = append(client.years, 2025)
	e.Now = date("2025-01-03")
	mustRun(t, e, "sync")
	history = e.Store.ByID("fixed-id")
	if len(history.Years[2024].Contributions) != 366 || len(history.Years[2025].Contributions) != 3 ||
		history.Years[2024].Contributions["2024-02-29"] != 12 {
		t.Fatalf("leap/year boundary coverage is wrong: %+v", client.calls)
	}

	client.calls = nil
	e.Now = date("2025-01-05")
	mustRun(t, e, "sync")
	if len(client.calls) != 2 || client.calls[1].from != "2024-12-07" || client.calls[1].through != "2024-12-31" {
		t.Fatalf("January rolling window must cover both years: %+v", client.calls)
	}
}

func TestMergesLegitimateReductionAndQuarantinesCollapse(t *testing.T) {
	e, client := fixture(t, "2024-03-18")
	mustRun(t, e, "sync")
	client.days["2024-02-29"] = 10
	e.Now = e.Now.AddDate(0, 0, 1)
	mustRun(t, e, "sync")
	old := e.Store.ByID(client.id).Years[2024]
	if old.Contributions["2024-02-29"] != 10 {
		t.Fatal("valid downward correction was ignored")
	}
	client.days["2024-02-29"] = 0
	e.Now = e.Now.AddDate(0, 0, 1)
	if err := e.Run(t.Context(), Options{Mode: "sync"}); err == nil ||
		!strings.Contains(err.Error(), "suspicious reduction") || !APIOnly(err) {
		t.Fatalf("expected quarantined collapse, got %v", err)
	}
	if updated := e.Store.ByID(client.id).Years[2024]; !reflect.DeepEqual(old, updated) {
		t.Fatal("quarantine changed an existing snapshot")
	}
	if err := e.Run(t.Context(), Options{Mode: "reconcile", Account: client.login, AcceptReductions: true}); err != nil {
		t.Fatal(err)
	}
	if count, present := e.Store.ByID(client.id).Years[2024].Contributions["2024-02-29"]; !present || count != 0 {
		t.Fatalf("reviewed day must be retained as explicit zero: %d, %t", count, present)
	}
}

func TestRenameAndAccountReplacement(t *testing.T) {
	e, client := fixture(t, "2024-03-18")
	mustRun(t, e, "sync")
	client.login, client.loginUnavailable = "new-login", true
	mustRun(t, e, "sync")
	history := e.Store.ByID(client.id)
	if history.Directory != "old-login" || history.Years[2024].Username != "new-login" ||
		len(e.Store.Histories) != 1 {
		t.Fatalf("rename created a new archive or lost the canonical login: %+v", history)
	}
	e.Config.Accounts[0].Username = "new-login"
	client.id, client.loginUnavailable = "unrelated-id", false
	if err := e.Run(t.Context(), Options{Mode: "sync"}); err == nil || !strings.Contains(err.Error(), "different GitHub account ID") {
		t.Fatalf("unexpected replacement result: %v", err)
	}
}

func TestDeletionAuthenticationAndPartialCoveragePreserveFiles(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		omit string
	}{
		{name: "deleted or suspended", err: api.ErrUnavailable},
		{name: "expired token", err: api.ErrAuth},
		{name: "missing day", omit: "2024-03-07"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, client := fixture(t, "2024-03-18")
			mustRun(t, e, "sync")
			old := e.Store.ByID(client.id).Years[2024]
			client.fail, client.omit = tc.err, tc.omit
			e.Now = e.Now.AddDate(0, 0, 1)
			err := e.Run(t.Context(), Options{Mode: "sync"})
			if err == nil || !APIOnly(err) || (tc.err != nil && !errors.Is(err, tc.err)) {
				t.Fatalf("expected safe rejection, received %v", err)
			}
			if current := e.Store.ByID(client.id).Years[2024]; !reflect.DeepEqual(old, current) {
				t.Fatal("archived calendar changed despite invalid source")
			}
		})
	}
}

func TestArchivedAccountSkipsNetworkAndRetainsHistory(t *testing.T) {
	e, client := fixture(t, "2024-03-18")
	mustRun(t, e, "sync")
	client.calls, client.fail = nil, fmt.Errorf("unexpected call")
	e.Config.Accounts[0].Status = "archived"
	mustRun(t, e, "reconcile")
	if len(client.calls) != 0 || len(e.Store.ByID(client.id).Years) != 2 {
		t.Fatal("archived account was fetched or lost coverage")
	}
}

func TestDuplicateStableIDNeverWrites(t *testing.T) {
	e, _ := fixture(t, "2024-03-18")
	e.Config.Accounts = append(e.Config.Accounts, config.Account{Username: "different-alias", Status: "active"})
	err := e.Run(t.Context(), Options{Mode: "sync"})
	if !errors.Is(err, errDuplicateID) || len(e.Store.Histories) != 0 {
		t.Fatalf("duplicate ID should reject all updates, got %v", err)
	}
}
