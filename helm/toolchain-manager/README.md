# toolchain-manager

MCP server that manages toolchains for coding agents, their sources, package search and the Dockerfile they are built from.

**Homepage:** <https://github.com/giantswarm/toolchain-manager>

## Source Code

* <https://github.com/giantswarm/toolchain-manager>

## Requirements

| Repository | Name | Version |
|------------|------|---------|
| oci://gsoci.azurecr.io/charts/giantswarm | helm-mcp-lib | 0.14.0 |

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| owners | object | `{"emails":[],"groups":[]}` | The installation's owners, who approve a source a person adds once before its toolchains are offered: Dex groups and verified emails. Without any, an added source is never approved. |
| sources | list | `[{"registry":"gsoci.azurecr.io/giantswarm/agent-toolchains","repository":"giantswarm/agent-toolchains","slackChannel":"","team":""}]` | The toolchain sources the installation's configuration names, approved by being named here: each a GitHub repository (owner/name), the registry prefix its toolchains publish under, and the owning team: its GitHub team slug (`team`) and its Slack channel's ID (`slackChannel`, C0123ABCDE), where the outdated notices go. |
| github.api | string | `"https://api.github.com"` | GitHub API. |
| github.appInstallURL | string | `""` | Where a repository's owner installs the App, https://github.com/apps/<slug>/installations/new; add_source names it. |
| github.oauth | object | `{"client":{"id":"","secretKeyRef":{"key":"clientSecret","name":""}}}` | The toolchain-manager's GitHub App as an OAuth client (RFC 6749): the manager keeps each person's grant of the App and asks for a missing one with a URL mode elicitation of `<oauth issuer>/connect/github`, where the person authorizes the App as themselves. Register `<oauth issuer>/connect/github/callback` as the App's callback URL. `client.id` is the App's client ID, `client.secretKeyRef` the Secret in the release namespace with its client secret. The grants are sealed with the OAuth encryption key (`oauth.encryptionKey`) and kept in the OAuth storage (`oauth.storage`): in memory, a restart or another replica asks again. Needs a trusted issuer and `oauth.authorizationServer.enabled`, where the connect flow signs the person in. Empty `client.id`: muster's grant (`grantApp`, deprecated). |
| github.grantApp | string | `"github"` | Deprecated: set `github.oauth.client`. Provider App muster keeps the person's grant of the toolchain-manager's GitHub App as: muster attaches the person's token in `X-Muster-Grant-<app>` (an `aggregator.providerApps` entry of muster), taken while the manager holds no grant of the person's own. |
| updates.githubTokenSecretRef | object | `{"key":"token","name":""}` | Optional Secret with a read-only GitHub token for background discovery of private toolchain repositories (`TOOLCHAIN_MANAGER_UPDATES_GITHUB_TOKEN`). Public sources need no credential. |
| updates.interval | string | `"6h"` | How often the background job checks the pins of the toolchains the manager wrote and marks the outdated ones (Go duration); 0 serves no `update_toolchain` and no outdated mark. |
| klausGateway | object | `{"audience":"klaus-gateway","url":""}` | klaus-gateway's team-review endpoint, where the outdated notices are posted to a source's team channel. The manager calls it with its own projected ServiceAccount token, which klaus-gateway admits when its `reviews.allowedCallers` lists `system:serviceaccount:<namespace>:<serviceAccount>`. Empty `url` posts nothing: the mark stays in the tools. |
| klausGateway.url | string | `""` | Base URL, such as http://klaus-gateway.klaus-gateway.svc.cluster.local:8080. |
| klausGateway.audience | string | `"klaus-gateway"` | Audience of the projected token, klaus-gateway's `reviews.audience`. |
| crds.install | bool | `true` | Install the ToolchainSource CRD; kept on uninstall, so removing the chart never removes an added source. |
| serviceMonitor | object | `{}` | Deprecated: use `observability.metrics.serviceMonitor`. Each key set here (`enabled`, `interval`, `labels`) replaces the one there. |
| oauth.enabled | bool | `true` | Authenticate every MCP call; takes effect with a trusted issuer. |
| oauth.encryptionKey | object | `{"secretKeyRef":{"key":"encryption-key","name":""}}` | The key mcp-oauth seals the GitHub grants, the connect flow and the requestState with. Empty `secretKeyRef.name`: the chart generates it and keeps it in `<fullname>-oauth-encryption-key`. |
| oauth.storage | object | `{"type":"memory"}` | Where the server keeps the people's GitHub grants: `memory` (the default) loses them on every restart and keeps them per pod; set `type: valkey` with `valkey.address` and its credentials. |
| oauth.resourceServer | object | `{"requireResourceAccessTokens":false}` | The resource server: `trustedIssuers` (the issuers whose tokens are accepted), `authorizationServers` (empty: the trusted issuers marked `openIDProvider`), `resource`. Resource access tokens (RFC 8707) are not required while the platform forwards ID tokens (giantswarm/giantswarm#39102). |
| oauth.authorizationServer | object | `{"enabled":false}` | This server's own authorization server, off by default. `github.oauth.client` needs it on: its connect flow signs the person in here, with this server's own client at the OpenID Provider (`openIDProvider.type`, `issuer`, `client.id`, `client.secretKeyRef`; Dex's redirect URI is `<issuer>/oauth/callback`). `issuer` is this server's https URL (OAUTH_ISSUER); empty: `https://<fullname>.<global.domain>`. |
| oauth.requestStateSecret | object | `{"key":"key","name":"","previousKey":""}` | Deprecated: use `oauth.encryptionKey.secretKeyRef`. `name` and `key` are taken as it while it is unset; `previousKey` is ignored. |
| muster.mcpUrl | string | `""` | Deprecated and ignored: no outbound MCP endpoint is configured. |
| muster.agentManagerToolsPrefix | string | `""` | Deprecated and ignored: no outbound tool prefix is configured. |
| muster.mcpServer.enabled | bool | `false` | Register this server with muster. |
| muster.mcpServer.name | string | `"toolchain-manager"` | MCPServer name, the tools' prefix. |
| muster.mcpServer.namespace | string | `""` |  |
| muster.mcpServer.displayName | string | `"Toolchain Manager"` | Name the Dev Portal shows for this server. |
| muster.mcpServer.description | string | `"Toolchains for coding agents: sources, package search, binaries and the Dockerfile they are built from"` |  |
| muster.mcpServer.labels | object | `{"agent-platform.giantswarm.io/tool-group":"agent-platform"}` | Labels added to (and overriding) the MCPServer's. |
| muster.mcpServer.autoStart | bool | `true` |  |
| muster.mcpServer.suspended | bool | `false` |  |
| muster.mcpServer.timeout | int | `0` | Tool call timeout in seconds; 0 keeps muster's default. |
| muster.mcpServer.toolPrefix | string | `""` |  |
| muster.mcpServer.approval | object | `{"rule":"Allow","tools":{"add_binary":"Allow","add_packages":"Allow","add_source":"Allow","approve_source":"Allow","create_toolchain":"Allow","deprecate_toolchain":"Allow","describe_toolchain":"Allow","init_source":"Allow","list_sources":"Allow","list_toolchains":"Allow","remove_source":"Allow","search_packages":"Allow","toolchain_build_status":"Allow","update_toolchain":"Allow"}}` | The connector's tool approval. Every tool of this release is listed explicitly ("Allow all" preset: a platform management server), so the connector arrives reviewed. `rule` covers tools without their own entry, new ones included. `null` renders no approval. Muster's built-in floor asks agents for `approve_source`. |
| muster.mcpServer.family | object | `{}` |  |
| muster.mcpServer.headers | object | `{}` |  |
| muster.mcpServer.headersFrom | list | `[]` |  |
| muster.mcpServer.requestMeta | object | `{}` |  |
| muster.mcpServer.progress | object | `{}` |  |
| muster.mcpServer.auth | object | `{}` | How muster authenticates to this server (`forwardToken`, `requiredAudiences`, `authorizationServer`, ...). |
| muster.mcpServer.authorizationServer | object | `{}` | Deprecated: use `muster.mcpServer.auth.authorizationServer`, taken as it while that is unset. |
| observability.otel | object | `{"protocol":"http/protobuf"}` | OpenTelemetry export, OTLP over HTTP/protobuf by default; set `protocol: grpc` for a gRPC collector. |
| observability.metrics | object | `{}` | The metrics endpoint and its ServiceMonitor (`serviceMonitor.enabled`, `interval`, `labels`). |
| networkPolicy.enabled | bool | `false` | Render the NetworkPolicy. |
| networkPolicy.ingress | list | `[{"from":[{"podSelector":{"matchLabels":{"app.kubernetes.io/name":"muster"}}},{"podSelector":{"matchLabels":{"app.kubernetes.io/name":"agentgateway"}}}],"ports":[{"port":"http","protocol":"TCP"}]},{"from":[{"namespaceSelector":{"matchLabels":{"kubernetes.io/metadata.name":"kube-system"}},"podSelector":{"matchLabels":{"app.kubernetes.io/instance":"alloy-metrics","app.kubernetes.io/name":"alloy"}}}],"ports":[{"port":"metrics","protocol":"TCP"}]}]` | NetworkPolicyIngressRules: muster and agentgateway on `http`, alloy-metrics on `metrics`. |
| networkPolicy.egress | list | `[{"ports":[{"port":443,"protocol":"TCP"},{"port":6443,"protocol":"TCP"}],"to":[{"ipBlock":{"cidr":"0.0.0.0/0"}}]}]` | NetworkPolicyEgressRules: 443 everywhere (GitHub, the OCI registries, the Alpine mirror, Dex) and 6443 (the Kubernetes API). |
| networkPolicy.gatewayPeers | list | `[]` | Deprecated: list the peers in `ingress`. Replace the peers allowed to reach the MCP port. |
| networkPolicy.ingressNamespaces | list | `[]` | Deprecated: list the peers in `ingress`. Namespaces whose pods may reach the MCP port. |
| networkPolicy.metricsPeers | list | `[]` | Deprecated: list the peers in `ingress`. Replace the peers allowed to scrape metrics. |
| networkPolicy.metricsNamespaces | list | `[]` | Deprecated: list the peers in `ingress`. Namespaces whose pods may scrape metrics. |
| networkPolicy.allowKubeAPI | bool | `true` | Deprecated: edit `egress`. false drops port 6443 from `egress`. |
| networkPolicy.egressCIDRs | list | `[]` | Deprecated: add the rules to `egress`. Each CIDR becomes an egress rule. |
| ciliumNetworkPolicy | object | `{"egress":[{"toEntities":["world"],"toPorts":[{"ports":[{"port":"443","protocol":"TCP"}]}]},{"toEntities":["kube-apiserver"],"toPorts":[{"ports":[{"port":"443","protocol":"TCP"},{"port":"6443","protocol":"TCP"}]}]}],"enabled":false}` | The CiliumNetworkPolicy, off by default. Ingress is helm-mcp-lib's default. Egress: 443 to the world entity (GitHub, the OCI registries, the Alpine mirror, Dex) and the kube-apiserver entity on 443 and 6443. The chart adds the same derived egress as for `networkPolicy`. |
| resources | object | `{"requests":{"cpu":"20m","memory":"64Mi"}}` | The server's requests, below helm-mcp-lib's defaults; the limits are the library's. |
| podSecurityContext | object | `{"runAsGroup":1000,"runAsUser":1000}` | The pod's security context over helm-mcp-lib's: the image runs as the named user giantswarm, which `runAsNonRoot` checks only by its numeric IDs. |
| securityContext | object | `{"runAsGroup":1000,"runAsUser":1000}` | The container's security context over helm-mcp-lib's, with the same IDs. |
| nameOverride | string | `""` |  |
| fullnameOverride | string | `""` |  |
| image | object | `{}` |  |
| imagePullSecrets | list | `[]` |  |
| replicaCount | int | `1` |  |
| revisionHistoryLimit | int | `3` |  |
| strategy | object | `{}` |  |
| serviceAccount | object | `{}` |  |
| service | object | `{}` |  |
| mcp | object | `{}` |  |
| httpRoute | object | `{}` |  |
| podAnnotations | object | `{}` |  |
| podLabels | object | `{}` |  |
| goSettings | object | `{}` |  |
| nodeSelector | object | `{}` |  |
| tolerations | list | `[]` |  |
| affinity | object | `{}` |  |
| topologySpreadConstraints | list | `[]` |  |
| priorityClassName | string | `""` |  |
| lifecycle | object | `{}` |  |
| livenessProbe | object | `{}` |  |
| readinessProbe | object | `{}` |  |
| startupProbe | object | `{}` |  |
| args | list | `[]` |  |
| extraArgs | list | `[]` |  |
| extraEnv | list | `[]` |  |
| extraEnvFrom | list | `[]` |  |
| volumes | list | `[]` |  |
| volumeMounts | list | `[]` |  |
| initContainers | list | `[]` |  |
| extraContainers | list | `[]` |  |
| helm-mcp-lib | object | `{}` |  |

## CI values

`ci/ci-values.yaml` holds the values the CI render (`helm template` in app-build-suite) needs beyond the defaults, such as a `required` value without a default.
