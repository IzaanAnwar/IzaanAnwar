package archive

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/IzaanAnwar/IzaanAnwar/internal/config"
)

const Source = "github_graphql"

type Range struct {
	From    string `json:"from"`
	Through string `json:"through"`
}

type Snapshot struct {
	SchemaVersion      int            `json:"schema_version"`
	AccountID          string         `json:"account_id"`
	Username           string         `json:"username"`
	Year               int            `json:"year"`
	AccountCreatedDate string         `json:"account_created_date"`
	LastSuccessfulSync time.Time      `json:"last_successful_sync"`
	Source             string         `json:"source"`
	Coverage           []Range        `json:"coverage"`
	Contributions      map[string]int `json:"contributions"`
}

func (s Snapshot) Validate() error {
	if s.SchemaVersion != 1 || s.AccountID == "" ||
		strings.IndexFunc(s.AccountID, unicode.IsSpace) >= 0 || !config.ValidLogin(s.Username) ||
		s.Year < 2008 || s.Year > 9999 || s.Source != Source || s.LastSuccessfulSync.IsZero() ||
		len(s.Contributions) == 0 {
		return errors.New("invalid snapshot metadata")
	}
	if _, err := time.Parse(time.DateOnly, s.AccountCreatedDate); err != nil {
		return errors.New("invalid account creation date")
	}
	for date, count := range s.Contributions {
		day, err := time.Parse(time.DateOnly, date)
		if err != nil || day.Year() != s.Year || count < 0 || count > 1<<31-1 || date < s.AccountCreatedDate {
			return fmt.Errorf("invalid contribution entry %q", date)
		}
	}
	if !slices.Equal(Coverage(s.Contributions), s.Coverage) {
		return errors.New("coverage does not match recorded dates")
	}
	return nil
}

func Coverage(days map[string]int) []Range {
	var ranges []Range
	previous := ""
	for _, day := range slices.Sorted(maps.Keys(days)) {
		if day != previous || len(ranges) == 0 {
			ranges = append(ranges, Range{From: day, Through: day})
		} else {
			ranges[len(ranges)-1].Through = day
		}
		date, _ := time.Parse(time.DateOnly, day)
		previous = date.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	return ranges
}
