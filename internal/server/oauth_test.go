package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/oauthtest"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/security"
	"github.com/giantswarm/mcp-oauth/thirdparty"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/toolchain-manager/internal/githubgrant"
)

const (
	testResource = "https://toolchain-manager.test"
	testAudience = "muster"
)

// seen is what a tool behind Protect saw of a call.
type seen struct {
	user        *providers.UserInfo
	githubToken string
	headers     http.Header
}

// encryptionKey is a fresh OAUTH_ENCRYPTION_KEY value.
func encryptionKey(t *testing.T) string {
	t.Helper()
	key, err := security.GenerateKey()
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(key)
}

// newOAuth builds the resource server with its authorization server off.
func newOAuth(t *testing.T, idp *oauthtest.IdP, cfg Config) *OAuth {
	t.Helper()
	return newOAuthWithEnv(t, idp, cfg, map[string]string{"OAUTH_ENABLE_AUTHORIZATION_SERVER": "false"})
}

// newOAuthWithAuthorizationServer builds the server with its authorization
// server on, signing people in at idp as Dex.
func newOAuthWithAuthorizationServer(t *testing.T, idp *oauthtest.IdP, cfg Config) *OAuth {
	t.Helper()
	return newOAuthWithEnv(t, idp, cfg, idp.Env())
}

func newOAuthWithEnv(t *testing.T, idp *oauthtest.IdP, cfg Config, env map[string]string) *OAuth {
	t.Helper()
	maps.Copy(env, map[string]string{
		"OAUTH_ISSUER":                             testResource,
		"OAUTH_ENCRYPTION_KEY":                     encryptionKey(t),
		"OAUTH_ENABLE_DYNAMIC_CLIENT_REGISTRATION": "false",
		"OAUTH_TRUSTED_ISSUERS": idp.TrustedIssuers(t, []string{testAudience}, map[string]any{
			"openIDProvider": true, "acceptedTypHeaders": []string{"", "JWT"}, "allowPrivateIPJWKSHosts": []string{oauthtest.IssuerHost},
		}),
	})
	cfg.Settings = oauthtest.Settings(t, env)
	if cfg.MCPPath == "" {
		cfg.MCPPath = "/mcp"
	}
	o, err := NewOAuth(cfg, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 5*time.Second)
		defer cancel()
		_ = o.Shutdown(ctx)
	})
	return o
}

// serve sends r through Protect and returns the response and what the tool
// saw, nil when it was not called.
func serve(t *testing.T, o *OAuth, r *http.Request) (*httptest.ResponseRecorder, *seen) {
	t.Helper()
	var got *seen
	grants := githubgrant.New(nil, nil)
	h := o.Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _ := handler.UserInfoFromContext(r.Context())
		token, _ := grants.Token(r.Context())
		got = &seen{user: user, githubToken: token, headers: r.Header.Clone()}
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec, got
}

func mcpCall(bearer string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, testResource+"/mcp", nil)
	if bearer != "" {
		r.Header.Set("Authorization", bearer)
	}
	return r
}

func TestProtect_ChallengesACallWithoutAValidToken(t *testing.T) {
	idp := oauthtest.New(t)
	o := newOAuth(t, idp, Config{})

	for name, bearer := range map[string]string{
		"no token":       "",
		"other audience": "Bearer " + idp.IDToken(t, []string{"someone-else"}, nil),
		"expired":        "Bearer " + idp.IDToken(t, []string{testAudience}, map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}),
		"not a JWT":      "Bearer opaque",
		"another scheme": "Basic dXNlcjpwYXNz",
	} {
		t.Run(name, func(t *testing.T) {
			rec, got := serve(t, o, mcpCall(bearer))
			require.Equal(t, http.StatusUnauthorized, rec.Code)
			require.Nil(t, got)
			challenge := rec.Header().Get("WWW-Authenticate")
			require.True(t, strings.HasPrefix(challenge, "Bearer "), challenge)
			require.Contains(t, challenge, `resource_metadata="`+testResource+`/.well-known/oauth-protected-resource/mcp"`)
			if bearer == "" {
				require.NotContains(t, challenge, "error=", "a call without credentials gets no error code (RFC 6750 section 3.1)")
			}
		})
	}
}

func TestProtect_AdmitsTheTrustedIssuersTokenAndStripsCredentials(t *testing.T) {
	idp := oauthtest.New(t)
	o := newOAuth(t, idp, Config{MusterGrantApp: "github"})

	r := mcpCall("bearer " + idp.IDToken(t, []string{testAudience}, nil))
	r.Header.Set("X-Muster-Grant-github", "app-token")
	r.Header.Set("X-Muster-Grant-other", "other-token")
	rec, got := serve(t, o, r)
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.NotNil(t, got)
	require.Equal(t, oauthtest.Subject, got.user.ID)
	require.Equal(t, idp.Issuer, got.user.Issuer)
	require.Equal(t, "app-token", got.githubToken, "muster's token stands in while the server holds no grant")
	require.Empty(t, got.headers.Get("Authorization"))
	require.Empty(t, got.headers.Get("X-Muster-Grant-github"))
	require.Empty(t, got.headers.Get("X-Muster-Grant-other"))
}

func TestProtect_PinnedTakesTheAppTokenAndTheForwardedIDToken(t *testing.T) {
	idp := oauthtest.New(t)
	o := newOAuth(t, idp, Config{MusterPinned: true})

	r := mcpCall("Bearer app-token")
	r.Header.Set(IDTokenHeader, idp.IDToken(t, []string{testAudience}, nil))
	rec, got := serve(t, o, r)
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, "app-token", got.githubToken)
	require.Empty(t, got.headers.Get(IDTokenHeader))

	rec, _ = serve(t, o, mcpCall("Bearer app-token"))
	require.Equal(t, http.StatusUnauthorized, rec.Code, "a pinned call without an ID token is refused")
}

func TestRegisterRoutes_ServesTheProtectedResourceMetadata(t *testing.T) {
	idp := oauthtest.New(t)
	o := newOAuth(t, idp, Config{})
	mux := http.NewServeMux()
	o.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, testResource+"/.well-known/oauth-protected-resource/mcp", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var metadata struct {
		Resource string `json:"resource"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &metadata))
	require.Equal(t, testResource+"/mcp", metadata.Resource)
}

func TestGitHubGrants_ServesTheConnectFlowAndAsksForTheGrant(t *testing.T) {
	idp := oauthtest.New(t)
	o := newOAuthWithAuthorizationServer(t, idp, Config{})
	secret := filepath.Join(t.TempDir(), "client-secret")
	require.NoError(t, os.WriteFile(secret, []byte("app-secret\n"), 0o600))
	mux := http.NewServeMux()

	grants, err := o.GitHubGrants(mux, GitHubOAuthClient{ClientID: "Iv1.app", ClientSecretFile: secret})
	require.NoError(t, err)
	ctx := handler.ContextWithUserInfo(t.Context(), &providers.UserInfo{ID: oauthtest.Subject, Issuer: idp.Issuer})
	_, err = grants.Token(ctx)
	required, ok := errors.AsType[*thirdparty.AuthorizationRequiredError](err)
	require.True(t, ok, "got %v", err)
	require.True(t, strings.HasPrefix(required.ConnectURL, testResource+"/connect/github?link="), required.ConnectURL)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, required.ConnectURL, nil))
	require.Equal(t, http.StatusFound, rec.Code, "the connect URL signs the person in: %s", rec.Body)
	signIn, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, idp.Issuer+"/auth", signIn.Scheme+"://"+signIn.Host+signIn.Path)
	require.Equal(t, oauthtest.ClientID, signIn.Query().Get("client_id"))

	_, err = o.GitHubGrants(http.NewServeMux(), GitHubOAuthClient{ClientID: "Iv1.app", ClientSecretFile: filepath.Join(t.TempDir(), "missing")})
	require.Error(t, err)
}

func TestBearerToken(t *testing.T) {
	for header, want := range map[string]string{
		"Bearer abc":   "abc",
		"bearer abc":   "abc",
		"BEARER  abc ": "abc",
		"Basic abc":    "",
		"Bearer":       "",
		"":             "",
	} {
		require.Equal(t, want, bearerToken(header), header)
	}
}
