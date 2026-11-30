package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/IzaanAnwar/IzaanAnwar/internal/config"
)

var (
	ErrAuth        = errors.New("GitHub GraphQL authentication or permissions rejected")
	ErrUnavailable = errors.New("GitHub account unavailable (missing, suspended, or inaccessible)")
	ErrRateLimit   = errors.New("GitHub GraphQL rate limited")
)

type Client struct {
	token string
	http  *http.Client
	wait  func(context.Context, time.Duration) error
}

const endpoint = "https://api.github.com/graphql"

func New(token string) *Client {
	return &Client{
		token: token, wait: wait,
		http: &http.Client{
			Timeout: 15 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// Viewer verifies a user credential before it is used as the workflow's fallback.
func (c *Client) Viewer(ctx context.Context) (string, error) {
	var response struct{ Viewer *struct{ Login string } }
	if err := c.query(ctx, "query { viewer { login } }", nil, &response); err != nil {
		return "", err
	}
	if response.Viewer == nil || !config.ValidLogin(response.Viewer.Login) {
		return "", errors.New("GitHub returned no authenticated user")
	}
	return response.Viewer.Login, nil
}

func (c *Client) query(ctx context.Context, query string, variables map[string]string, output any) error {
	if strings.TrimSpace(c.token) == "" {
		return errors.New("set GH_TOKEN to a personal GitHub credential or use the repository's workflow token")
	}
	payload, err := json.Marshal(struct {
		Query     string            `json:"query"`
		Variables map[string]string `json:"variables,omitempty"`
	}{query, variables})
	if err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		err, retry, retryAfter := c.request(ctx, payload, output)
		if !retry || attempt == 2 {
			return err
		}
		delay := max(time.Second<<attempt, retryAfter)
		if delay > 65*time.Second {
			return fmt.Errorf("%w; retry after GitHub's reset window", err)
		}
		if err := c.wait(ctx, delay); err != nil {
			return err
		}
	}
}

func (c *Client) request(ctx context.Context, payload []byte, output any) (error, bool, time.Duration) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("could not build GitHub GraphQL request"), false, 0
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "profile-contribution-tracker")
	request.Header.Set("X-Github-Next-Global-ID", "1")
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err(), false, 0
		}
		return fmt.Errorf("GitHub GraphQL transport failure: %w", err), true, 0
	}
	defer response.Body.Close()
	reset := retryDelay(response.Header, time.Now())
	status := response.StatusCode
	if status == http.StatusUnauthorized {
		return ErrAuth, false, 0
	}
	exhausted := response.Header.Get("X-RateLimit-Remaining") == "0"
	if status == http.StatusTooManyRequests || (status == http.StatusForbidden && (exhausted || reset > 0)) {
		return ErrRateLimit, true, rateWait(reset)
	}
	if status == http.StatusForbidden {
		var body struct{ Message string }
		_ = json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&body)
		if rateMessage(body.Message) {
			return ErrRateLimit, true, rateWait(reset)
		}
		return ErrAuth, false, 0
	}
	if status != http.StatusOK {
		return fmt.Errorf("GitHub GraphQL returned HTTP %d", status), status >= 500, reset
	}

	var envelope struct {
		Data   json.RawMessage
		Errors []struct {
			Type    string
			Message string
		}
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 4<<20))
	if err := decoder.Decode(&envelope); err != nil {
		return errors.New("invalid GitHub GraphQL response"), true, 0
	}
	var trailing json.RawMessage
	if decoder.Decode(&trailing) != io.EOF {
		return errors.New("unexpected data after GitHub GraphQL response"), true, 0
	}
	if len(envelope.Errors) > 0 {
		allMissing := true
		var denied bool
		for _, e := range envelope.Errors {
			if e.Type == "RATE_LIMITED" || rateMessage(e.Message) {
				return ErrRateLimit, true, rateWait(reset)
			}
			denied = denied || e.Type == "FORBIDDEN" || e.Type == "UNAUTHORIZED"
			allMissing = allMissing && e.Type == "NOT_FOUND"
		}
		if denied {
			return ErrAuth, false, 0
		}
		if allMissing {
			return ErrUnavailable, false, 0
		}
		return errors.New("GitHub GraphQL returned errors; rejected the entire response"), false, 0
	}
	if len(envelope.Data) == 0 || bytes.Equal(envelope.Data, []byte("null")) ||
		json.Unmarshal(envelope.Data, output) != nil {
		return errors.New("GitHub GraphQL response has invalid or missing data"), false, 0
	}
	return nil, false, 0
}
