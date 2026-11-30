package github

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/IzaanAnwar/IzaanAnwar/internal/config"
)

const calendarFields = `
  id login createdAt
  contributionsCollection(from: $from, to: $to) {
    contributionYears restrictedContributionsCount
    contributionCalendar {
      totalContributions
      weeks { contributionDays { date contributionCount } }
    }
  }`

const loginQuery = `query Contributions($login: String!, $from: DateTime!, $to: DateTime!) {
  user(login: $login) {` + calendarFields + `}
}`

const idQuery = `query ContributionsByID($id: ID!, $from: DateTime!, $to: DateTime!) {
  user: node(id: $id) { ... on User {` + calendarFields + `} }
}`

type Calendar struct {
	ID         string
	Login      string
	Created    time.Time
	Years      []int
	Restricted int
	Total      int64
	Days       map[string]int
}

type calendarResponse struct {
	User *struct {
		ID         string
		Login      string
		CreatedAt  time.Time
		Collection *struct {
			Years      *[]int `json:"contributionYears"`
			Restricted *int   `json:"restrictedContributionsCount"`
			Calendar   *struct {
				Total *int64 `json:"totalContributions"`
				Weeks *[]struct {
					Days *[]struct {
						Date  string
						Count *int `json:"contributionCount"`
					} `json:"contributionDays"`
				}
			} `json:"contributionCalendar"`
		} `json:"contributionsCollection"`
	}
}

func (c *Client) Calendar(ctx context.Context, login, id string, from, through time.Time) (Calendar, error) {
	query, key, selector := loginQuery, "login", login
	if id != "" {
		query, key, selector = idQuery, "id", id
	}
	var response calendarResponse
	err := c.query(ctx, query, map[string]string{
		key:    selector,
		"from": from.Format(time.RFC3339),
		"to":   through.Format(time.RFC3339),
	}, &response)
	if err != nil {
		return Calendar{}, err
	}
	user := response.User
	if user == nil {
		return Calendar{}, ErrUnavailable
	}
	if user.ID == "" || !config.ValidLogin(user.Login) || user.CreatedAt.IsZero() {
		if id != "" && user.ID == "" && user.Login == "" && user.Collection == nil {
			return Calendar{}, ErrUnavailable
		}
		return Calendar{}, errors.New("incomplete GitHub account metadata")
	}
	col := user.Collection
	if col == nil || col.Years == nil || col.Restricted == nil || *col.Restricted < 0 ||
		col.Calendar == nil || col.Calendar.Total == nil || col.Calendar.Weeks == nil {
		return Calendar{}, errors.New("incomplete GitHub contribution calendar")
	}
	result := Calendar{
		ID: user.ID, Login: user.Login, Created: user.CreatedAt.UTC(), Years: *col.Years,
		Restricted: *col.Restricted, Total: *col.Calendar.Total, Days: make(map[string]int),
	}
	var sum int64
	for _, week := range *col.Calendar.Weeks {
		if week.Days == nil {
			return Calendar{}, errors.New("incomplete GitHub contribution week")
		}
		for _, entry := range *week.Days {
			if _, err := time.Parse(time.DateOnly, entry.Date); err != nil ||
				entry.Count == nil || *entry.Count < 0 || *entry.Count > 1<<31-1 {
				return Calendar{}, errors.New("invalid GitHub contribution day")
			}
			if _, exists := result.Days[entry.Date]; exists {
				return Calendar{}, fmt.Errorf("duplicate GitHub contribution date %s", entry.Date)
			}
			result.Days[entry.Date] = *entry.Count
			sum += int64(*entry.Count)
		}
	}
	if len(result.Days) == 0 || sum != result.Total || int64(result.Restricted) > sum {
		return Calendar{}, errors.New("empty or inconsistent GitHub calendar totals")
	}
	return result, nil
}
