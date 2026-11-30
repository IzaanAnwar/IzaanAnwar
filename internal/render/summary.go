package render

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/IzaanAnwar/IzaanAnwar/internal/archive"
	"github.com/IzaanAnwar/IzaanAnwar/internal/config"
)

type Account struct {
	Username string
	Label    string
	Status   string
	History  *archive.History
}

func Accounts(cfg config.Config, store *archive.Store) ([]Account, error) {
	accounts := make([]Account, 0, len(cfg.Accounts))
	seen := map[string]bool{}
	for _, a := range cfg.Accounts {
		history, err := store.Match(a)
		if err != nil {
			return nil, err
		}
		login := a.Username
		if history != nil {
			if seen[history.ID] {
				return nil, fmt.Errorf("multiple configured accounts refer to archive ID %s", history.ID)
			}
			seen[history.ID] = true
			var latest time.Time
			for _, year := range slices.Sorted(maps.Keys(history.Years)) {
				snapshot := history.Years[year]
				if !snapshot.LastSuccessfulSync.Before(latest) {
					latest, login = snapshot.LastSuccessfulSync, snapshot.Username
				}
			}
		}
		accounts = append(accounts, Account{Username: login, Label: a.Label, Status: a.Status, History: history})
	}
	return accounts, nil
}

type dateCount struct {
	total     int64
	uncertain bool
}

type summary struct {
	dates      map[string]dateCount
	annual     map[int]int64
	accounts   []accountSummary
	asOf       time.Time
	activeDays int
	current    int
	longest    int
	lifetime   int64
}

type accountSummary struct {
	Account
	total   int64
	synced  time.Time
	days    map[string]int
	created string
}

func summarize(accounts []Account) summary {
	s := summary{dates: make(map[string]dateCount), annual: make(map[int]int64)}
	first, last := "", ""
	for _, a := range accounts {
		row := accountSummary{Account: a, days: make(map[string]int)}
		if a.History != nil {
			row.created = a.History.Created
			for year, snapshot := range a.History.Years {
				if _, exists := s.annual[year]; !exists {
					s.annual[year] = 0
				}
				for date, count := range snapshot.Contributions {
					row.days[date] = count
					row.total += int64(count)
					s.annual[year] += int64(count)
					if date < first || first == "" {
						first = date
					}
					last = max(last, date)
				}
				if snapshot.LastSuccessfulSync.After(row.synced) {
					row.synced = snapshot.LastSuccessfulSync
				}
			}
		}
		s.lifetime += row.total
		s.accounts = append(s.accounts, row)
	}
	if last == "" {
		return s
	}

	start, _ := time.Parse(time.DateOnly, first)
	s.asOf, _ = time.Parse(time.DateOnly, last)
	// Include all chart dates, even if no source has returned them.
	start = startOfDisplay(start, s.asOf)
	for date := start; !date.After(s.asOf); date = date.AddDate(0, 0, 1) {
		key := date.Format(time.DateOnly)
		entry := dateCount{}
		eligible := false
		for _, a := range s.accounts {
			if a.created != "" && key < a.created {
				continue
			}
			eligible = true
			count, covered := a.days[key]
			entry.total += int64(count)
			entry.uncertain = entry.uncertain || !covered
		}
		entry.uncertain = entry.uncertain || !eligible
		s.dates[key] = entry
		if entry.total > 0 {
			s.activeDays++
			s.current++
			s.longest = max(s.longest, s.current)
		} else {
			s.current = 0
		}
	}
	return s
}

func startOfDisplay(first, last time.Time) time.Time {
	start := last.AddDate(0, 0, -364)
	if first.Before(start) {
		return first
	}
	return start
}
