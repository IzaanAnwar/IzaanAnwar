package github

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func rateMessage(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "rate limit") || strings.Contains(s, "abuse detection")
}

func rateWait(delay time.Duration) time.Duration {
	if delay <= 0 {
		return time.Minute
	}
	return delay
}

func retryDelay(headers http.Header, now time.Time) time.Duration {
	var delay time.Duration
	value := headers.Get("Retry-After")
	if seconds, err := strconv.ParseInt(value, 10, 32); err == nil && seconds > 0 {
		delay = time.Duration(seconds) * time.Second
	} else if reset, err := http.ParseTime(value); err == nil {
		delay = reset.Sub(now)
	}
	if headers.Get("X-RateLimit-Remaining") == "0" {
		if timestamp, err := strconv.ParseInt(headers.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			delay = max(delay, time.Unix(timestamp, 0).Sub(now)+time.Second)
		}
	}
	return delay
}

func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
