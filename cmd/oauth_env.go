package cmd

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/giantswarm/mcp-oauth/oauthconfig"
)

// deprecatedAuthFlags lists the flags the OAUTH_* variables replace, with the
// variable that also sets each, if any.
var deprecatedAuthFlags = []struct{ flag, env string }{
	{"dex-issuer-url", "DEX_ISSUER_URL"},
	{"dex-jwks-url", ""},
	{"dex-ca-file", ""},
	{"trusted-audiences", ""},
}

// trustedIssuerEntry is one OAUTH_TRUSTED_ISSUERS entry.
type trustedIssuerEntry struct {
	Issuer                  string   `json:"issuer"`
	JWKSURI                 string   `json:"jwksURI"`
	Audiences               []string `json:"audiences"`
	AcceptedTypHeaders      []string `json:"acceptedTypHeaders"`
	AllowPrivateIPJWKSHosts []string `json:"allowPrivateIPJWKSHosts"`
	CAFile                  string   `json:"caFile,omitempty"`
	OpenIDProvider          bool     `json:"openIDProvider"`
}

// oauthEnvironment returns the OAUTH_* values that take precedence over the
// process environment when mcp-oauth's oauthconfig reads its settings, and
// whether the deprecated flags supplied them. OAUTH_TRUSTED_ISSUERS, when
// lookup finds it, wins over the flags: the flags then set nothing. The flags
// trust Dex as the OpenID Provider people sign in with, as an entry of
// OAUTH_TRUSTED_ISSUERS, with the authorization server off. Otherwise
// OAUTH_ENABLE_AUTHORIZATION_SERVER is mcp-oauth's: the chart sets it false
// unless the server holds the people's GitHub grants, whose connect flow signs
// them in at this server's own authorization server.
func oauthEnvironment(o *serveOptions, lookup func(string) (string, bool)) (map[string]string, bool, error) {
	present := func(name string) bool {
		v, ok := lookup(name)
		return ok && v != ""
	}
	set := map[string]string{}
	if present("OAUTH_TRUSTED_ISSUERS") || o.dexIssuer == "" {
		return set, false, nil
	}
	set["OAUTH_ENABLE_AUTHORIZATION_SERVER"] = "false"
	issuer := strings.TrimRight(o.dexIssuer, "/")
	jwks := o.dexJWKSURL
	if jwks == "" {
		jwks = issuer + "/keys"
	}
	if len(o.trustedAudiences) == 0 {
		return nil, true, fmt.Errorf("--dex-issuer-url needs --trusted-audiences: the OAuth client ids whose Dex ID tokens are accepted")
	}
	var hosts []string
	for _, raw := range []string{issuer, jwks} {
		parsed, err := url.Parse(raw)
		if err != nil {
			return nil, true, fmt.Errorf("--dex-issuer-url / --dex-jwks-url: %w", err)
		}
		if host := parsed.Hostname(); host != "" && net.ParseIP(host) == nil && !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	entry, err := json.Marshal([]trustedIssuerEntry{{
		Issuer: issuer, JWKSURI: jwks, Audiences: o.trustedAudiences, AcceptedTypHeaders: []string{"", "JWT"},
		AllowPrivateIPJWKSHosts: hosts, CAFile: o.dexCAFile, OpenIDProvider: true,
	}})
	if err != nil {
		return nil, true, err
	}
	set["OAUTH_TRUSTED_ISSUERS"] = string(entry)
	if !present("OAUTH_AUTHORIZATION_SERVERS") {
		set["OAUTH_AUTHORIZATION_SERVERS"] = issuer
	}
	if !present("OAUTH_ISSUER") {
		set["OAUTH_ISSUER"] = "http://localhost" + portOf(o.listen)
	}
	return set, true, nil
}

func portOf(listen string) string {
	if _, port, err := net.SplitHostPort(listen); err == nil && port != "" {
		return ":" + port
	}
	return ""
}

// loadOAuthSettings returns mcp-oauth's settings when the MCP endpoint is
// authenticated: OAUTH_TRUSTED_ISSUERS, or the deprecated --dex-issuer-url,
// is set. ok is false when every call is served unauthenticated.
func loadOAuthSettings(o *serveOptions, log *slog.Logger) (settings oauthconfig.Settings, ok bool, err error) {
	set, deprecated, err := oauthEnvironment(o, os.LookupEnv)
	if err != nil {
		return oauthconfig.Settings{}, false, err
	}
	if deprecated {
		values := map[string]bool{"dex-issuer-url": o.dexIssuer != "", "dex-jwks-url": o.dexJWKSURL != "", "dex-ca-file": o.dexCAFile != "", "trusted-audiences": len(o.trustedAudiences) > 0}
		for _, option := range deprecatedAuthFlags {
			if !values[option.flag] {
				continue
			}
			source := "--" + option.flag
			if option.env != "" {
				source += " (" + option.env + ")"
			}
			log.Warn(source+" is deprecated: set OAUTH_TRUSTED_ISSUERS, OAUTH_AUTHORIZATION_SERVERS and OAUTH_ISSUER",
				"replacement", "OAUTH_TRUSTED_ISSUERS")
		}
	}
	lookup := func(name string) (string, bool) {
		if value, ok := set[name]; ok {
			return value, true
		}
		return os.LookupEnv(name)
	}
	if v, found := lookup("OAUTH_TRUSTED_ISSUERS"); !found || v == "" {
		return oauthconfig.Settings{}, false, nil
	}
	settings, err = oauthconfig.SettingsFromLookup("OAUTH_", lookup)
	if err != nil {
		return oauthconfig.Settings{}, false, fmt.Errorf("oauth settings: %w", err)
	}
	return settings, true, nil
}
