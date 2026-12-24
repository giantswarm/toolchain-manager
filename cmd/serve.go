package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/giantswarm/mcp-oauth/handler"

	"github.com/giantswarm/mcp-oauth/instrumentation"
	"github.com/giantswarm/mcp-oauth/oauthconfig"
	"github.com/giantswarm/mcp-oauth/outbound"
	"github.com/giantswarm/mcp-toolkit/health"
	"github.com/giantswarm/mcp-toolkit/httpx"
	"github.com/giantswarm/mcp-toolkit/telemetry/tracing"
	urlelicitationmcpgo "github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/config"
	"sigs.k8s.io/yaml"

	"github.com/giantswarm/toolchain-manager/api/v1alpha1"
	"github.com/giantswarm/toolchain-manager/internal/api"
	"github.com/giantswarm/toolchain-manager/internal/binaries"
	"github.com/giantswarm/toolchain-manager/internal/dockerfile"
	"github.com/giantswarm/toolchain-manager/internal/gateway"
	"github.com/giantswarm/toolchain-manager/internal/github"
	"github.com/giantswarm/toolchain-manager/internal/packages"
	"github.com/giantswarm/toolchain-manager/internal/packages/alpine"
	"github.com/giantswarm/toolchain-manager/internal/registry"
	"github.com/giantswarm/toolchain-manager/internal/server"
	"github.com/giantswarm/toolchain-manager/internal/source"
	"github.com/giantswarm/toolchain-manager/internal/toolchain"
	"github.com/giantswarm/toolchain-manager/internal/update"
)

// shutdownTimeout bounds the drain of the open requests, and then the release
// of the OAuth storage, inside the pod's termination grace period.
const shutdownTimeout = 10 * time.Second

type serveOptions struct {
	listen       string
	mcpPath      string
	alpineMirror string
	githubAPI    string
	mountRoot    string

	dexIssuer        string
	dexJWKSURL       string
	dexCAFile        string
	trustedAudiences []string
	namespace        string
	sourcesFile      string
	ownerGroups      []string
	ownerEmails      []string
	grantApp         string
	appInstallURL    string
	appClientID      string
	appSecretFile    string

	updatesInterval  time.Duration
	updatesConfigMap string
	gatewayURL       string
	gatewayTokenFile string
}

func newServeCommand() *cobra.Command {
	o := serveOptions{}
	c := &cobra.Command{
		Use:   "serve",
		Short: "Serve the MCP tools over streamable HTTP",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serve(cmd.Context(), o)
		},
	}
	c.Flags().StringVar(&o.listen, "listen", ":8080", "address to listen on")
	c.Flags().StringVar(&o.mcpPath, "mcp-path", "/mcp", "path of the MCP endpoint")
	c.Flags().StringVar(&o.alpineMirror, "alpine-mirror", "https://dl-cdn.alpinelinux.org/alpine", "Alpine mirror the package indexes are read from")
	c.Flags().StringVar(&o.githubAPI, "github-api", "https://api.github.com", "GitHub API used for repository and release metadata")
	c.Flags().StringVar(&o.mountRoot, "mount-root", dockerfile.DefaultMountRoot, "directory a Session mounts its toolchains under, each at <mount-root>/<name>")
	c.Flags().StringVar(&o.dexIssuer, "dex-issuer-url", os.Getenv("DEX_ISSUER_URL"), "Deprecated: list Dex in OAUTH_TRUSTED_ISSUERS. Dex issuer whose ID tokens muster forwards as every call's bearer (DEX_ISSUER_URL)")
	c.Flags().StringVar(&o.dexJWKSURL, "dex-jwks-url", "", "Deprecated: the jwksURI of the OAUTH_TRUSTED_ISSUERS entry. Where Dex's signing keys are fetched; default: <issuer>/keys")
	c.Flags().StringVar(&o.dexCAFile, "dex-ca-file", "", "Deprecated: the caFile of the OAUTH_TRUSTED_ISSUERS entry. PEM CA bundle of a Dex with a private certificate")
	c.Flags().StringSliceVar(&o.trustedAudiences, "trusted-audiences", nil, "Deprecated: the audiences of the OAUTH_TRUSTED_ISSUERS entry. OAuth client ids whose Dex ID tokens are accepted")
	c.Flags().StringVar(&o.namespace, "namespace", os.Getenv("POD_NAMESPACE"), "namespace of the added sources (ToolchainSources), the manager's own (POD_NAMESPACE)")
	c.Flags().StringVar(&o.sourcesFile, "sources-file", "", "YAML file of the sources the installation's configuration names: {sources: [{repository, registry, slackChannel}]}")
	c.Flags().StringSliceVar(&o.ownerGroups, "owner-groups", nil, "Dex groups of the installation's owners, who approve a new source")
	c.Flags().StringSliceVar(&o.ownerEmails, "owner-emails", nil, "verified emails of the installation's owners, who approve a new source")
	c.Flags().StringVar(&o.grantApp, "grant-app", "github", "Deprecated: the manager holds the people's grants (--github-oauth-client-id). Provider App muster keeps the person's grant of the toolchain-manager's GitHub App as, attached in "+server.GrantHeaderPrefix+"<app> and taken while the manager holds no grant of the person's own")
	c.Flags().StringVar(&o.appClientID, "github-oauth-client-id", os.Getenv("TOOLCHAIN_MANAGER_GITHUB_OAUTH_CLIENT_ID"), "OAuth client ID of the toolchain-manager's GitHub App, whose grants the manager holds for each person and asks for at <OAUTH_ISSUER>/connect/github (TOOLCHAIN_MANAGER_GITHUB_OAUTH_CLIENT_ID); empty takes muster's grant (deprecated)")
	c.Flags().StringVar(&o.appSecretFile, "github-oauth-client-secret-file", os.Getenv("TOOLCHAIN_MANAGER_GITHUB_OAUTH_CLIENT_SECRET_FILE"), "file holding the GitHub App's OAuth client secret (TOOLCHAIN_MANAGER_GITHUB_OAUTH_CLIENT_SECRET_FILE)")
	c.Flags().StringVar(&o.appInstallURL, "github-app-install-url", "", "where a repository's owner installs the toolchain-manager's GitHub App, https://github.com/apps/<slug>/installations/new")
	c.Flags().DurationVar(&o.updatesInterval, "updates-interval", 6*time.Hour, "how often the background job checks the pins of the toolchains the manager wrote; 0 serves no updates")
	c.Flags().StringVar(&o.updatesConfigMap, "updates-configmap", "toolchain-manager-updates", "ConfigMap in --namespace the background job keeps the toolchains' pin state in")
	c.Flags().StringVar(&o.gatewayURL, "klaus-gateway-url", "", "klaus-gateway's base URL, where the outdated notices are posted to the source's team channel (POST /notices). Needs --klaus-gateway-token-file; empty posts nothing")
	c.Flags().StringVar(&o.gatewayTokenFile, "klaus-gateway-token-file", "/var/run/secrets/klaus-gateway/token", "the projected ServiceAccount token for klaus-gateway's audience")
	return c
}

func serve(ctx context.Context, o serveOptions) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	flushTelemetry, err := initTelemetry(ctx)
	if err != nil {
		return err
	}
	defer flushTelemetry()

	alpineHTTPClient := &http.Client{
		Timeout: 2 * time.Minute,
		Transport: otelhttp.NewTransport(
			http.DefaultTransport,
			// A package mirror can be outside the trace trust boundary.
			otelhttp.WithPropagators(propagation.NewCompositeTextMapPropagator()),
		),
	}
	pkgSources, err := packages.NewRegistry(alpine.New(alpine.Config{Fetcher: alpine.HTTPFetcher{Mirror: o.alpineMirror, Client: alpineHTTPClient}}))
	if err != nil {
		return err
	}
	downloads, err := outbound.NewClient(outbound.Options{}, 2*time.Minute)
	if err != nil {
		return err
	}
	githubHTTP, err := outbound.NewClient(outbound.Options{}, 20*time.Second)
	if err != nil {
		return err
	}
	gh := &github.Client{API: o.githubAPI, HTTP: githubHTTP}
	svc := &api.Service{
		Sources:       pkgSources,
		Writer:        dockerfile.Writer{Sources: pkgSources, MountRoot: o.mountRoot},
		Binaries:      binaries.Resolver{Releases: gh, Client: downloads},
		DefaultSource: alpine.Name,
	}

	settings, authenticated, err := loadOAuthSettings(&o, slog.Default())
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mcpOptions := []mcpserver.ServerOption{toolPolicy()}
	transportOptions := []mcpserver.StreamableHTTPOption{mcpserver.WithStateLess(true)}
	var oauth *server.OAuth
	if authenticated {
		settings.Instrumentation, err = instrumentation.New(instrumentation.Config{
			Enabled: true, MeterProvider: otel.GetMeterProvider(), TracerProvider: otel.GetTracerProvider(),
		})
		if err != nil {
			return fmt.Errorf("OAuth instrumentation: %w", err)
		}
		defer flush(settings.Instrumentation.Shutdown)
		if oauth, err = server.NewOAuth(server.Config{
			Settings: settings, MCPPath: o.mcpPath, MusterGrantApp: o.grantApp,
		}, slog.Default()); err != nil {
			return err
		}
		defer flush(oauth.Shutdown)
		oauth.RegisterRoutes(mux)
		grants, err := oauth.GitHubGrants(mux, oauthconfig.GitHubAppClientSettings{ClientID: o.appClientID, ClientSecretFile: o.appSecretFile, HTTPClient: githubHTTP})
		if err != nil {
			return err
		}
		if o.appClientID != "" {
			elicitor, err := urlElicitor()
			if err != nil {
				return err
			}
			mcpOptions = append(mcpOptions, mcpserver.WithToolHandlerMiddleware(api.ConnectGitHub(elicitor)))
			transportOptions = urlelicitationmcpgo.CallerBoundLegacySessionOptions(handler.AuthorizationContextID, time.Hour)
		}
		kube, err := o.kube()
		if err != nil {
			return err
		}
		if svc.ToolchainSources, err = o.sources(gh, grants, kube); err != nil {
			return err
		}
		svc.Toolchains = &toolchain.Catalog{Sources: svc.ToolchainSources, GitHub: gh, Remotes: gh.Remote, Registry: &registry.Client{}}
		if o.updatesInterval > 0 {
			o.updates(ctx, svc, gh, kube)
		}
	}
	origins := httpx.OriginPolicyFromEnv()
	transportOptions = append(transportOptions,
		mcpserver.WithEndpointPath(o.mcpPath),
		mcpserver.WithAllowedHosts(origins.AllowedHosts...),
	)
	streamable := mcpserver.NewStreamableHTTPServer(api.NewMCPServer(svc, version, mcpOptions...), transportOptions...)
	var mcpHandler http.Handler = streamable
	if oauth != nil {
		mcpHandler = oauth.Protect(mcpHandler)
	}
	mcpHandler, err = httpx.ProtectOriginWith(mcpHandler, origins)
	if err != nil {
		return fmt.Errorf("%s / %s: %w", httpx.EnvAllowedHosts, httpx.EnvAllowedOrigins, err)
	}

	mux.Handle(o.mcpPath, http.MaxBytesHandler(mcpHandler, 1<<20))
	probes := health.New()
	probes.Mount(mux)
	srv := &http.Server{
		Addr:              o.listen,
		Handler:           tracing.HTTPHandler(mux, serviceName),
		ReadHeaderTimeout: 10 * time.Second,
		// No WriteTimeout: an MCP response stream outlives any fixed value.
		IdleTimeout: 120 * time.Second,
	}
	// The readiness probe reaches /readyz over this listener, so the pod is
	// ready only once it serves.
	probes.SetReady(true)
	slog.Info("serving", "listen", o.listen, "mcp", o.mcpPath, "version", version, "sources", svc.ToolchainSources != nil, "toolchains", svc.Toolchains != nil,
		"updates", svc.Toolchains != nil && svc.Toolchains.Updater != nil, "githubGrants", o.appClientID != "", "slack", o.gatewayURL != "")
	err = httpx.RunWithShutdown(ctx, srv, shutdownTimeout, func() context.Context { return context.WithoutCancel(ctx) }, func(drain context.Context) error {
		probes.SetReady(false)
		// An open MCP stream would hold the listener's drain.
		mcpErr := streamable.Shutdown(drain)
		return errors.Join(mcpErr, srv.Shutdown(drain))
	})
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	return errors.Join(err, oauth.Shutdown(cleanup))
}

// sources builds the source keeper: the configured sources, the owners and
// the API client of the added ones.
func (o serveOptions) sources(gh *github.Client, credentials source.Credentials, kube client.Client) (*source.Manager, error) {
	if o.namespace == "" {
		return nil, errors.New("--namespace (POD_NAMESPACE) names where the added sources are kept")
	}
	m := &source.Manager{
		Namespace: o.namespace, Owners: source.Owners{Groups: o.ownerGroups, Emails: o.ownerEmails},
		GitHub: gh, Credentials: credentials, InstallURL: o.appInstallURL,
	}
	if o.sourcesFile != "" {
		raw, err := os.ReadFile(o.sourcesFile)
		if err != nil {
			return nil, fmt.Errorf("read the configured sources: %w", err)
		}
		var file struct {
			Sources []source.Configured `json:"sources"`
		}
		if err := yaml.UnmarshalStrict(raw, &file); err != nil {
			return nil, fmt.Errorf("read the configured sources %s: %w", o.sourcesFile, err)
		}
		m.Configured = file.Sources
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if len(m.Owners.Groups) == 0 && len(m.Owners.Emails) == 0 {
		slog.Warn("no installation owner is configured (--owner-groups, --owner-emails): an added source is never approved")
	}
	m.Client = kube
	return m, nil
}

// kube is the manager's Kubernetes client: its ToolchainSources,
// ToolchainDeprecations and the updates' ConfigMap.
func (o serveOptions) kube() (client.Client, error) {
	cfg, err := config.GetConfig()
	if err != nil {
		return nil, fmt.Errorf("kubernetes client: %w", err)
	}
	cfg.Wrap(func(transport http.RoundTripper) http.RoundTripper { return otelhttp.NewTransport(transport) })
	scheme := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		return nil, err
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		return nil, err
	}
	c, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		return nil, fmt.Errorf("kubernetes client: %w", err)
	}
	return c, nil
}

// updates serves update_toolchain and starts the background job that marks
// outdated toolchains, posting into the sources' team channels through
// klaus-gateway when it is named.
func (o serveOptions) updates(ctx context.Context, svc *api.Service, gh *github.Client, kube client.Client) {
	token := envRenamed(updatesTokenEnv, "TOOLCHAIN_UPDATES_GITHUB_TOKEN", "GITHUB_TOKEN")
	updater := &update.Updater{Packages: svc.Sources, Writer: svc.Writer, Binaries: svc.Binaries, GitHub: gh, Token: token}
	watch := &update.Watch{Updater: updater, Client: kube, Namespace: o.namespace, Name: o.updatesConfigMap}
	svc.Toolchains.Updater, svc.Toolchains.Updates = updater, watch
	if o.gatewayURL != "" {
		watch.Notifier = &gateway.Client{URL: o.gatewayURL, TokenFile: o.gatewayTokenFile, HTTP: &http.Client{
			Timeout: 20 * time.Second, Transport: otelhttp.NewTransport(http.DefaultTransport),
		}}
	}
	go svc.Toolchains.RunUpdateDiscovery(ctx, token, o.updatesInterval)
}

// urlElicitor asks a caller to open the GitHub App's connect URL. Its
// requestState is sealed with a key derived from OAUTH_ENCRYPTION_KEY.
func urlElicitor() (*api.Elicitor, error) {
	sealer, err := oauthconfig.NewRequestStateSealerFromEnv()
	if err != nil {
		return nil, err
	}
	if sealer == nil {
		return nil, errors.New("the GitHub App's grants need OAUTH_ENCRYPTION_KEY")
	}
	return urlelicitationmcpgo.New(sealer, urlelicitationmcpgo.WithLogger(slog.Default()))
}

// updatesTokenEnv holds the background job's read-only GitHub token, which
// reads the sources' releases and the binaries' newest releases; without it
// public repositories are read anonymously.
const updatesTokenEnv = "TOOLCHAIN_MANAGER_UPDATES_GITHUB_TOKEN" //nolint:gosec // G101: a variable name, not a credential

// envRenamed reads name, else the first of its deprecated names that is set,
// with a warning naming the replacement.
func envRenamed(name string, deprecated ...string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	for _, old := range deprecated {
		if value := os.Getenv(old); value != "" {
			slog.Warn("deprecated environment variable: set its replacement", "variable", old, "replacement", name)
			return value
		}
	}
	return ""
}
