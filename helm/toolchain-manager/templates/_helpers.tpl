{{/*
Resolves the values helm-mcp-lib reads from the chart's own, once per render
and in place, so every template and the library see the same: every library
template reads .Values, which the templates of one chart share.
  oauth.enabled          false without a trusted issuer: the package and
                         Dockerfile tools are then served unauthenticated.
  oauth.resourceServer.authorizationServers
                         the trusted issuers marked openIDProvider when empty.
  observability.metrics.serviceMonitor
                         each key the deprecated serviceMonitor sets.
  serviceAccount.automount
                         whether the source tools run, unless set: they keep
                         ToolchainSources as the ServiceAccount (rbac.yaml).
  oauth.encryptionKey.secretKeyRef
                         the deprecated oauth.requestStateSecret's name and
                         key while unset.
  muster.mcpServer.auth.authorizationServer
                         the deprecated muster.mcpServer.authorizationServer
                         while unset.
  networkPolicy.ingress  rebuilt from the deprecated gatewayPeers,
                         ingressNamespaces, metricsPeers and
                         metricsNamespaces while any is set.
  networkPolicy.egress   without port 6443 under the deprecated
                         allowKubeAPI false, and a rule per deprecated
                         egressCIDRs entry.
The deprecated keys set are recorded for the install notes; muster.mcpUrl and
muster.agentManagerToolsPrefix are recorded and otherwise ignored.
Call at the top of every template:

  {{- include "toolchain-manager.normalize" . }}
*/}}
{{- define "toolchain-manager.normalize" -}}
{{- if not (hasKey .Values "__toolchainManagerNormalized") -}}
{{- $deprecated := dict -}}
{{- $oauth := .Values.oauth | default dict -}}
{{- $resourceServer := $oauth.resourceServer | default dict -}}
{{- $issuers := $resourceServer.trustedIssuers | default list -}}
{{- $auth := and (dig "enabled" true $oauth) (gt (len $issuers) 0) -}}
{{- $_ := set $oauth "enabled" $auth -}}
{{- if and $auth (not $resourceServer.authorizationServers) -}}
{{- $servers := list -}}
{{- range $issuers }}{{ if .openIDProvider }}{{ $servers = append $servers .issuer }}{{ end }}{{ end -}}
{{- if not $servers -}}
{{- fail "oauth.resourceServer.authorizationServers names no issuer and no trusted issuer is marked openIDProvider: MCP clients discover the authorization server from the protected resource metadata (RFC 9728)" -}}
{{- end -}}
{{- $_ := set $resourceServer "authorizationServers" $servers -}}
{{- end -}}
{{- $_ := set $oauth "resourceServer" $resourceServer -}}
{{- with $oauth.requestStateSecret -}}
{{- if .name -}}
{{- $_ := set $deprecated "oauth.requestStateSecret" "oauth.encryptionKey.secretKeyRef" -}}
{{- $encryptionKey := $oauth.encryptionKey | default dict -}}
{{- if not (dig "secretKeyRef" "name" "" $encryptionKey) -}}
{{- $_ := set $encryptionKey "secretKeyRef" (dict "name" .name "key" (.key | default "key")) -}}
{{- $_ := set $oauth "encryptionKey" $encryptionKey -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $_ := set .Values "oauth" $oauth -}}
{{- $muster := .Values.muster | default dict -}}
{{- if $muster.mcpUrl }}{{ $_ := set $deprecated "muster.mcpUrl" "" }}{{ end -}}
{{- if $muster.agentManagerToolsPrefix }}{{ $_ := set $deprecated "muster.agentManagerToolsPrefix" "" }}{{ end -}}
{{- $server := $muster.mcpServer | default dict -}}
{{- with $server.authorizationServer -}}
{{- $_ := set $deprecated "muster.mcpServer.authorizationServer" "muster.mcpServer.auth.authorizationServer" -}}
{{- $serverAuth := $server.auth | default dict -}}
{{- if not $serverAuth.authorizationServer -}}
{{- $_ := set $serverAuth "authorizationServer" (deepCopy .) -}}
{{- $_ := set $server "auth" $serverAuth -}}
{{- end -}}
{{- end -}}
{{- $policy := .Values.networkPolicy | default dict -}}
{{- if or $policy.gatewayPeers $policy.ingressNamespaces $policy.metricsPeers $policy.metricsNamespaces -}}
{{- range $key := list "gatewayPeers" "ingressNamespaces" "metricsPeers" "metricsNamespaces" -}}
{{- if get $policy $key }}{{ $_ := set $deprecated (printf "networkPolicy.%s" $key) "networkPolicy.ingress" }}{{ end -}}
{{- end -}}
{{- $mcpFrom := $policy.gatewayPeers | default (list (dict "podSelector" (dict "matchLabels" (dict "app.kubernetes.io/name" "muster"))) (dict "podSelector" (dict "matchLabels" (dict "app.kubernetes.io/name" "agentgateway")))) -}}
{{- range $policy.ingressNamespaces -}}
{{- $mcpFrom = append $mcpFrom (dict "namespaceSelector" (dict "matchLabels" (dict "kubernetes.io/metadata.name" .))) -}}
{{- end -}}
{{- $metricsFrom := $policy.metricsPeers | default (list (dict "namespaceSelector" (dict "matchLabels" (dict "kubernetes.io/metadata.name" "kube-system")) "podSelector" (dict "matchLabels" (dict "app.kubernetes.io/name" "alloy" "app.kubernetes.io/instance" "alloy-metrics")))) -}}
{{- range $policy.metricsNamespaces -}}
{{- $metricsFrom = append $metricsFrom (dict "namespaceSelector" (dict "matchLabels" (dict "kubernetes.io/metadata.name" .))) -}}
{{- end -}}
{{- $_ := set $policy "ingress" (list (dict "from" $mcpFrom "ports" (list (dict "port" "http" "protocol" "TCP"))) (dict "from" $metricsFrom "ports" (list (dict "port" "metrics" "protocol" "TCP")))) -}}
{{- end -}}
{{- if and (hasKey $policy "allowKubeAPI") (not $policy.allowKubeAPI) -}}
{{- $_ := set $deprecated "networkPolicy.allowKubeAPI" "networkPolicy.egress" -}}
{{- $egress := list -}}
{{- range $policy.egress -}}
{{- $rule := deepCopy . -}}
{{- if .ports -}}
{{- $ports := list -}}
{{- range .ports }}{{ if ne (toString .port) "6443" }}{{ $ports = append $ports . }}{{ end }}{{ end -}}
{{- $_ := set $rule "ports" $ports -}}
{{- end -}}
{{- if or (not .ports) $rule.ports }}{{ $egress = append $egress $rule }}{{ end -}}
{{- end -}}
{{- $_ := set $policy "egress" $egress -}}
{{- end -}}
{{- with $policy.egressCIDRs -}}
{{- $_ := set $deprecated "networkPolicy.egressCIDRs" "networkPolicy.egress" -}}
{{- $egress := $policy.egress | default list -}}
{{- range . }}{{ $egress = append $egress (dict "to" (list (dict "ipBlock" (dict "cidr" .)))) }}{{ end -}}
{{- $_ := set $policy "egress" $egress -}}
{{- end -}}
{{- with .Values.serviceMonitor -}}
{{- $_ := set $deprecated "serviceMonitor" "observability.metrics.serviceMonitor" -}}
{{- $observability := $.Values.observability | default dict -}}
{{- $metrics := $observability.metrics | default dict -}}
{{- $_ := set $metrics "serviceMonitor" (mergeOverwrite ($metrics.serviceMonitor | default dict) (deepCopy .)) -}}
{{- $_ := set $observability "metrics" $metrics -}}
{{- $_ := set $.Values "observability" $observability -}}
{{- end -}}
{{- $serviceAccount := .Values.serviceAccount | default dict -}}
{{- if not (hasKey $serviceAccount "automount") -}}
{{- $_ := set $serviceAccount "automount" $auth -}}
{{- end -}}
{{- $_ := set .Values "serviceAccount" $serviceAccount -}}
{{- $_ := set .Values "__toolchainManagerNormalized" (dict "auth" $auth "deprecated" $deprecated) -}}
{{- end -}}
{{- end -}}

{{/*
"true" when every MCP call is authenticated and the source tools are served:
oauth.enabled with a trusted issuer.
*/}}
{{- define "toolchain-manager.auth" -}}
{{- include "toolchain-manager.normalize" . -}}
{{- if (get .Values "__toolchainManagerNormalized").auth }}true{{ else }}false{{ end -}}
{{- end -}}

{{/*
The GitHub App's OAuth client the manager holds the people's grants with, as
JSON {id, secretKeyRef}; {} while github.oauth.client.id is empty. Fails on a
client the chart cannot run: without a trusted issuer (the connect flow is
served at the OAuth issuer and the grants are sealed with the OAuth
encryption key), without the authorization server (the connect flow signs the
person in at it) or without its Secret.
*/}}
{{- define "toolchain-manager.githubOAuthClient" -}}
{{- $client := dig "oauth" "client" dict .Values.github -}}
{{- if or $client.id (dig "secretKeyRef" "name" "" $client) -}}
{{- $id := required "github.oauth.client.id is required with github.oauth.client.secretKeyRef.name" $client.id -}}
{{- if ne (include "toolchain-manager.auth" .) "true" -}}
{{- fail "github.oauth.client needs oauth.enabled and oauth.resourceServer.trustedIssuers: the person connects the App at the OAuth issuer's /connect/github, and the grants are sealed with the OAuth encryption key" -}}
{{- end -}}
{{- $name := required "github.oauth.client.secretKeyRef.name is required with github.oauth.client.id" (dig "secretKeyRef" "name" "" $client) -}}
{{- $key := required "github.oauth.client.secretKeyRef.key is required with github.oauth.client.id" (dig "secretKeyRef" "key" "" $client) -}}
{{- if not (include "helm-mcp-lib.oauth.values" . | fromJson).authorizationServer.enabled -}}
{{- fail "github.oauth.client needs oauth.authorizationServer.enabled: the connect flow signs the person in at the toolchain-manager's own authorization server, with its own client at the OpenID Provider (oauth.authorizationServer.openIDProvider)" -}}
{{- end -}}
{{- toJson (dict "id" $id "secretKeyRef" (dict "name" $name "key" $key)) -}}
{{- else -}}
{{- toJson dict -}}
{{- end -}}
{{- end -}}

{{/*
The server's arguments, as a YAML list. Call with the root context.
*/}}
{{- define "toolchain-manager.args" -}}
{{- $service := include "helm-mcp-lib.service.values" . | fromJson -}}
{{- $mcp := include "helm-mcp-lib.mcp.values" . | fromJson -}}
{{- $server := include "helm-mcp-lib.musterMCPServer.values" . | fromJson -}}
{{- if $service.mcpPort -}}
{{- fail "toolchain-manager serves MCP and its probes on one listener: use service.port" -}}
{{- end -}}
- serve
- --listen=:{{ int $service.port }}
- --mcp-path={{ $mcp.path }}
- --github-api={{ .Values.github.api }}
{{- if eq (include "toolchain-manager.auth" .) "true" }}
- --sources-file=/etc/toolchain-manager/sources/sources.yaml
{{- with .Values.owners.groups }}
- --owner-groups={{ join "," . }}
{{- end }}
{{- with .Values.owners.emails }}
- --owner-emails={{ join "," . }}
{{- end }}
{{- if not (include "toolchain-manager.githubOAuthClient" . | fromJson).id }}
- --grant-app={{ .Values.github.grantApp }}
{{- end }}
{{- if $server.auth.authorizationServer }}
- --grant-pinned=true
{{- end }}
{{- with .Values.github.appInstallURL }}
- --github-app-install-url={{ . }}
{{- end }}
- --updates-interval={{ .Values.updates.interval }}
{{- if .Values.klausGateway.url }}
- --klaus-gateway-url={{ .Values.klausGateway.url }}
- --klaus-gateway-token-file=/var/run/secrets/klaus-gateway/token
{{- end }}
{{- end }}
{{- end -}}

{{/*
The OAuth issuer the library renders (OAUTH_ISSUER), empty without
authentication.
*/}}
{{- define "toolchain-manager.oauthIssuer" -}}
{{- if eq (include "toolchain-manager.auth" .) "true" -}}
{{- range (include "helm-mcp-lib.oauth.settings" . | fromJson).env -}}
{{- if eq .name "OAUTH_ISSUER" }}{{ .value }}{{ end -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Where an http(s) URL is reached, as "<namespace>:<port>" for an in-cluster
Service host (<svc>.<namespace>[.svc[.cluster.local]]), else ":<port>".
Without a port in the URL: 443 for https, else 80. Empty for an empty URL.
Usage: include "toolchain-manager.urlTarget" "http://klaus-gateway.klaus-gateway.svc.cluster.local:8080"
*/}}
{{- define "toolchain-manager.urlTarget" -}}
{{- with . -}}
{{- $url := urlParse (ternary . (printf "http://%s" .) (contains "://" .)) -}}
{{- $hostPort := splitList ":" $url.host -}}
{{- $port := ternary "443" "80" (eq $url.scheme "https") -}}
{{- if eq (len $hostPort) 2 }}{{ $port = index $hostPort 1 }}{{ end -}}
{{- $labels := splitList "." (first $hostPort) -}}
{{- $namespace := "" -}}
{{- if or (eq (len $labels) 2) (and (ge (len $labels) 3) (eq (index $labels 2) "svc")) -}}
{{- $namespace = index $labels 1 -}}
{{- end -}}
{{- printf "%s:%s" $namespace $port -}}
{{- end -}}
{{- end -}}

{{/*
The endpoints the manager calls beyond public HTTPS (443 everywhere, which
the policies' own egress allows), as a JSON list of {namespace, port}:
klaus-gateway, each trusted issuer's JWKS, the authorization server's Dex and
the Valkey of oauth.storage with authentication, the GitHub API and the OTLP
collector. An empty namespace is any address.
*/}}
{{- define "toolchain-manager.egressTargets" -}}
{{- $targets := list -}}
{{- if eq (include "toolchain-manager.auth" .) "true" -}}
{{- with .Values.klausGateway.url -}}
{{- $targets = append $targets (include "toolchain-manager.urlTarget" .) -}}
{{- end -}}
{{- range .Values.oauth.resourceServer.trustedIssuers -}}
{{- $targets = append $targets (include "toolchain-manager.urlTarget" .jwksURI) -}}
{{- end -}}
{{- $settings := include "helm-mcp-lib.oauth.settings" . | fromJson -}}
{{- range $settings.env -}}
{{- if has .name (list "OAUTH_DEX_ISSUER_URL" "OAUTH_VALKEY_ADDR") -}}
{{- $targets = append $targets (include "toolchain-manager.urlTarget" .value) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $targets = append $targets (include "toolchain-manager.urlTarget" .Values.github.api) -}}
{{- with (include "helm-mcp-lib.otel.values" . | fromJson).endpoint -}}
{{- $targets = append $targets (include "toolchain-manager.urlTarget" .) -}}
{{- end -}}
{{- $out := list -}}
{{- range $targets | uniq -}}
{{- if ne . ":443" -}}
{{- $parts := splitList ":" . -}}
{{- $out = append $out (dict "namespace" (first $parts) "port" (last $parts | int)) -}}
{{- end -}}
{{- end -}}
{{- toJson $out -}}
{{- end -}}
