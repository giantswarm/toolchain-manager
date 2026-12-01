# toolchain-manager

MCP server that manages toolchains for coding agents, their sources, package search and the Dockerfile they are built from.

**Homepage:** <https://github.com/giantswarm/toolchain-manager>

## Source Code

* <https://github.com/giantswarm/toolchain-manager>

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| image.name | string | `"giantswarm/toolchain-manager"` | Image repository below `registry.domain`. |
| image.tag | string | `""` | Image tag; empty is the chart's appVersion. |
| image.pullPolicy | string | `"IfNotPresent"` |  |
| registry.domain | string | `"gsoci.azurecr.io"` |  |
| replicaCount | int | `1` |  |
| mcp.path | string | `"/mcp"` | Path of the MCP endpoint. |
| mcp.allowedHosts | list | `[]` | Host header values the MCP endpoint is reached by beside its own (`MCP_ALLOWED_HOSTS`): a proxy in the same pod that keeps the public host. Also passed to mcp-go's DNS rebinding check. |
| mcp.allowedOrigins | list | `[]` | Browser origins trusted for cross-origin requests to the MCP endpoint (`MCP_ALLOWED_ORIGINS`), each `https://host[:port]`: a web application on another origin. |
| service.port | int | `8080` |  |
| oauth.resourceServer.authorizationServers | list | `[]` | Issuers the protected resource metadata names as authorization servers (`OAUTH_AUTHORIZATION_SERVERS`); each must be a trusted issuer. Empty: the trusted issuers marked `openIDProvider`. |
| oauth.resourceServer.trustedIssuers | list | `[]` | The issuers whose JWTs are accepted (`OAUTH_TRUSTED_ISSUERS`). A trust anchor: set it only from the release's own values or a GitOps-managed ConfigMap that only installation administrators write. Each entry: `issuer`, `jwksURI` and `audiences` (required), `subjectClaim` (`sub` or `email`), `acceptedTypHeaders`, `allowedClaims`, `allowPrivateIPJWKSHosts`, `openIDProvider` (true for the provider whose accepted bearers are used as ID tokens; the tools need one), and `certificateAuthority` with a `secretKeyRef` (`name`, `key`). Empty uses the deprecated `auth.dex.*` and `auth.trustedAudiences`. |
| oauth.resourceServer.requireResourceAccessTokens | bool | `false` | Accept only tokens whose audience names this server's resource (`OAUTH_REQUIRE_RESOURCE_ACCESS_TOKENS`), as MCP requires. Off while the platform forwards ID tokens (giantswarm/giantswarm#39102). |
| oauth.authorizationServer.issuer | string | `""` | Base URL of this server, its resource identifier in the protected resource metadata (`OAUTH_ISSUER`). Empty: `http://<name>.<namespace>.svc.cluster.local:<service.port>`, the address muster calls; an `http` URL that is not loopback also sets `OAUTH_ALLOW_INSECURE_HTTP`. |
| oauth.requestStateSecret | object | `{"key":"key","name":"","previousKey":""}` | Existing Secret in the release namespace with the 32-byte key (base64 or hex) that seals the requestState of a URL interaction relayed to the tool's caller as URL mode elicitation, mounted as `OAUTH_REQUEST_STATE_KEY_FILE`; `previousKey` names the Secret's key holding the key before a rotation, mounted as `OAUTH_REQUEST_STATE_PREVIOUS_KEY_FILE`. Each server has its own key. Empty name uses the deprecated `auth.requestStateSecret`; with neither, a URL interaction is answered as a tool error naming its URL. |
| auth.dex.issuerURL | string | `""` | Deprecated: the `issuer` of an `oauth.resourceServer.trustedIssuers` entry with `openIDProvider: true`. |
| auth.dex.jwksURL | string | `""` | Deprecated: the `jwksURI` of an `oauth.resourceServer.trustedIssuers` entry. Empty: `<issuerURL>/keys`. |
| auth.dex.caSecret | object | `{"key":"ca.crt","name":""}` | Deprecated: the `certificateAuthority.secretKeyRef` of an `oauth.resourceServer.trustedIssuers` entry. |
| auth.trustedAudiences | list | `[]` | Deprecated: the `audiences` of an `oauth.resourceServer.trustedIssuers` entry. Together with `muster.mcpServer.requiredAudiences`. |
| auth.requestStateSecret | object | `{"key":"key","name":"","previousKey":""}` | Deprecated: use `oauth.requestStateSecret`. |
| owners | object | `{"emails":[],"groups":[]}` | The installation's owners, who approve a source a person adds once before its toolchains are offered: Dex groups and verified emails. Without any, an added source is never approved. |
| sources | list | `[{"registry":"gsoci.azurecr.io/giantswarm/agent-toolchains","repository":"giantswarm/agent-toolchains","slackChannel":"","team":""}]` | The toolchain sources the installation's configuration names, approved by being named here: each a GitHub repository (owner/name), the registry prefix its toolchains publish under, and the owning team: its GitHub team slug (`team`) and its Slack channel's ID (`slackChannel`, C0123ABCDE), where the outdated notices go. |
| github.api | string | `"https://api.github.com"` | GitHub API. |
| github.grantApp | string | `"github"` | Provider App muster keeps the person's grant of the toolchain-manager's GitHub App as: muster attaches the person's token in `X-Muster-Grant-<app>` (an `aggregator.providerApps` entry of muster). |
| github.appInstallURL | string | `""` | Where a repository's owner installs the App, https://github.com/apps/<slug>/installations/new; add_source names it. |
| updates.interval | string | `"6h"` | How often the background job checks the pins of the toolchains the manager wrote and marks the outdated ones (Go duration); 0 serves no `update_toolchain` and no outdated mark. |
| klausGateway | object | `{"audience":"klaus-gateway","url":""}` | klaus-gateway's team-review endpoint, where the outdated notices are posted to a source's team channel. The manager calls it with its own projected ServiceAccount token, which klaus-gateway admits when its `reviews.allowedCallers` lists `system:serviceaccount:<namespace>:toolchain-manager`. Empty `url` posts nothing: the mark stays in the tools. |
| klausGateway.url | string | `""` | Base URL, such as http://klaus-gateway.klaus-gateway.svc.cluster.local:8080. |
| klausGateway.audience | string | `"klaus-gateway"` | Audience of the projected token, klaus-gateway's `reviews.audience`. |
| crds.install | bool | `true` | Install the ToolchainSource CRD; kept on uninstall, so removing the chart never removes an added source. |
| muster.mcpUrl | string | `"http://muster.agent-platform.svc.cluster.local:8090/mcp"` | muster's MCP endpoint, where `deprecate_toolchain` asks agent-manager, as the person, which agents and Sessions use a toolchain. Rendered with `agentManagerToolsPrefix`; either empty serves no `deprecate_toolchain`. |
| muster.agentManagerToolsPrefix | string | `"x_agent-manager_"` | agent-manager's tool prefix in muster. |
| muster.mcpServer.enabled | bool | `false` | Register this server with muster: an `MCPServer` in the release namespace, its tools `x_<name>_<tool>`. Needs a trusted issuer (`oauth.resourceServer.trustedIssuers`). |
| muster.mcpServer.name | string | `"toolchain-manager"` | MCPServer name, the tools' prefix. |
| muster.mcpServer.displayName | string | `"Toolchain Manager"` | Name the Dev Portal shows for this server. |
| muster.mcpServer.autoStart | bool | `true` |  |
| muster.mcpServer.description | string | `"Toolchains for coding agents: sources, package search, binaries and the Dockerfile they are built from"` |  |
| muster.mcpServer.timeout | int | `0` | Tool call timeout in seconds; 0 keeps muster's default. |
| muster.mcpServer.requiredAudiences | list | `[]` | Audiences muster requests at login and forwards in the token. |
| muster.mcpServer.authorizationServer | object | `{}` | Pin the registration to the toolchain-manager's GitHub App instead of `github.grantApp`'s provider App (the shape before muster kept provider Apps): issuer (https://github.com/apps/<id>), expectedIssuer, authorizationEndpoint, tokenEndpoint and clientCredentialsSecretRef (name, namespace, clientIdKey, clientSecretKey) of muster's `auth.authorizationServer`, `grantScope: subject`. The bearer is then the person's App token, the Dex ID token arrives in `X-Muster-Id-Token`, and a person without the grant is answered with the App's sign-in link. Empty: provider Apps. |
| muster.mcpServer.labels | object | `{}` | Labels added to (and overriding) the MCPServer's. |
| muster.mcpServer.approval | object | `{"rule":"Allow","tools":{"add_binary":"Allow","add_packages":"Allow","add_source":"Allow","approve_source":"Allow","create_toolchain":"Allow","deprecate_toolchain":"Allow","describe_toolchain":"Allow","init_source":"Allow","list_sources":"Allow","list_toolchains":"Allow","remove_source":"Allow","search_packages":"Allow","toolchain_build_status":"Allow","update_toolchain":"Allow"}}` | The connector's tool approval (the MCPServer's `spec.approval`). Every tool of this release is listed explicitly ("Allow all" preset: a platform management server), so the connector arrives reviewed. `rule` covers tools without their own entry, new ones included. Values: Allow | Ask | Block (Block hides and refuses). Override per tool in installation values; `null` renders none (`{}` does not: Helm merges it into the default) and the connector runs every tool, shown as not reviewed. On a governed platform muster asks an agent caller before every tool not on its safe list, whatever these settings say; on a trusted platform these settings apply. Muster's built-in floor asks agents in both modes for `approve_source`. Needs a muster whose MCPServer CRD carries `spec.approval`. Details: https://github.com/giantswarm/agent-platform/blob/main/docs/tool-approval.md |
| resources.requests.cpu | string | `"20m"` |  |
| resources.requests.memory | string | `"64Mi"` |  |
| resources.limits.memory | string | `"256Mi"` |  |
| podSecurityContext.runAsNonRoot | bool | `true` |  |
| podSecurityContext.runAsUser | int | `65532` |  |
| podSecurityContext.runAsGroup | int | `65532` |  |
| podSecurityContext.seccompProfile.type | string | `"RuntimeDefault"` |  |
| securityContext.allowPrivilegeEscalation | bool | `false` |  |
| securityContext.readOnlyRootFilesystem | bool | `true` |  |
| securityContext.capabilities.drop[0] | string | `"ALL"` |  |

## CI values

`ci/ci-values.yaml` holds the values the CI render (`helm template` in app-build-suite) needs beyond the defaults, such as a `required` value without a default.
