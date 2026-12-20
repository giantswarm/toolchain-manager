// Package server protects the MCP endpoint as an OAuth resource server
// (mcp-oauth): every call carries a bearer token one of the trusted issuers
// signed, which mcp-oauth validates before the tools act for its subject. The
// server holds the people's grants of the toolchain-manager's GitHub App and
// serves the connect flow that asks for them below its issuer; the flow signs
// the person in at the server's own authorization server, which is otherwise
// off.
//
// For one release the shapes of muster's older registrations still work:
// with provider Apps, muster attaches the person's App token in
// GrantHeaderPrefix+<app>; pinned to the App, the bearer is the App token and
// the person's ID token arrives in IDTokenHeader. Either App token is taken
// only while the server holds no grant of the person's own.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/providers"
	"github.com/giantswarm/mcp-oauth/providers/github"

	"github.com/giantswarm/toolchain-manager/internal/githubgrant"
)

// GrantHeaderPrefix starts the header muster carries the person's token of
// one provider App in, X-Muster-Grant-<app>: deprecated, since the server
// holds the person's grant itself.
const GrantHeaderPrefix = "X-Muster-Grant-" //nolint:gosec // G101: a header name, not a credential

// IDTokenHeader is where muster puts the person's ID token on a call to a
// registration pinned to the App: deprecated, since the server holds the
// person's grant itself.
const IDTokenHeader = "X-Muster-Id-Token" //nolint:gosec // G101: a header name, not a credential

// Config configures the resource server.
type Config struct {
	// Settings is mcp-oauth's configuration, read from the OAUTH_* variables.
	// The authorization server is needed only by GitHubGrants.
	Settings oauthconfig.Settings
	// MCPPath is the MCP endpoint's path, whose protected resource metadata
	// is served at /.well-known/oauth-protected-resource<MCPPath>.
	MCPPath string
	// MusterGrantApp is the provider App whose token muster attaches; empty
	// reads none. Deprecated: the server holds the person's grant itself.
	MusterGrantApp string
	// MusterPinned: the registration is pinned to the App, so the bearer is
	// the person's App token and their ID token arrives in IDTokenHeader.
	// Deprecated: the server holds the person's grant itself.
	MusterPinned bool
}

// OAuth is the MCP endpoint's resource server.
type OAuth struct {
	runtime *oauthconfig.Runtime
	cleanup func(context.Context) error
	cfg     Config
	log     *slog.Logger
}

// NewOAuth builds mcp-oauth's resource server.
func NewOAuth(cfg Config, log *slog.Logger) (*OAuth, error) {
	settings := cfg.Settings
	settings.Logger = log
	settings.ProtectedPaths = append(settings.ProtectedPaths, cfg.MCPPath)
	runtime, cleanup, err := oauthconfig.Setup(settings)
	if err != nil {
		return nil, fmt.Errorf("OAuth resource server: %w", err)
	}
	return &OAuth{runtime: runtime, cleanup: cleanup, cfg: cfg, log: log}, nil
}

// GitHubOAuthClient is the OAuth client of the toolchain-manager's GitHub App.
type GitHubOAuthClient struct {
	ClientID         string
	ClientSecretFile string
	// HTTPClient calls GitHub's token endpoint; nil is the provider's own.
	HTTPClient *http.Client
}

// GitHubGrants serves the connect flow of client on mux, below the server's
// issuer, and returns the people's grants of it. The connect flow signs the
// person in at the server's own authorization server, so the settings need it
// on. Without a client ID it
// returns the grants of muster's deprecated token alone.
func (o *OAuth) GitHubGrants(mux *http.ServeMux, client GitHubOAuthClient) (*githubgrant.Grants, error) {
	if client.ClientID == "" {
		if o.cfg.MusterGrantApp != "" || o.cfg.MusterPinned {
			o.log.Warn("muster's grant of the GitHub App is deprecated: set the App's OAuth client (--github-oauth-client-id) so the manager holds the people's grants",
				slog.String("musterGrantApp", o.cfg.MusterGrantApp), slog.Bool("musterPinned", o.cfg.MusterPinned))
		}
		return githubgrant.New(nil, nil), nil
	}
	secret, err := os.ReadFile(client.ClientSecretFile)
	if err != nil || strings.TrimSpace(string(secret)) == "" {
		return nil, errors.New("the GitHub App's client secret file is unreadable or empty")
	}
	grants, err := o.runtime.RegisterThirdPartyGrants(mux, oauthconfig.ThirdPartyGrantsSettings{
		ResourceName: "toolchain-manager",
		Clients: []oauthconfig.ThirdPartyClient{{
			Name:        githubgrant.ClientRegistration,
			DisplayName: "GitHub",
			NewProvider: func(redirectURL string) (providers.Provider, error) {
				return github.NewProvider(&github.Config{
					ClientID: client.ClientID, ClientSecret: strings.TrimSpace(string(secret)),
					RedirectURL: redirectURL, HTTPClient: client.HTTPClient,
				})
			},
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("GitHub App grants: %w", err)
	}
	return githubgrant.New(grants, o.runtime.Server), nil
}

// RegisterRoutes serves on mux the protected resource metadata of the paths
// the settings protect, the MCP endpoint among them.
func (o *OAuth) RegisterRoutes(mux *http.ServeMux) {
	o.runtime.Handler.RegisterOAuthRoutes(mux, handler.OAuthRoutesOptions{IncludeMetadata: true})
}

// Shutdown releases mcp-oauth's storage.
func (o *OAuth) Shutdown(ctx context.Context) error {
	if o == nil || o.cleanup == nil {
		return nil
	}
	return o.cleanup(ctx)
}

type pinnedTokenKey struct{}

// Protect admits a call only with a valid bearer token, and strips the
// credentials from the request the tools see.
func (o *OAuth) Protect(next http.Handler) http.Handler {
	admitted := o.runtime.Handler.ValidateToken(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		token, _ := ctx.Value(pinnedTokenKey{}).(string)
		if !o.cfg.MusterPinned && o.cfg.MusterGrantApp != "" {
			token = strings.TrimSpace(r.Header.Get(GrantHeaderPrefix + o.cfg.MusterGrantApp))
		}
		r = r.Clone(githubgrant.ContextWithMusterToken(ctx, token))
		r.Header.Del("Authorization")
		for name := range r.Header {
			if strings.HasPrefix(http.CanonicalHeaderKey(name), http.CanonicalHeaderKey(GrantHeaderPrefix)) {
				r.Header.Del(name)
			}
		}
		next.ServeHTTP(w, r)
	}))
	if !o.cfg.MusterPinned {
		return admitted
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		appToken := bearerToken(r.Header.Get("Authorization"))
		idToken := strings.TrimSpace(r.Header.Get(IDTokenHeader))
		r = r.Clone(context.WithValue(r.Context(), pinnedTokenKey{}, appToken))
		r.Header.Del(IDTokenHeader)
		r.Header.Del("Authorization")
		if idToken != "" {
			r.Header.Set("Authorization", "Bearer "+idToken)
		}
		admitted.ServeHTTP(w, r)
	})
}

// bearerToken reads an Authorization header's token; the scheme is
// case-insensitive (RFC 9110 section 11.1).
func bearerToken(header string) string {
	scheme, token, ok := strings.Cut(strings.TrimSpace(header), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}
