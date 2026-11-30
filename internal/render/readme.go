package render

import (
	"fmt"
	"os"
	"strings"

	"github.com/IzaanAnwar/IzaanAnwar/internal/archive"
)

const begin = "<!-- BEGIN CONTRIBUTION TRACKER -->"
const end = "<!-- END CONTRIBUTION TRACKER -->"

func updateREADME(path string, accounts []Account) error {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	block := readmeBlock(accounts)
	readme := string(data)
	start, finish := strings.Index(readme, begin), strings.Index(readme, end)
	switch {
	case start == -1 && finish == -1:
		if len(readme) > 0 {
			readme += "\n\n"
		}
		readme += block + "\n"
	case start >= 0 && finish > start && strings.Count(readme, begin) == 1 && strings.Count(readme, end) == 1:
		readme = readme[:start] + block + readme[finish+len(end):]
	default:
		return fmt.Errorf("%s has invalid contribution tracker markers", path)
	}
	return archive.WriteFile(path, []byte(readme))
}

func readmeBlock(accounts []Account) string {
	var block strings.Builder
	block.WriteString(begin + "\n\n## Engineering contributions\n\n")
	for _, pair := range []struct{ name, alt string }{
		{"contributions", "Combined GitHub contribution heatmap for the last 365 archived days"},
		{"lifetime-stats", "Recorded GitHub contribution totals, streaks, account breakdown, and annual activity"},
	} {
		fmt.Fprintf(&block, "<picture>\n  <source media=\"(prefers-color-scheme: dark)\" srcset=\"./assets/%s-dark.svg\">\n  <img alt=\"%s\" src=\"./assets/%s.svg\">\n</picture>\n\n", pair.name, pair.alt, pair.name)
	}
	block.WriteString("GitHub accounts")
	for i, a := range accounts {
		if i == 0 {
			block.WriteString(" · ")
		} else {
			block.WriteString(" / ")
		}
		fmt.Fprintf(&block, "[@%s](https://github.com/%s)", a.Username, a.Username)
	}
	block.WriteString("\n\n[How the archive works](./CONTRIBUTIONS.md)\n\n" + end)
	return block.String()
}
