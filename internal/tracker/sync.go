package tracker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/IzaanAnwar/IzaanAnwar/internal/archive"
	"github.com/IzaanAnwar/IzaanAnwar/internal/config"
	"github.com/IzaanAnwar/IzaanAnwar/internal/github"
)

type Client interface {
	Calendar(context.Context, string, string, time.Time, time.Time) (github.Calendar, error)
}

type Options struct {
	Mode             string
	Account          string
	AcceptReductions bool
}

type Engine struct {
	Config config.Config
	Store  *archive.Store
	Client Client
	Now    time.Time
	Output io.Writer
}

type accountError struct{ error }

func (e accountError) Unwrap() error { return e.error }

// APIOnly reports whether a sync error consists entirely of rejected account reads.
// Other accounts may have succeeded and their validated snapshots can still be published.
func APIOnly(err error) bool {
	var group interface{ Unwrap() []error }
	if errors.As(err, &group) {
		for _, cause := range group.Unwrap() {
			if !APIOnly(cause) {
				return false
			}
		}
		return true
	}
	var rejected accountError
	return errors.As(err, &rejected)
}

type accountHistory struct {
	Account config.Account
	History *archive.History
}

func (e Engine) histories() ([]accountHistory, error) {
	accounts := make([]accountHistory, 0, len(e.Config.Accounts))
	seen := map[string]string{}
	for _, account := range e.Config.Accounts {
		history, err := e.Store.Match(account)
		if err != nil {
			return nil, err
		}
		id := account.ID
		if history != nil {
			id = history.ID
		}
		if id != "" {
			if other, exists := seen[id]; exists {
				return nil, fmt.Errorf("%s and %s refer to the same GitHub account", other, account.Username)
			}
			seen[id] = account.Username
		}
		accounts = append(accounts, accountHistory{account, history})
	}
	return accounts, nil
}

func (e Engine) Run(ctx context.Context, options Options) error {
	accounts, err := e.histories()
	if err != nil {
		return err
	}

	claimed := map[string]string{}
	for _, entry := range accounts {
		if entry.Account.ID != "" {
			claimed[entry.Account.ID] = entry.Account.Username
		}
		if entry.History != nil {
			claimed[entry.History.ID] = entry.Account.Username
		}
	}

	var failures []error
	var updates []update
	matched := false
	for _, entry := range accounts {
		a := entry.Account
		if options.Account != "" && !strings.EqualFold(a.Username, options.Account) {
			continue
		}
		matched = true
		if a.Status == "archived" {
			fmt.Fprintf(e.Output, "%s: archived, skipped GitHub fetch\n", a.Username)
			continue
		}
		result, err := e.fetch(ctx, entry, options, claimed)
		if err != nil {
			failures = append(failures, accountError{fmt.Errorf("%s: %w", a.Username, err)})
			if errors.Is(err, github.ErrAuth) || errors.Is(err, github.ErrRateLimit) || ctx.Err() != nil {
				break
			}
			continue
		}
		updates = append(updates, result)
	}
	if !matched {
		return fmt.Errorf("unknown configured account %q", options.Account)
	}

	// Validate and fetch before writing. A repository-wide token/rate failure or a
	// duplicate remote identity must never leave a partially refreshed archive.
	for _, failure := range failures {
		if errors.Is(failure, github.ErrAuth) || errors.Is(failure, github.ErrRateLimit) ||
			errors.Is(failure, errDuplicateID) || ctx.Err() != nil {
			return errors.Join(failures...)
		}
	}
	for _, result := range updates {
		for _, snapshot := range result.snapshots {
			if err := e.Store.Save(result.directory, snapshot); err != nil {
				return fmt.Errorf("save %s %d: %w", result.directory, snapshot.Year, err)
			}
		}
		if options.Mode != "doctor" {
			fmt.Fprintf(e.Output, "%s: checked %d calendar year(s), updated %d snapshot(s)\n",
				result.login, result.checked, len(result.snapshots))
		}
	}
	return errors.Join(failures...)
}

var errDuplicateID = errors.New("duplicate GitHub account ID in configuration")

type update struct {
	directory string
	login     string
	checked   int
	snapshots []archive.Snapshot
}
