package registry

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/giantswarm/mcp-oauth/outbound"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// TestExistsFollowsTheAnonymousTokenFlow serves acme/jq:0.2.0 behind an
// anonymous token, and private/* to no one.
func TestExistsFollowsTheAnonymousTokenFlow(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			if r.URL.Query().Get("scope") == "repository:acme/jq:pull" && r.URL.Query().Get("x") == "1" {
				_, _ = w.Write([]byte(`{"access_token":"anon"}`))
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
		case r.Header.Get("Authorization") != "Bearer anon":
			scope := strings.TrimPrefix(strings.Split(r.URL.Path, "/manifests/")[0], "/v2/")
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+srv.URL+`/token?x=1",service="reg",scope="repository:`+scope+`:pull"`)
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodHead && r.URL.Path == "/v2/acme/jq/manifests/0.2.0" && strings.Contains(r.Header.Get("Accept"), "oci.image.index"):
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	c := &Client{HTTP: srv.Client(), Scheme: "http"}

	for image, want := range map[string]bool{host + "/acme/jq:0.2.0": true, host + "/acme/jq:0.3.0": false} {
		got, err := c.Exists(context.Background(), image)
		if err != nil || got != want {
			t.Errorf("%s = %v, %v, want %v", image, got, err, want)
		}
	}
	if _, err := c.Exists(context.Background(), host+"/private/jq:0.2.0"); !errors.Is(err, ErrUnknown) {
		t.Errorf("a registry wanting credentials = %v, want ErrUnknown", err)
	}
	if _, err := c.Exists(context.Background(), "jq"); err == nil {
		t.Error("an image without host and tag was asked")
	}
}

// TestTheDefaultClientReachesPublicAddressesOnly routes the default client
// through a CONNECT proxy that refuses every tunnel, so a public address shows
// up as a CONNECT to it and no request leaves the host.
func TestTheDefaultClientReachesPublicAddressesOnly(t *testing.T) {
	connects := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			connects <- r.Host
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	for _, k := range []string{"HTTPS_PROXY", "https_proxy"} {
		t.Setenv(k, proxy.URL)
	}
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	c := &Client{}

	_, err := c.Exists(t.Context(), "20.50.2.1/acme/jq:0.2.0")
	require.Error(t, err)
	require.NotErrorIs(t, err, outbound.ErrRefusedDestination)
	require.Len(t, connects, 1)
	require.Equal(t, "20.50.2.1:443", <-connects)

	for _, host := range []string{
		"0.0.0.0", "0.1.2.3", "240.0.0.1", "255.255.255.254",
		"10.0.0.1", "172.16.0.1", "192.168.1.1", "127.0.0.1", "169.254.169.254", "100.100.1.1",
		"[::1]", "[::ffff:127.0.0.1]", "[fd00::1]", "[fe80::1]", "[64:ff9b::a00:1]", "[2002:a00:1::]",
	} {
		_, err := c.Exists(t.Context(), host+"/acme/jq:0.2.0")
		require.ErrorIs(t, err, outbound.ErrRefusedDestination, host)
	}
	require.Empty(t, connects)
}

func TestTheDefaultClientSendsRequestsAsClientSpans(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	ctx, call := otel.Tracer("test").Start(t.Context(), "tool.list_toolchains")
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "http://127.0.0.1:1/v2/", nil)
	require.NoError(t, err)
	resp, err := (&Client{}).do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	call.End()
	require.Error(t, err, "the default client reaches public addresses only")

	var clientSpans []sdktrace.ReadOnlySpan
	for _, s := range recorder.Ended() {
		if s.SpanKind() == trace.SpanKindClient {
			clientSpans = append(clientSpans, s)
		}
	}
	require.Len(t, clientSpans, 1)
	require.Equal(t, call.SpanContext().SpanID(), clientSpans[0].Parent().SpanID())
}
