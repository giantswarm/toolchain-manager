// Package server guards the MCP endpoint the way muster calls it, in one of
// two registrations. With provider Apps (MCPServer auth.forwardToken and
// auth.providerApps), every call carries the person's Dex ID token as its
// bearer and the person's token of the toolchain-manager's GitHub App, whose
// grant muster keeps, in GrantHeaderPrefix+<app>. Pinned to the App
// (auth.authorizationServer, grantScope subject, auth.forwardIdentity), the
// bearer is the person's App token and the Dex ID token arrives in
// IDTokenHeader; a call without an App token GitHub accepts is a 401, which
// muster answers with the App's sign-in link. Either way mcp-oauth, a
// resource server only, validates the Dex token against its trusted issuers
// and GitHub validates the App token; the tools then act for the person on
// the request's context.
package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/providers"

	"github.com/giantswarm/toolchain-manager/internal/github"
	"github.com/giantswarm/toolchain-manager/internal/identity"
)

// GrantHeaderPrefix starts the header muster carries the person's token of
// one provider App in: X-Muster-Grant-<app>.
const GrantHeaderPrefix = "X-Muster-Grant-" //nolint:gosec // G101: a header name, not a credential

// IDTokenHeader is where muster puts the person's Dex ID token on every call
// to a registration with auth.forwardIdentity.
const IDTokenHeader = "X-Muster-Id-Token" //nolint:gosec // G101: a header name, not a credential

// grantCacheTTL is how long a verified App token is trusted without asking
// GitHub again: a revoked one must stop working soon.
const grantCacheTTL = 5 * time.Minute

// AuthConfig configures the guard.
type AuthConfig struct {
	// Settings is mcp-oauth's configuration, read from the OAUTH_* variables
	// by oauthconfig.SettingsFromEnv. The authorization server is off.
	Settings oauthconfig.Settings
	// MCPPath is the MCP endpoint's path, whose protected resource metadata
	// is served at /.well-known/oauth-protected-resource<MCPPath>.
	MCPPath string
	// GrantApp is the provider App whose token muster attaches; empty reads
	// none.
	GrantApp string
	// Pinned: the registration is pinned to the App, so the bearer is the
	// person's App token and the Dex ID token arrives in IDTokenHeader.
	Pinned bool
	// GitHub verifies a grant token.
	GitHub *github.Client
}

// Guard validates the caller of every MCP call.
type Guard struct {
	handler *handler.Handler
	cleanup func(context.Context) error
	cfg     AuthConfig
	log     *slog.Logger

	mu    sync.Mutex
	cache map[[sha256.Size]byte]time.Time
}

// NewGuard builds mcp-oauth's resource server and returns the guard.
func NewGuard(cfg AuthConfig, log *slog.Logger) (*Guard, error) {
	if cfg.Settings.Server == nil || !cfg.Settings.Server.DisableAuthorizationServer {
		return nil, errors.New("auth: toolchain-manager runs no authorization server: set OAUTH_ENABLE_AUTHORIZATION_SERVER=false")
	}
	settings := cfg.Settings
	settings.Logger = log
	runtime, cleanup, err := oauthconfig.Setup(settings)
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}
	log.Info("callers authenticated by their forwarded Dex ID token", "resource", settings.Server.Issuer,
		"trustedIssuers", len(settings.TrustedIssuers), "pinned", cfg.Pinned, "grantApp", cfg.GrantApp)
	return &Guard{handler: runtime.Handler, cleanup: cleanup, cfg: cfg, log: log, cache: map[[sha256.Size]byte]time.Time{}}, nil
}

// RegisterRoutes serves the protected resource metadata on mux.
func (g *Guard) RegisterRoutes(mux *http.ServeMux) {
	g.handler.RegisterOAuthRoutes(mux, handler.OAuthRoutesOptions{MCPPath: g.cfg.MCPPath, IncludeMetadata: true})
}

// Shutdown releases mcp-oauth's storage.
func (g *Guard) Shutdown(ctx context.Context) error {
	if g == nil || g.cleanup == nil {
		return nil
	}
	return g.cleanup(ctx)
}

type pinnedGrantKey struct{}

// Protect admits a call with a valid Dex ID token and puts the caller and
// the verified App token on its context. Every grant header is dropped, so
// nothing downstream reads one unverified.
func (g *Guard) Protect(next http.Handler) http.Handler {
	admitted := g.handler.ValidateToken(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		user, ok := handler.UserInfoFromContext(ctx)
		if !ok || user == nil {
			g.refuse(w, r, errors.New("no validated caller"))
			return
		}
		idToken, err := handler.ProviderIDTokenFromContext(ctx)
		if err != nil {
			g.refuse(w, r, fmt.Errorf("the bearer is no ID token of the provider people sign in with: %w", err))
			return
		}
		id := callerIdentity(user)
		ctx = identity.ContextWithIDToken(identity.ContextWith(ctx, id), idToken)
		grant, _ := ctx.Value(pinnedGrantKey{}).(string)
		if !g.cfg.Pinned && g.cfg.GrantApp != "" {
			grant = strings.TrimSpace(r.Header.Get(GrantHeaderPrefix + g.cfg.GrantApp))
		}
		if grant != "" {
			switch err := g.verifyGrant(ctx, grant); {
			case errors.Is(err, github.ErrRefused):
				g.log.Info("GitHub refused the person's App token: treated as not granted", "user", user)
				grant = ""
			case err != nil:
				g.log.Warn("App token not verified: kept for the tool's own call to GitHub", "error", err)
			}
		}
		if g.cfg.Pinned && grant == "" {
			// muster answers the pinned registration's 401 with the App's sign-in link.
			g.refuse(w, r, errors.New("no GitHub App token GitHub accepts: grant the toolchain-manager's App in muster"))
			return
		}
		ctx = identity.ContextWithGrant(ctx, grant)
		r = r.Clone(ctx)
		for name := range r.Header {
			if strings.HasPrefix(http.CanonicalHeaderKey(name), http.CanonicalHeaderKey(GrantHeaderPrefix)) {
				r.Header.Del(name)
			}
		}
		next.ServeHTTP(w, r)
	}))
	if !g.cfg.Pinned {
		return admitted
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		appToken := bearerToken(r.Header.Get("Authorization"))
		idToken := strings.TrimSpace(r.Header.Get(IDTokenHeader))
		r = r.Clone(context.WithValue(r.Context(), pinnedGrantKey{}, appToken))
		r.Header.Del(IDTokenHeader)
		r.Header.Del("Authorization")
		if idToken != "" {
			r.Header.Set("Authorization", "Bearer "+idToken)
		}
		admitted.ServeHTTP(w, r)
	})
}

func bearerToken(header string) string {
	scheme, token, ok := strings.Cut(strings.TrimSpace(header), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func callerIdentity(user *providers.UserInfo) *identity.Identity {
	return &identity.Identity{
		Subject: user.ID, Email: user.Email, EmailVerified: user.EmailVerified, Groups: user.Groups,
		Issuer: user.Issuer, ClientID: user.ClientID,
	}
}

func (g *Guard) refuse(w http.ResponseWriter, r *http.Request, err error) {
	g.log.Warn("call refused", "path", r.URL.Path, "error", err)
	w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
	http.Error(w, "unauthorized: "+err.Error(), http.StatusUnauthorized)
}

// verifyGrant asks GitHub whose token this is, unless a recent answer
// already trusts it.
func (g *Guard) verifyGrant(ctx context.Context, token string) error {
	key := sha256.Sum256([]byte(token))
	now := time.Now()
	g.mu.Lock()
	until, ok := g.cache[key]
	g.mu.Unlock()
	if ok && now.Before(until) {
		return nil
	}
	if _, err := g.cfg.GitHub.Login(ctx, token); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, until := range g.cache {
		if !now.Before(until) {
			delete(g.cache, k)
		}
	}
	g.cache[key] = now.Add(grantCacheTTL)
	return nil
}
