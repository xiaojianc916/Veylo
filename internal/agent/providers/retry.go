package providers

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// HTTPError is a non-200 provider response. It is a stable type so retry and
// error handling do not parse strings.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("provider returned HTTP %d: %s", e.Status, e.Body)
}

// Retryable reports whether a request may be retried safely. Streaming
// responses that fail mid-stream are not retried: their partial output was
// already shown and recorded.
func Retryable(err error) bool {
	if err == nil {
		return false
	}
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.Status == 429 || httpErr.Status >= 500
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{"connection reset", "connection refused", "timeout", "temporarily unavailable", "eof", "broken pipe"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// StreamWithRetry starts a provider stream, retrying transient failures with
// exponential backoff before any content arrives.
func StreamWithRetry(ctx context.Context, client Client, req Request) (<-chan Event, error) {
	const attempts = 3
	var last error
	backoff := 800 * time.Millisecond
	for i := 0; i < attempts; i++ {
		ch, err := client.Stream(ctx, req)
		if err == nil {
			return ch, nil
		}
		last = err
		if !Retryable(err) || i == attempts-1 {
			break
		}
		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, ctx.Err()
		case <-t.C:
		}
		backoff *= 2
	}
	return nil, last
}
