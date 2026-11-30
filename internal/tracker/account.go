package tracker

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/IzaanAnwar/IzaanAnwar/internal/archive"
	"github.com/IzaanAnwar/IzaanAnwar/internal/github"
)

func (e Engine) fetch(ctx context.Context, entry accountHistory, options Options, claimed map[string]string) (update, error) {
	a, history := entry.Account, entry.History
	today := day(e.Now)
	year := today.Year()
	yearStart := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	recentStart := today.AddDate(0, 0, 1-e.Config.RefreshWindowDays())
	probeStart := maxDate(yearStart, recentStart)
	calendar, err := e.Client.Calendar(ctx, a.Username, "", probeStart, dayEnd(today))
	expected := a.ID
	if history != nil {
		expected = history.ID
	}
	if errors.Is(err, github.ErrUnavailable) && expected != "" {
		calendar, err = e.Client.Calendar(ctx, a.Username, expected, probeStart, dayEnd(today))
	}
	if err != nil {
		return update{}, err
	}
	if expected != "" && calendar.ID != expected {
		return update{}, fmt.Errorf("username resolves to a different GitHub account ID, expected %s", expected)
	}
	if owner, exists := claimed[calendar.ID]; exists && owner != a.Username {
		return update{}, fmt.Errorf("%w: also configured as %s", errDuplicateID, owner)
	}
	claimed[calendar.ID] = a.Username

	if history == nil {
		history = e.Store.ByID(calendar.ID)
	}
	if history == nil {
		history = &archive.History{Directory: a.Username, Years: map[int]archive.Snapshot{}}
	}
	created := day(calendar.Created)
	if created.After(today) || created.Year() < 2008 ||
		(history.Created != "" && history.Created != created.Format(time.DateOnly)) {
		return update{}, errors.New("GitHub account creation date is invalid or differs from archive")
	}
	if a.Username != calendar.Login {
		fmt.Fprintf(e.Output, "%s: GitHub identifies the same account as @%s\n", a.Username, calendar.Login)
	}

	years := map[int]bool{year: true}
	for _, y := range calendar.Years {
		if y < created.Year() || y > year {
			return update{}, errors.New("invalid GitHub contribution year")
		}
		years[y] = true
	}
	for y := range history.Years {
		if y <= year {
			years[y] = true
		}
	}
	if options.Mode == "doctor" {
		fmt.Fprintf(e.Output, "%s: GitHub account ID %s, discovered years %v\n",
			calendar.Login, calendar.ID, slices.Sorted(maps.Keys(years)))
	}

	result := update{directory: history.Directory, login: calendar.Login}
	full := options.Mode == "reconcile" || options.Mode == "doctor"
	monthly := e.Now.UTC().Day() <= 3
	for _, y := range slices.Sorted(maps.Keys(years)) {
		start := maxDate(time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC), created)
		end := minDate(time.Date(y, 12, 31, 0, 0, 0, 0, time.UTC), today)
		old := history.Years[y]

		periodic := options.Mode == "sync" && monthly &&
			(y == year || (today.Month() == time.January && y == year-1))
		if len(old.Contributions) > 0 && !full && !periodic {
			missing := firstMissing(start, end, old.Contributions)
			if options.Mode == "backfill" && missing.IsZero() {
				continue
			}
			if recentStart.After(end) && missing.IsZero() {
				continue
			}
			if recentStart.After(end) || (!missing.IsZero() && missing.Before(recentStart)) {
				start = missing
			} else {
				start = maxDate(start, recentStart)
			}
		}

		fetched := calendar
		if !start.Equal(probeStart) || !end.Equal(today) {
			fetched, err = e.Client.Calendar(ctx, calendar.Login, calendar.ID, start, dayEnd(end))
			if err != nil {
				return update{}, fmt.Errorf("%d calendar: %w", y, err)
			}
		}
		if fetched.ID != calendar.ID || fetched.Login != calendar.Login || !fetched.Created.Equal(calendar.Created) {
			return update{}, fmt.Errorf("%d calendar identity changed during synchronization", y)
		}
		updated, err := validatedDays(fetched, start, end)
		if err != nil {
			return update{}, fmt.Errorf("%d calendar: %w", y, err)
		}
		result.checked++
		if options.Mode == "doctor" {
			fmt.Fprintf(e.Output, "  %d  %s to %s  %d dates  %d GitHub contributions  %d restricted (already in calendar)\n",
				y, start.Format(time.DateOnly), end.Format(time.DateOnly), len(updated), fetched.Total, fetched.Restricted)
			continue
		}
		if err := reduction(old.Contributions, updated); err != nil && !options.AcceptReductions {
			return update{}, fmt.Errorf("%d calendar kept for review: %w", y, err)
		}

		merged := make(map[string]int, len(old.Contributions)+len(updated))
		maps.Copy(merged, old.Contributions)
		maps.Copy(merged, updated)
		if maps.Equal(old.Contributions, merged) && old.Username == fetched.Login {
			continue
		}
		result.snapshots = append(result.snapshots, archive.Snapshot{
			SchemaVersion: 1, AccountID: calendar.ID, Username: fetched.Login, Year: y,
			AccountCreatedDate: created.Format(time.DateOnly), LastSuccessfulSync: e.Now.UTC().Truncate(time.Second),
			Source: archive.Source, Coverage: archive.Coverage(merged), Contributions: merged,
		})
	}
	return result, nil
}
