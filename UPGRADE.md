# Upgrade notes

What an operator has to do or decide when upgrading, newest first. The
release notes on GitHub list every change; this file covers the actions.

A section is headed with the version that ships it (`## 0.10.0 — <title>`).
A pull request that adds notes heads them `## Next — <title>`; the release
renames each `Next` to its version.

## Next — Release catalog and telemetry

- `list_toolchains` returns release and image metadata. For tools and Harnesses, call `describe_toolchain` for the selected version.
- Call agent-manager's `toolchain_users` separately for a usage preview. `deprecate_toolchain` requires confirmation and no longer needs the outbound Muster URL or tool prefix. The chart accepts the old values and ignores them.
- Update discovery reads public sources anonymously. Configure a read-only `TOOLCHAIN_UPDATES_GITHUB_TOKEN` with access to private sources for background discovery.
- Interactive `add_binary` downloads public release assets anonymously. `update_toolchain` checks GitHub release metadata with the caller's grant and uses public assets for the build. Private release assets require a separate build credential and publishing policy.
- OTLP/HTTP Protobuf is now the chart default. Use your collector's OTLP/HTTP endpoint, usually port 4318. For an existing gRPC endpoint, set `observability.otel.protocol: grpc` explicitly.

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
