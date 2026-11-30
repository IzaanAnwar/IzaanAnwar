package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const valid = `{
  "data":{"user":{"id":"account-123","login":"example","createdAt":"2020-01-01T00:00:00Z",
  "contributionsCollection":{"contributionYears":[2024,2023],"restrictedContributionsCount":2,
  "contributionCalendar":{"totalContributions":3,"weeks":[{"contributionDays":[
  {"date":"2024-02-28","contributionCount":3},{"date":"2024-02-29","contributionCount":0}]}]}}}}}`

func queryTestCalendar(t *testing.T, client *Client) (Calendar, error) {
	t.Helper()
	start := time.Date(2024, 2, 28, 0, 0, 0, 0, time.UTC)
	return client.Calendar(t.Context(), "example", "", start, start.Add(48*time.Hour-time.Second))
}

func TestCalendarReadsCalendarOnceAndKeepsConfirmedZero(t *testing.T) {
	client := mockClient(func(w http.ResponseWriter, req *http.Request) {
		var request struct {
			Query     string
			Variables map[string]string
		}
		if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
			t.Errorf("invalid request: %v", err)
		}
		if req.Method != "POST" || req.Header.Get("Authorization") != "Bearer sample" ||
			request.Variables["login"] != "example" ||
			request.Variables["to"] != "2024-02-29T23:59:59Z" ||
			!strings.Contains(request.Query, "contributionYears restrictedContributionsCount") {
			t.Errorf("unexpected request: %+v", request)
		}
		fmt.Fprint(w, valid)
	}, wait)

	result, err := queryTestCalendar(t, client)
	if err != nil {
		t.Fatal(err)
	}
	if count, exists := result.Days["2024-02-29"]; !exists || count != 0 {
		t.Errorf("zero leap day missing: %+v", result.Days)
	}
	if result.Total != 3 || result.Restricted != 2 || result.Days["2024-02-28"] != 3 {
		t.Errorf("unexpected totals: %+v", result)
	}
}

func TestGitHubResponseRejection(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		want       error
	}{
		{"expired credential", "", 401, ErrAuth},
		{"missing account", `{"data":{"user":null},"errors":[{"type":"NOT_FOUND"}]}`, 200, ErrUnavailable},
		{"missing user", `{"data":{"user":null}}`, 200, ErrUnavailable},
		{"permissions", `{"data":{"user":null},"errors":[{"type":"FORBIDDEN"}]}`, 200, ErrAuth},
		{"partial GraphQL data", strings.Replace(valid, `"data":`, `"errors":[{"type":"OTHER"}],"data":`, 1), 200, nil},
		{"empty calendar", `{"data":{"user":{"id":"123","login":"example","createdAt":"2020-01-01T00:00:00Z","contributionsCollection":{"contributionYears":[],"restrictedContributionsCount":0,"contributionCalendar":{"totalContributions":0,"weeks":[]}}}}}`, 200, nil},
		{"duplicate date", strings.Replace(valid, "2024-02-29", "2024-02-28", 1), 200, nil},
		{"missing count", strings.Replace(valid, `,"contributionCount":0`, "", 1), 200, nil},
		{"invalid total", strings.Replace(valid, `"totalContributions":3`, `"totalContributions":4`, 1), 200, nil},
		{"trailing data", valid + `{}`, 200, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := mockClient(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}, func(context.Context, time.Duration) error { return nil })
			if _, err := queryTestCalendar(t, client); err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("received %v, expected response rejection %v", err, tc.want)
			}
		})
	}
}

func TestRateLimitRetriesAndBounds(t *testing.T) {
	for _, tc := range []struct {
		name       string
		retryAfter string
		graphql    bool
		succeed    bool
		wantCalls  int
		wantDelays []time.Duration
	}{
		{"HTTP retry after then success", "3", false, true, 2, []time.Duration{3 * time.Second}},
		{"GraphQL rate limit retries are bounded", "1", true, false, 3, []time.Duration{time.Second, 2 * time.Second}},
		{"reset outside budget", "120", false, false, 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			var delays []time.Duration
			client := mockClient(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				if calls > 1 && tc.succeed {
					fmt.Fprint(w, valid)
					return
				}
				w.Header().Set("Retry-After", tc.retryAfter)
				if tc.graphql {
					fmt.Fprint(w, `{"errors":[{"type":"RATE_LIMITED"}]}`)
					return
				}
				w.WriteHeader(429)
			}, func(_ context.Context, delay time.Duration) error {
				delays = append(delays, delay)
				return nil
			})
			_, err := queryTestCalendar(t, client)
			if (tc.succeed && err != nil) || (!tc.succeed && !errors.Is(err, ErrRateLimit)) ||
				calls != tc.wantCalls || fmt.Sprint(delays) != fmt.Sprint(tc.wantDelays) {
				t.Fatalf("result %v, %d calls, delays %v", err, calls, delays)
			}
		})
	}
}

type graphQLTransport func(*http.Request) (*http.Response, error)

func (transport graphQLTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func mockClient(handler http.HandlerFunc, delay func(context.Context, time.Duration) error) *Client {
	client := New("sample")
	client.wait = delay
	client.http.Transport = graphQLTransport(func(req *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		defer req.Body.Close()
		handler.ServeHTTP(recorder, req)
		return recorder.Result(), nil
	})
	return client
}
