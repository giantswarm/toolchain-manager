package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/providers/oidc"
	oauthserver "github.com/giantswarm/mcp-oauth/server"
	jose "github.com/go-jose/go-jose/v4"
	josejwt "github.com/go-jose/go-jose/v4/jwt"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/toolchain-manager/internal/github"
	"github.com/giantswarm/toolchain-manager/internal/identity"
)

const (
	testDexIssuer = "https://dex.test.example"
	testResource  = "https://toolchain-manager.test.example"
)

// fakeDex signs ID tokens with one RSA key served as a JWKS over TLS.
type fakeDex struct {
	issuer       oauthserver.TrustedIssuer
	signer       jose.Signer
	accessSigner jose.Signer
}

func newFakeDex(t *testing.T) *fakeDex {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	jwks := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k", Algorithm: "RS256", Use: "sig"}}}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(jwks)
	}))
	t.Cleanup(srv.Close)
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k", Algorithm: "RS256", Use: "sig"}}, nil)
	require.NoError(t, err)
	accessSigner, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k", Algorithm: "RS256", Use: "sig"}}, (&jose.SignerOptions{}).WithType("at+jwt"))
	require.NoError(t, err)
	return &fakeDex{
		issuer: oauthserver.TrustedIssuer{
			Issuer: testDexIssuer, JwksURL: srv.URL, AllowedAudiences: []string{"muster"},
			AcceptedTypHeaders: []string{"", "JWT"}, OpenIDProvider: true, RootCAs: pool,
			AllowPrivateIPJWKS: true, //nolint:staticcheck // the JWKS server is on loopback, which a host list does not lift
		},
		signer:       signer,
		accessSigner: accessSigner,
	}
}

func (d *fakeDex) token(t *testing.T, aud string) string {
	t.Helper()
	now := time.Now()
	token, err := josejwt.Signed(d.signer).Claims(oidc.IDTokenClaims{
		Claims: josejwt.Claims{
			Subject: "s1", Issuer: testDexIssuer, Audience: josejwt.Audience{aud},
			IssuedAt: josejwt.NewNumericDate(now), Expiry: josejwt.NewNumericDate(now.Add(time.Hour)),
		},
		Email: "admin@lab.local", EmailVerified: true, Groups: []string{"platform-admins"},
	}).Serialize()
	require.NoError(t, err)
	return token
}

func newTestGuard(t *testing.T, dex *fakeDex, cfg AuthConfig) *Guard {
	t.Helper()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"login":"octocat"}`))
	}))
	t.Cleanup(gh.Close)
	strict := cfg.Settings.Server != nil && cfg.Settings.Server.RequireResourceAccessTokens
	cfg.Settings = oauthconfig.Settings{
		Server: &oauthserver.Config{
			Issuer: testResource, DisableAuthorizationServer: true, RequireResourceAccessTokens: strict,
			ResourceMetadataByPath: map[string]oauthserver.ProtectedResourceConfig{
				"/": {ResourceIdentifier: testResource, AuthorizationServers: []string{testDexIssuer}},
			},
		},
		TrustedIssuers: []oauthserver.TrustedIssuer{dex.issuer},
	}
	cfg.MCPPath = "/mcp"
	cfg.GitHub = &github.Client{API: gh.URL, HTTP: gh.Client()}
	g, err := NewGuard(cfg, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, g.Shutdown(context.WithoutCancel(t.Context()))) })
	return g
}

func TestGuardAcceptsResourceAccessToken(t *testing.T) {
	issuer := newFakeDex(t)
	issuer.issuer.OpenIDProvider = false
	issuer.issuer.AllowedAudiences = []string{testResource}
	issuer.issuer.AcceptedTypHeaders = []string{"at+jwt"}
	guard := newTestGuard(t, issuer, AuthConfig{
		Settings: oauthconfig.Settings{Server: &oauthserver.Config{RequireResourceAccessTokens: true}},
	})
	for _, test := range []struct {
		audience string
		status   int
	}{
		{testResource, http.StatusOK},
		{"https://another-resource.test.example", http.StatusUnauthorized},
	} {
		now := time.Now()
		token, err := josejwt.Signed(issuer.accessSigner).Claims(map[string]any{
			"sub": "s1", "iss": testDexIssuer, "aud": test.audience,
			"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "jti": "token-1", "client_id": "test-client",
		}).Serialize()
		require.NoError(t, err)
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		var got seen
		protect(guard, &got).ServeHTTP(response, request)
		require.Equal(t, test.status, response.Code, response.Body.String())
		if test.status == http.StatusOK {
			require.Equal(t, "s1", got.caller)
		}
	}
}

type seen struct {
	caller, grant, client string
	header                bool
	issuer                bool
}

func protect(g *Guard, got *seen) http.Handler {
	return g.Protect(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		id, _ := identity.FromContext(r.Context())
		grant, _ := identity.Grant(r.Context())
		*got = seen{
			caller: id.String(), grant: grant, client: id.ClientID,
			header: r.Header.Get("Authorization") != "" || r.Header.Get("X-Muster-Grant-github") != "" || r.Header.Get(IDTokenHeader) != "", issuer: id.Issuer == testDexIssuer,
		}
	}))
}

func TestGuard(t *testing.T) {
	dex := newFakeDex(t)
	g := newTestGuard(t, dex, AuthConfig{GrantApp: "github"})
	var got seen
	h := protect(g, &got)
	caller := seen{caller: "admin@lab.local", issuer: true}
	granted := caller
	granted.grant = "good"

	for name, tc := range map[string]struct {
		bearer, grant string
		code          int
		want          seen
	}{
		"no bearer":        {code: http.StatusUnauthorized},
		"not a token":      {bearer: "nonsense", code: http.StatusUnauthorized},
		"foreign audience": {bearer: dex.token(t, "someone-else"), code: http.StatusUnauthorized},
		"no grant":         {bearer: dex.token(t, "muster"), code: http.StatusOK, want: caller},
		"verified grant":   {bearer: dex.token(t, "muster"), grant: "good", code: http.StatusOK, want: granted},
		"refused grant":    {bearer: dex.token(t, "muster"), grant: "revoked", code: http.StatusOK, want: caller},
	} {
		t.Run(name, func(t *testing.T) {
			got = seen{}
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", nil)
			if tc.bearer != "" {
				r.Header.Set("Authorization", "Bearer "+tc.bearer)
			}
			if tc.grant != "" {
				r.Header.Set("X-Muster-Grant-github", tc.grant)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			require.Equal(t, tc.code, w.Code, w.Body.String())
			require.Equal(t, tc.want, got)
			if tc.code == http.StatusUnauthorized {
				require.Contains(t, w.Header().Get("WWW-Authenticate"), "resource_metadata=")
			}
		})
	}
}

func TestGuardPinned(t *testing.T) {
	dex := newFakeDex(t)
	g := newTestGuard(t, dex, AuthConfig{Pinned: true})
	var got seen
	h := protect(g, &got)
	for name, tc := range map[string]struct {
		appToken, idToken string
		code              int
	}{
		"App token and Dex token": {appToken: "good", idToken: dex.token(t, "muster"), code: http.StatusOK},
		"no Dex token":            {appToken: "good", code: http.StatusUnauthorized},
		"no App token":            {idToken: dex.token(t, "muster"), code: http.StatusUnauthorized},
		"App token refused":       {appToken: "revoked", idToken: dex.token(t, "muster"), code: http.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			got = seen{}
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", nil)
			if tc.appToken != "" {
				r.Header.Set("Authorization", "bearer "+tc.appToken)
			}
			if tc.idToken != "" {
				r.Header.Set(IDTokenHeader, tc.idToken)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			require.Equal(t, tc.code, w.Code, w.Body.String())
			if tc.code == http.StatusOK {
				require.Equal(t, seen{caller: "admin@lab.local", grant: "good", issuer: true}, got)
			}
		})
	}
}

func TestGuardProtectedResourceMetadata(t *testing.T) {
	g := newTestGuard(t, newFakeDex(t), AuthConfig{GrantApp: "github"})
	mux := http.NewServeMux()
	g.RegisterRoutes(mux)
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, w.Code, path)
		var metadata struct {
			Resource string `json:"resource"`
		}
		require.NoError(t, json.NewDecoder(w.Body).Decode(&metadata))
		require.Equal(t, testResource, metadata.Resource)
	}
	for _, path := range []string{"/oauth/authorize", "/oauth/token", "/.well-known/oauth-authorization-server"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		require.Equal(t, http.StatusNotFound, w.Code, path)
	}
}

func TestNewGuardRefusesAnAuthorizationServer(t *testing.T) {
	_, err := NewGuard(AuthConfig{Settings: oauthconfig.Settings{Server: &oauthserver.Config{Issuer: testResource}}}, slog.New(slog.DiscardHandler))
	require.ErrorContains(t, err, "OAUTH_ENABLE_AUTHORIZATION_SERVER=false")
}

func TestBearerToken(t *testing.T) {
	for header, want := range map[string]string{
		"Bearer abc": "abc", "bearer abc": "abc", "BEARER  abc ": "abc", "Basic abc": "", "abc": "", "": "",
	} {
		require.Equal(t, want, bearerToken(header), header)
	}
}
