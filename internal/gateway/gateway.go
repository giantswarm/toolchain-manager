// Package gateway posts a notice that asks for nothing into a team's Slack
// channel through klaus-gateway's team-review endpoint (POST /notices). The
// manager authenticates with its own
// projected ServiceAccount token for the gateway's audience, which the
// gateway verifies through the TokenReview API and its allow-list.
//
// A notice posted with a key is sent with the Idempotency-Key header
// (draft-ietf-httpapi-idempotency-key-header): the gateway posts it once
// however often it is sent, so the client sends it again after a lost answer.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Client posts to klaus-gateway.
type Client struct {
	// URL is klaus-gateway's base URL, http(s)://host[:port].
	URL string
	// TokenFile holds the projected ServiceAccount token, read on every
	// post since the kubelet rotates it.
	TokenFile string
	HTTP      *http.Client
}

// Notice is a message that asks for nothing.
type Notice struct {
	Team         string   `json:"team"`
	Channel      string   `json:"channel"`
	Text         string   `json:"text"`
	Link         string   `json:"link,omitempty"`
	PullRequests []string `json:"pullRequests,omitempty"`
}

// textMax is the gateway's bound on a text.
const textMax = 3000

// sendAttempts bounds how often a request with an Idempotency-Key is sent, and
// retryWaitMax the wait between two sends.
const (
	sendAttempts = 3
	retryWaitMax = 5 * time.Second
)

// Notice posts a notice into a team's channel. key, when not empty, is the
// notice's Idempotency-Key: at most 128 bytes of printable ASCII, the same
// every time the same notice is posted.
func (c *Client) Notice(ctx context.Context, team, channel, text, link, key string) error {
	return c.post(ctx, "/notices", Notice{Team: team, Channel: channel, Text: clip(text), Link: link}, key)
}

// post sends in to path once, or, with a key, up to sendAttempts times while
// the answer is lost or the gateway says to come back: a request still
// running under the key (409) or a store that did not answer (503).
func (c *Client) post(ctx context.Context, path string, in any, key string) error {
	attempts := 1
	if key != "" {
		attempts = sendAttempts
	}
	for attempt := 1; ; attempt++ {
		wait, err := c.send(ctx, path, in, key)
		if err == nil || wait < 0 || attempt == attempts {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
	}
}

// send makes one request. wait is how long to wait before sending it again,
// negative when sending it again cannot change the answer.
func (c *Client) send(ctx context.Context, path string, in any, key string) (time.Duration, error) {
	token, err := os.ReadFile(c.TokenFile)
	if err != nil {
		return -1, fmt.Errorf("read the ServiceAccount token for klaus-gateway: %w", err)
	}
	body, err := json.Marshal(in)
	if err != nil {
		return -1, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(c.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return -1, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", strconv.Quote(key))
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return time.Second, fmt.Errorf("klaus-gateway POST %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		err := fmt.Errorf("klaus-gateway POST %s: %s: %s", path, resp.Status, strings.TrimSpace(string(msg)))
		if resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusServiceUnavailable {
			return retryAfter(resp.Header.Get("Retry-After")), err
		}
		return -1, err
	}
	return 0, nil
}

// retryAfter reads a Retry-After of delay-seconds (RFC 9110 section 10.2.3),
// one second when there is none, at most retryWaitMax.
func retryAfter(v string) time.Duration {
	secs, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || secs < 1 {
		return time.Second
	}
	return min(time.Duration(secs)*time.Second, retryWaitMax)
}

func clip(s string) string {
	if r := []rune(s); len(r) > textMax {
		return string(r[:textMax-1]) + "…"
	}
	return s
}
