package render

import (
	"fmt"
	"time"
)

func heatmap(data summary, p palette) []byte {
	desc := "The dashed outline marks incomplete coverage. Shading shows the recorded count on each date."
	s := newSVG(p, 286, "Combined GitHub contributions", desc)
	s.text(32, 49, 27, 650, p.fg, "start", "Combined GitHub contributions")
	s.text(32, 76, 14, 400, p.muted, "start", "Last 365 days of the archive")
	if data.asOf.IsZero() {
		s.text(width/2, 158, 17, 500, p.muted, "middle", "No contribution archive yet")
		return s.finish()
	}
	start := data.asOf.AddDate(0, 0, -364)
	s.text(848, 75, 13, 500, p.muted, "end", start.Format("Jan 2, 2006")+" – "+data.asOf.Format("Jan 2, 2006"))
	offset := int(start.Weekday())
	for i, date := 0, start; i < 365; i, date = i+1, date.AddDate(0, 0, 1) {
		key := date.Format(time.DateOnly)
		entry := data.dates[key]
		x, y := 78+14*((i+offset)/7), 117+15*int(date.Weekday())
		if date.Day() == 1 || (i == 0 && start.Day() <= 13) {
			s.text(x, 106, 11, 500, p.muted, "start", date.Format("Jan"))
		}
		title := fmt.Sprintf("%s · %s recorded", key, number(entry.total))
		if entry.uncertain {
			title += " · incomplete coverage"
		}
		color := p.levels[level(entry.total)]
		if entry.total == 0 && entry.uncertain {
			color = p.bg
		}
		s.cell(x, y, color, entry.uncertain, title)
	}
	for i, label := range []string{"Mon", "Wed", "Fri"} {
		s.text(32, 141+i*30, 11, 500, p.muted, "start", label)
	}
	s.line(230)
	s.cell(32, 251, p.bg, true, "Incomplete coverage")
	s.text(51, 261, 12, 500, p.muted, "start", "Incomplete coverage")
	s.text(701, 261, 12, 500, p.muted, "end", "Less")
	for i, color := range p.levels {
		s.cell(714+i*15, 251, color, false, []string{"0", "1–9", "10–24", "25–99", "100+"}[i])
	}
	s.text(798, 261, 12, 500, p.muted, "start", "More")
	return s.finish()
}

func level(count int64) int {
	switch {
	case count >= 100:
		return 4
	case count >= 25:
		return 3
	case count >= 10:
		return 2
	case count >= 1:
		return 1
	default:
		return 0
	}
}
