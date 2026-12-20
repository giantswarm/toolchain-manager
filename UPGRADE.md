# Upgrade notes

What an operator has to do or decide when upgrading, newest first. The
release notes on GitHub list every change; this file covers the actions.

A section is headed with the version that ships it (`## 0.10.0 — <title>`).
A pull request that adds notes heads them `## Next — <title>`; the release
renames each `Next` to its version.

## v0.8.0

### Shared libraries

The chart renders through helm-mcp-lib 0.14.0, and each library block is
validated by the library's schema of that block. The keys deprecated in 0.6.0
are removed. The keys below marked deprecated are still accepted for this
release, mapped onto the new ones and named in the install notes; move them
before the next release.

| Old | New |
|---|---|
| `auth.dex.issuerURL`, `auth.dex.jwksURL`, `auth.dex.caSecret`, `auth.trustedAudiences` | an `oauth.resourceServer.trustedIssuers` entry with `openIDProvider: true` (removed, deprecated since 0.6.0) |
| `auth.requestStateSecret` | `oauth.encryptionKey.secretKeyRef` (removed, deprecated since 0.6.0) |
| `muster.mcpServer.requiredAudiences` | `muster.mcpServer.auth.requiredAudiences` (removed, deprecated since 0.6.0) |
| `image.name`, `registry.domain` | `image.repository`, `image.registry` (removed, deprecated since 0.6.0) |
| `oauth.requestStateSecret` | `oauth.encryptionKey.secretKeyRef`; empty, the chart generates the key (deprecated; `previousKey` is ignored) |
| `muster.mcpServer.authorizationServer` | `muster.mcpServer.auth.authorizationServer` (deprecated, and the pin itself is, see below) |
| `muster.mcpUrl`, `muster.agentManagerToolsPrefix` | none: accepted and ignored (deprecated) |
| `networkPolicy.gatewayPeers`, `ingressNamespaces`, `metricsPeers`, `metricsNamespaces` | `networkPolicy.ingress`, NetworkPolicyIngressRules (deprecated) |
| `networkPolicy.allowKubeAPI`, `egressCIDRs` | `networkPolicy.egress`, NetworkPolicyEgressRules (deprecated) |
| `serviceMonitor.*` | `observability.metrics.serviceMonitor.*` (deprecated) |
| `TOOLCHAIN_UPDATES_GITHUB_TOKEN` | `TOOLCHAIN_MANAGER_UPDATES_GITHUB_TOKEN` (the old name is still read) |
| `K8S_POD_NAME`, `K8S_NODE_NAME` | `POD_NAME`, `NODE_NAME` |

- **The GitHub App's OAuth client.** The manager now holds each person's
  grant of its GitHub App. In the App's settings, set the callback URL to
  `<oauth issuer>/connect/github/callback`, where the issuer is
  `oauth.authorizationServer.issuer` (default
  `https://<fullname>.<global.domain>`), reachable from the person's browser,
  for example through `httpRoute`. Store the App's client secret in a Secret in
  the release namespace and set `github.oauth.client.id` and
  `github.oauth.client.secretKeyRef` (`name`, `key`, default `clientSecret`).
  A person without a grant is asked to connect at
  `<oauth issuer>/connect/github` with an MCP URL elicitation. The connect
  flow keeps its state in sealed cookies, so any replica serves it, but
  without Valkey storage (`oauth.storage.type: valkey`)
  the grants live in each pod's memory: a restart or another replica asks
  again, and the install notes warn.
- **The App's client needs the authorization server.** The connect flow signs
  the person in at the manager's own authorization server, so the chart
  refuses `github.oauth.client` unless `oauth.authorizationServer.enabled` is
  `true`. Give it its own client at the OpenID Provider, for example a Dex
  client `toolchain-manager` whose redirect URI is
  `<oauth issuer>/oauth/callback`: set
  `oauth.authorizationServer.openIDProvider.type` (`dex`), `issuer`,
  `client.id` and `client.secretKeyRef` (or `global.identity`). With more than
  one replica, set Valkey storage (`oauth.storage.type: valkey`,
  `oauth.storage.valkey.address` and its credentials) so every replica reads
  the grants. Without `github.oauth.client`, leave the authorization server
  off.
- **OAuth encryption key.** With a trusted issuer the pod always reads
  `OAUTH_ENCRYPTION_KEY_FILE`; the GitHub App's client needs it, since the
  grant, connect and request-state keys derive from it. Leave
  `oauth.encryptionKey.secretKeyRef` empty and the chart generates the key on
  install, keeps it in `<fullname>-oauth-encryption-key` across upgrades and
  on uninstall. A render without cluster access (`helm template`) has no key:
  name your own Secret there.
- **Muster's grant is deprecated.** Without `github.oauth.client`, the manager
  still takes muster's grant of `github.grantApp` (`--grant-app`, the
  MCPServer's `auth.providerApps`) for one more release; the install notes
  name it.
- **The registration pinned to the GitHub App is removed.** The chart refuses
  `muster.mcpServer.auth.authorizationServer` and
  `muster.mcpServer.authorizationServer`, and `--grant-pinned` is gone: a
  GitHub token as the bearer with the ID token in `X-Muster-Id-Token` is not
  an access token for this server (MCP 2025-11-25 authorization). agent-platform
  stopped rendering it in giantswarm/giantswarm#39393. Remove the pin and set
  `github.oauth.client`.
- **Pull request branches.** `create_toolchain` and `update_toolchain` open
  each attempt on a branch of its own, `toolchain/<name>_<suffix>`, instead
  of `toolchain/<name>`, with one open pull request per toolchain. Branch
  protection or automation that matches the old name needs the new pattern.
- **Resource access tokens are not required yet.** muster still forwards the
  person's Dex ID token, so `oauth.resourceServer.requireResourceAccessTokens`
  stays `false` and tokens bound to this server's resource (RFC 8707) are not
  enforced (giantswarm/giantswarm#39102).
- **Objects and pod.** Objects are named `<fullname>` (the release name when it
  contains `toolchain-manager`, else `<release>-toolchain-manager`); a release
  named `toolchain-manager` keeps every name. klaus-gateway's
  `reviews.allowedCallers` must name `system:serviceaccount:<namespace>:<fullname>`.
  The `app` label is gone. The pod gains a startup probe, `/tmp` as an
  emptyDir, `fsGroup: 1000`, `GOMEMLIMIT` and `GOGC`, a CPU and
  ephemeral-storage limit, and the trusted issuers' CAs move to
  `/etc/mcp-oauth`. The ServiceMonitor scrapes every 60s unless
  `interval` says otherwise.
- **CiliumNetworkPolicy.** `ciliumNetworkPolicy.enabled` renders one, off by
  default. It reaches the API server through the `kube-apiserver` entity, so
  it works where the NetworkPolicy's `ipBlock` does not.

### Release catalog and telemetry

- `list_toolchains` returns release and image metadata. For tools and Harnesses, call `describe_toolchain` for the selected version.
- Call agent-manager's `toolchain_users` separately for a usage preview. `deprecate_toolchain` requires confirmation and no longer needs the outbound Muster URL or tool prefix; the chart accepts `muster.mcpUrl` and `muster.agentManagerToolsPrefix` and ignores them (see Shared libraries).
- Update discovery reads public sources anonymously. Configure a read-only `TOOLCHAIN_MANAGER_UPDATES_GITHUB_TOKEN` (`updates.githubTokenSecretRef`) with access to private sources for background discovery.
- Interactive `add_binary` downloads public release assets anonymously. `update_toolchain` checks GitHub release metadata with the caller's grant and uses public assets for the build. Private release assets require a separate build credential and publishing policy.
- OTLP/HTTP Protobuf is now the chart default. Use your collector's OTLP/HTTP endpoint, usually port 4318. For an existing gRPC endpoint, set `observability.otel.protocol: grpc` explicitly.
- Logs go to stderr as JSON with trace context. Set `OTEL_LOGS_EXPORTER=otlp` or `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` to send logs through OTLP.
- GitHub App consent requires the client's URL-mode elicitation capability. Legacy MCP clients keep it in a session on the replica that accepted initialization. Use one replica or route each legacy session to its original replica. MCP 2026-07-28 carries capabilities on each request.

## 0.6.0 — mcp-oauth resource server and chart values on the shared layout

toolchain-manager validates the forwarded Dex ID token with mcp-oauth, as a
resource server only, and the chart takes the value names of the other MCP
servers (model-manager's layout). The old names keep working, deprecated; the
install notes list each one a release sets. An installation that sets only old
names renders the same Deployment as the equivalent new names, apart from the
CA volume's name and path.

| Old | New |
|---|---|
| `auth.dex.issuerURL` | the `issuer` of an `oauth.resourceServer.trustedIssuers` entry with `openIDProvider: true` |
| `auth.dex.jwksURL` | the `jwksURI` of that entry (the old default was discovered; the derived entry uses `<issuer>/keys`) |
| `auth.dex.caSecret` | the `certificateAuthority.secretKeyRef` of that entry |
| `auth.trustedAudiences` | the `audiences` of that entry, with `muster.mcpServer.auth.requiredAudiences` added |
| `auth.requestStateSecret` | `oauth.requestStateSecret` |
| `muster.mcpServer.requiredAudiences` | `muster.mcpServer.auth.requiredAudiences` |
| `image.name` | `image.repository` |
| `registry.domain` | `image.registry` |
| `--dex-issuer-url` (`DEX_ISSUER_URL`), `--dex-jwks-url`, `--dex-ca-file`, `--trusted-audiences` | `OAUTH_TRUSTED_ISSUERS`, `OAUTH_AUTHORIZATION_SERVERS`, `OAUTH_ISSUER` |

- **Probes and metrics.** The readiness probe moved to `/readyz` on the MCP
  port; `/healthz` stays the liveness probe. `/metrics` is served by the
  OpenTelemetry Prometheus exporter on `observability.metrics.port` (default
  9464) with `mcp_server_operation_duration_seconds` per tool; set
  `observability.metrics.enabled: false` to serve none. Traces go to
  `observability.otel.endpoint` when it is set. `serviceMonitor.enabled`
  renders a ServiceMonitor labelled with its
  `observability.giantswarm.io/tenant`; the scraper must be able to reach the
  metrics port.
- **New values, off by default.** `httpRoute.*` exposes the Service through a
  Gateway API HTTPRoute. `networkPolicy.*` restricts the pod's ingress to
  muster, agentgateway and the metrics scraper, and its egress to DNS, HTTPS,
  the Kubernetes API, muster, klaus-gateway, the trusted issuers' JWKS and the
  OTLP collector. Leave it off on Cilium without
  `policy-cidr-match-mode: nodes` unless `networkPolicy.egressCIDRs` lists the
  API server's addresses: an `ipBlock` does not match the control-plane nodes
  there, so the source tools and updates lose the Kubernetes API.
- **`oauth.enabled`** (default true) switches authentication off even with a
  trusted issuer. `oauth.authorizationServer.enabled` is always false;
  `oauth.resourceServer.resource` sets `OAUTH_RESOURCE`.

- **Private Dex.** The entry built from `auth.dex.*` lists the issuer and JWKS
  hosts in `allowPrivateIPJWKSHosts`. An entry you write is used as written:
  list a private JWKS host in it, or every call is refused with 401.
- **Resource identifier.** `oauth.authorizationServer.issuer` names the server
  in its protected resource metadata. Empty, it is
  `https://toolchain-manager.<global.domain>`. An installation that sets
  neither fails to render: set `oauth.authorizationServer.issuer` to the
  server's https URL.
- **Stateless endpoint.** `/mcp` hands out no `Mcp-Session-Id`; any replica
  answers any request.
- **Challenges.** A call without a valid token gets mcp-oauth's 401 with
  `resource_metadata`; `/.well-known/oauth-protected-resource` is served.
- **Browser and proxy access.** `/mcp` refuses cross-origin browser requests and,
  on a loopback listener, a foreign `Host`. A proxy in the same pod that keeps the
  public host needs `mcp.allowedHosts`; a web application on another origin
  needs `mcp.allowedOrigins`.
