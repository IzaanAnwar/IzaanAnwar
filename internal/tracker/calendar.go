package tracker

import (
	"fmt"
	"time"

	"github.com/IzaanAnwar/IzaanAnwar/internal/github"
)

func validatedDays(calendar github.Calendar, start, end time.Time) (map[string]int, error) {
	if missing := firstMissing(start, end, calendar.Days); !missing.IsZero() {
		return nil, fmt.Errorf("GitHub did not confirm %s", missing.Format(time.DateOnly))
	}
	updated := make(map[string]int)
	for date := start; !date.After(end); date = date.AddDate(0, 0, 1) {
		key := date.Format(time.DateOnly)
		updated[key] = calendar.Days[key]
	}
	for date, count := range calendar.Days {
		if _, expected := updated[date]; !expected && count != 0 {
			return nil, fmt.Errorf("GitHub returned out-of-range activity for %s", date)
		}
	}
	return updated, nil
}

func firstMissing(start, end time.Time, days map[string]int) time.Time {
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if _, ok := days[d.Format(time.DateOnly)]; !ok {
			return d
		}
	}
	return time.Time{}
}

func reduction(old, fresh map[string]int) error {
	var before, after, drops int64
	droppedDays := 0
	for date, freshCount := range fresh {
		if oldCount, covered := old[date]; covered {
			before += int64(oldCount)
			after += int64(freshCount)
			if oldCount > freshCount {
				drops += int64(oldCount - freshCount)
				droppedDays++
			}
		}
	}
	if (before > 0 && after == 0) ||
		(before-after >= 5 && (before-after)*100 >= before*35) ||
		(droppedDays >= 3 && drops >= 10 && drops*100 >= before*50) {
		return fmt.Errorf("suspicious reduction across overlapping dates (%d to %d, %d removed across %d days)",
			before, after, drops, droppedDays)
	}
	return nil
}

func day(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }

func dayEnd(d time.Time) time.Time { return d.Add(24*time.Hour - time.Second) }

func maxDate(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func minDate(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
