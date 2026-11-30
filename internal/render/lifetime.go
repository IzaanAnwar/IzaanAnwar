package render

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
)

func lifetime(data summary, p palette) []byte {
	years := slices.Sorted(maps.Keys(data.annual))
	annualY := 240 + len(data.accounts)*58
	height := annualY + 105 + 31*len(years)
	s := newSVG(p, height, "Engineering contributions", "Recorded GitHub contributions across the configured accounts, followed by account totals and annual history.")
	s.text(32, 49, 27, 650, p.fg, "start", "Engineering contributions")
	s.text(32, 76, 14, 400, p.muted, "start", "GitHub contribution archive")
	if !data.asOf.IsZero() {
		s.text(848, 75, 13, 500, p.muted, "end", "Recorded through "+data.asOf.Format("Jan 2, 2006"))
	}
	yearLabel := "This year"
	if !data.asOf.IsZero() {
		yearLabel = fmt.Sprintf("%d recorded", data.asOf.Year())
	}
	totals := []struct {
		label string
		value string
	}{
		{"Lifetime recorded", number(data.lifetime)},
		{yearLabel, number(data.annual[data.asOf.Year()])},
		{"Active days", strconv.Itoa(data.activeDays)},
		{"Current streak", streak(data.current)},
		{"Longest streak", streak(data.longest)},
	}
	for i, metric := range totals {
		x := 32 + 165*i
		s.rect(x, 100, 155, 83, 10, p.panel)
		s.text(x+14, 128, 12, 550, p.muted, "start", metric.label)
		s.text(x+14, 161, 24, 700, p.fg, "start", metric.value)
	}
	s.text(32, 221, 17, 650, p.fg, "start", "Contribution breakdown")
	s.text(848, 221, 13, 500, p.muted, "end", fmt.Sprintf("%d configured accounts", len(data.accounts)))
	for i, account := range data.accounts {
		y := 244 + 58*i
		s.line(y - 4)
		fmt.Fprintf(s, "<a href=\"https://github.com/%s\">\n", account.Username)
		s.text(32, y+18, 14, 650, p.fg, "start", shorten(account.Label, 52))
		s.text(32, y+37, 12, 500, p.accent, "start", "@"+account.Username)
		s.WriteString("</a>\n")
		status := "Active"
		if account.Status == "archived" {
			status = "Archived"
		}
		synced := "Awaiting first sync"
		if !account.synced.IsZero() {
			synced = "Updated " + account.synced.UTC().Format("Jan 2, 2006")
		}
		s.text(594, y+18, 13, 650, p.fg, "end", status)
		s.text(594, y+37, 12, 400, p.muted, "end", synced)
		s.text(848, y+18, 16, 700, p.fg, "end", number(account.total))
		if data.lifetime > 0 {
			s.text(848, y+37, 12, 400, p.muted, "end", fmt.Sprintf("%.1f%% of recorded", 100*float64(account.total)/float64(data.lifetime)))
		}
	}
	s.line(annualY)
	s.text(32, annualY+32, 17, 650, p.fg, "start", "Annual activity")
	var peak int64
	for _, total := range data.annual {
		peak = max(peak, total)
	}
	if len(years) == 0 {
		s.text(32, annualY+65, 14, 400, p.muted, "start", "No years recorded yet")
	}
	for i, year := range years {
		y := annualY + 58 + 31*i
		s.text(32, y+6, 13, 550, p.fg, "start", strconv.Itoa(year))
		s.rect(100, y-5, 660, 12, 6, p.panel)
		if total := data.annual[year]; total > 0 {
			w := max(6, int(660*float64(total)/float64(peak)))
			s.rect(100, y-5, w, 12, 6, p.accent)
		}
		s.text(848, y+6, 13, 650, p.fg, "end", number(data.annual[year]))
	}
	s.text(32, height-22, 12, 400, p.muted, "start", "Streaks use consecutive days with a recorded contribution. Counts reflect available coverage.")
	return s.finish()
}

func shorten(s string, limit int) string {
	characters := []rune(s)
	if len(characters) <= limit {
		return s
	}
	return string(characters[:limit-1]) + "…"
}

func streak(days int) string {
	if days == 1 {
		return "1 day"
	}
	return strconv.Itoa(days) + " days"
}
