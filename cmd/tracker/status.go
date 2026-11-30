package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/IzaanAnwar/IzaanAnwar/internal/archive"
	"github.com/IzaanAnwar/IzaanAnwar/internal/config"
	"github.com/IzaanAnwar/IzaanAnwar/internal/render"
)

func status(cfg config.Config, store *archive.Store, stdout io.Writer, report func(error, int) int) int {
	accounts, err := render.Accounts(cfg, store)
	if err != nil {
		return report(err, failure)
	}
	configured := map[string]bool{}
	for _, a := range accounts {
		fmt.Fprintf(stdout, "%s (@%s) — %s\n", a.Label, a.Username, a.Status)
		if a.History == nil {
			fmt.Fprintln(stdout, "  no local coverage")
			continue
		}
		configured[a.History.ID] = true
		fmt.Fprintf(stdout, "  %s · data/%s\n", a.History.ID, a.History.Directory)
		for _, year := range slices.Sorted(maps.Keys(a.History.Years)) {
			snapshot := a.History.Years[year]
			var total int64
			for _, count := range snapshot.Contributions {
				total += int64(count)
			}
			fmt.Fprintf(stdout, "  %d  %d dates  %d GitHub contributions  updated %s\n",
				year, len(snapshot.Contributions), total, snapshot.LastSuccessfulSync.Format(time.RFC3339))
			for _, coverage := range snapshot.Coverage {
				fmt.Fprintf(stdout, "        %s to %s\n", coverage.From, coverage.Through)
			}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(store.Histories)) {
		history := store.Histories[key]
		if !configured[history.ID] {
			fmt.Fprintf(stdout, "Unconfigured archive retained at data/%s (%s)\n", history.Directory, history.ID)
		}
	}
	return 0
}
