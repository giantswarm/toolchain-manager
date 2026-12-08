package cmd

import (
	"encoding/json"
	"log/slog"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func lookupFrom(env map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := env[name]
		return v, ok
	}
}

func TestOAuthEnvironmentFromDeprecatedFlags(t *testing.T) {
	o := &serveOptions{
		listen: ":8080", dexIssuer: "https://dex.example.com/", dexCAFile: "/etc/ca/ca.crt",
		trustedAudiences: []string{"dex-k8s-authenticator", "muster"},
	}
	set, deprecated, err := oauthEnvironment(o, lookupFrom(nil))
	require.NoError(t, err)
	require.True(t, deprecated)
	require.Equal(t, "false", set["OAUTH_ENABLE_AUTHORIZATION_SERVER"])
	require.Equal(t, "https://dex.example.com", set["OAUTH_AUTHORIZATION_SERVERS"])
	require.Equal(t, "http://localhost:8080", set["OAUTH_ISSUER"])
	var entries []map[string]any
	require.NoError(t, json.Unmarshal([]byte(set["OAUTH_TRUSTED_ISSUERS"]), &entries))
	require.Equal(t, []map[string]any{{
		"issuer": "https://dex.example.com", "jwksURI": "https://dex.example.com/keys",
		"audiences": []any{"dex-k8s-authenticator", "muster"}, "acceptedTypHeaders": []any{"", "JWT"},
		"allowPrivateIPJWKSHosts": []any{"dex.example.com"}, "caFile": "/etc/ca/ca.crt", "openIDProvider": true,
	}}, entries)
}

func TestOAuthEnvironmentJWKSHost(t *testing.T) {
	o := &serveOptions{dexIssuer: "https://dex.example.com", dexJWKSURL: "https://dex.dex.svc.cluster.local/keys", trustedAudiences: []string{"muster"}}
	set, _, err := oauthEnvironment(o, lookupFrom(nil))
	require.NoError(t, err)
	var entries []map[string]any
	require.NoError(t, json.Unmarshal([]byte(set["OAUTH_TRUSTED_ISSUERS"]), &entries))
	require.Equal(t, "https://dex.dex.svc.cluster.local/keys", entries[0]["jwksURI"])
	require.Equal(t, []any{"dex.example.com", "dex.dex.svc.cluster.local"}, entries[0]["allowPrivateIPJWKSHosts"])
}

func TestOAuthEnvironmentVariablesWin(t *testing.T) {
	o := &serveOptions{dexIssuer: "https://dex.example.com", trustedAudiences: []string{"muster"}}
	set, deprecated, err := oauthEnvironment(o, lookupFrom(map[string]string{"OAUTH_TRUSTED_ISSUERS": `[{"issuer":"https://other"}]`}))
	require.NoError(t, err)
	require.False(t, deprecated)
	require.Equal(t, map[string]string{"OAUTH_ENABLE_AUTHORIZATION_SERVER": "false"}, set)

	set, _, err = oauthEnvironment(o, lookupFrom(map[string]string{"OAUTH_ISSUER": "https://tm.example.com", "OAUTH_AUTHORIZATION_SERVERS": "https://dex.example.com"}))
	require.NoError(t, err)
	require.NotContains(t, set, "OAUTH_ISSUER")
	require.NotContains(t, set, "OAUTH_AUTHORIZATION_SERVERS")
}

func TestOAuthEnvironmentNeedsAudiences(t *testing.T) {
	_, _, err := oauthEnvironment(&serveOptions{dexIssuer: "https://dex.example.com"}, lookupFrom(nil))
	require.ErrorContains(t, err, "--trusted-audiences")
}

func TestLoadOAuthSettingsUnauthenticated(t *testing.T) {
	t.Setenv("OAUTH_TRUSTED_ISSUERS", "")
	_, ok, err := loadOAuthSettings(&serveOptions{}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	require.False(t, ok)
}

func TestLoadOAuthSettingsFromDeprecatedFlags(t *testing.T) {
	for _, name := range []string{"OAUTH_TRUSTED_ISSUERS", "OAUTH_AUTHORIZATION_SERVERS", "OAUTH_ISSUER", "OAUTH_ENABLE_AUTHORIZATION_SERVER", "OAUTH_PROVIDER"} {
		t.Setenv(name, "")
	}
	settings, ok, err := loadOAuthSettings(&serveOptions{listen: ":8080", dexIssuer: "https://dex.example.com", trustedAudiences: []string{"muster"}}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	require.True(t, ok)
	require.True(t, settings.Server.DisableAuthorizationServer)
	require.Len(t, settings.TrustedIssuers, 1)
	require.True(t, settings.TrustedIssuers[0].OpenIDProvider)
	require.Equal(t, []string{"muster"}, settings.TrustedIssuers[0].AllowedAudiences)
	require.Empty(t, os.Getenv("OAUTH_TRUSTED_ISSUERS"))
}
