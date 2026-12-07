package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPostsWithTheServiceAccountToken(t *testing.T) {
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sa-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		body["path"] = r.URL.Path
		got = append(got, body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"channel":"C0123ABCDE","ts":"1.0"}`))
	}))
	defer srv.Close()
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("sa-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Client{URL: srv.URL + "/", TokenFile: token, HTTP: srv.Client()}

	if err := c.Notice(context.Background(), "team-tools", "C0123ABCDE", strings.Repeat("x", 4000), "https://github.com/acme/tools/releases/tag/lint/v0.1.0", ""); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["path"] != "/notices" || got[0]["team"] != "team-tools" || len([]rune(got[0]["text"].(string))) != textMax {
		t.Errorf("posted = %v", got)
	}
	if _, ok := got[0]["approve"]; ok {
		t.Errorf("a notice carries an approve: %v", got[0])
	}

	c.TokenFile = filepath.Join(t.TempDir(), "missing")
	if err := c.Notice(context.Background(), "t", "C0123ABCDE", "x", "", ""); err == nil || !strings.Contains(err.Error(), "ServiceAccount token") {
		t.Errorf("without a token = %v", err)
	}
}

// scripted answers the statuses of script in order, 201 once it runs out, and
// records each request's Idempotency-Key and body.
func scripted(t *testing.T, script ...int) (*Client, *[][2]string) {
	t.Helper()
	var got [][2]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		n := len(got)
		got = append(got, [2]string{r.Header.Get("Idempotency-Key"), string(b)})
		status := http.StatusCreated
		if n < len(script) {
			status = script[n]
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("sa-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Client{URL: srv.URL, TokenFile: token}, &got
}

// With a key, a request still running at the gateway (409) or a store that
// did not answer (503) is sent again, the same key, quoted, and body each time.
func TestWithAKeyTheNoticeIsSentAgain(t *testing.T) {
	c, got := scripted(t, http.StatusConflict, http.StatusServiceUnavailable)
	if err := c.Notice(context.Background(), "t", "C0123ABCDE", "x", "", "k1"); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 3 || (*got)[0][0] != `"k1"` || (*got)[1] != (*got)[0] || (*got)[2] != (*got)[0] {
		t.Errorf("sent: %q", *got)
	}
}

// Without a key nothing is sent twice, nor with one when sending again cannot
// change the answer.
func TestNoRetryWhereItCannotHelp(t *testing.T) {
	for name, tc := range map[string]struct {
		key    string
		status int
	}{
		"409 without a key": {"", http.StatusConflict},
		"502 with a key":    {"k1", http.StatusBadGateway},
		"422 with a key":    {"k1", http.StatusUnprocessableEntity},
	} {
		t.Run(name, func(t *testing.T) {
			c, got := scripted(t, tc.status)
			if err := c.Notice(context.Background(), "t", "C0123ABCDE", "x", "", tc.key); err == nil {
				t.Fatal("no error")
			}
			if len(*got) != 1 || (*got)[0][0] != map[bool]string{true: "", false: `"k1"`}[tc.key == ""] {
				t.Errorf("sent: %q", *got)
			}
		})
	}
}
