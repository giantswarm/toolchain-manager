{{/* vim: set filetype=mustache: */}}
{{/*
Expand the name of the chart.
*/}}
{{- define "name" -}}
{{- .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Create chart name and version as used by the chart label. A label value is at
most 63 characters and begins and ends alphanumeric: the cut of a long version
(a branch build's <version>-dev.<branch>.<date>.<time>.<sha>, or the
<version>+<digest> helm-controller installs) can land on any run of ".", "_"
(from "+") and "-", so the whole run is trimmed.
*/}}
{{- define "chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimAll "-._" -}}
{{- end -}}

{{/*
Common labels
*/}}
{{- define "labels.common" -}}
app: {{ include "name" . | quote }}
{{ include "labels.selector" . }}
app.kubernetes.io/managed-by: {{ .Release.Service | quote }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
application.giantswarm.io/team: {{ index .Chart.Annotations "io.giantswarm.application.team" | quote }}
helm.sh/chart: {{ include "chart" . | quote }}
{{- end -}}

{{/*
Selector labels
*/}}
{{- define "labels.selector" -}}
app.kubernetes.io/name: {{ include "name" . | quote }}
app.kubernetes.io/instance: {{ .Release.Name | quote }}
{{- end -}}

{{/*
"true" when every MCP call is authenticated by the person's Dex ID token and
the source tools are served: oauth.enabled and a trusted issuer is configured.
*/}}
{{- define "toolchain-manager.auth" -}}
{{- if and .Values.oauth.enabled (include "toolchain-manager.oauth" . | fromJson).trustedIssuers }}true{{ else }}false{{ end -}}
{{- end -}}

{{/*
The image reference: image.registry, else the deprecated registry.domain,
else gsoci.azurecr.io; image.repository, else the deprecated image.name,
else giantswarm/toolchain-manager; image.tag, else the chart's appVersion.
*/}}
{{- define "toolchain-manager.image" -}}
{{- $registry := .Values.image.registry | default .Values.registry.domain | default "gsoci.azurecr.io" -}}
{{- $repository := .Values.image.repository | default .Values.image.name | default "giantswarm/toolchain-manager" -}}
{{- printf "%s/%s:%s" $registry $repository (.Values.image.tag | default .Chart.AppVersion) -}}
{{- end -}}

{{/*
The audiences muster requests at login: muster.mcpServer.auth.requiredAudiences,
else the deprecated muster.mcpServer.requiredAudiences.
*/}}
{{- define "toolchain-manager.requiredAudiences" -}}
{{- $m := .Values.muster.mcpServer -}}
{{- toJson (dig "auth" "requiredAudiences" list $m | default $m.requiredAudiences | default list) -}}
{{- end -}}

{{/*
Where an http(s) URL is reached, as "<namespace>:<port>" for an in-cluster
Service host (<svc>.<namespace>[.svc[.cluster.local]]), else ":<port>".
Without a port in the URL: 443 for https, else 80. Empty for an empty URL.
Usage: include "toolchain-manager.urlTarget" "http://muster.agent-platform.svc.cluster.local:8090/mcp"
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
The OTLP collector the traces go to, as urlTarget renders it. Without a port
in the endpoint: 443 for https, else the protocol's (4317 gRPC, 4318 HTTP).
Empty without an endpoint.
*/}}
{{- define "toolchain-manager.otlpTarget" -}}
{{- $otel := .Values.observability.otel -}}
{{- with $otel.endpoint -}}
{{- $url := urlParse (ternary . (printf "http://%s" .) (contains "://" .)) -}}
{{- if or (contains ":" $url.host) (eq $url.scheme "https") -}}
{{- include "toolchain-manager.urlTarget" . -}}
{{- else -}}
{{- $target := include "toolchain-manager.urlTarget" (printf "http://%s:%s" $url.host (ternary "4318" "4317" (eq $otel.protocol "http/protobuf"))) -}}
{{- $target -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
The OAuth settings the Deployment renders, as JSON. Each comes from the
oauth.* layout, else from the deprecated auth.* key it replaces:
  trustedIssuers        oauth.resourceServer.trustedIssuers, else one entry
                        for auth.dex.issuerURL marked openIDProvider, with
                        auth.dex.jwksURL (else <issuer>/keys),
                        auth.dex.caSecret and the audiences
  authorizationServers  oauth.resourceServer.authorizationServers, else the
                        openIDProvider issuers
  issuer                oauth.authorizationServer.issuer, else
                        https://<name>.<global.domain>, else the render fails
  resource              oauth.resourceServer.resource
  requestState          oauth.requestStateSecret, else auth.requestStateSecret
mounts lists the CA Secrets to mount, each {volume, dir, secret, key}.
*/}}
{{- define "toolchain-manager.oauth" -}}
{{- $o := .Values.oauth -}}
{{- $rs := $o.resourceServer -}}
{{- $r := dict "mounts" list -}}
{{- $issuers := list -}}
{{- range $i, $entry := $rs.trustedIssuers -}}
{{- $out := omit $entry "certificateAuthority" -}}
{{- with $entry.certificateAuthority -}}
{{- $ca := dict "volume" (printf "trusted-issuer-ca-%d" $i) "dir" (printf "/etc/toolchain-manager/trusted-issuer-ca/%d" $i) -}}
{{- $_ := set $ca "secret" (required (printf "oauth.resourceServer.trustedIssuers[%d].certificateAuthority.secretKeyRef.name is required" $i) (dig "secretKeyRef" "name" "" .)) -}}
{{- $_ = set $ca "key" (dig "secretKeyRef" "key" "" . | default "ca.crt") -}}
{{- $_ = set $out "caFile" (printf "%s/%s" $ca.dir $ca.key) -}}
{{- $_ = set $r "mounts" (append $r.mounts $ca) -}}
{{- end -}}
{{- $issuers = append $issuers $out -}}
{{- end -}}
{{- $dex := .Values.auth.dex -}}
{{- if and (not $issuers) $dex.issuerURL -}}
{{- $issuer := trimSuffix "/" $dex.issuerURL -}}
{{- $jwks := $dex.jwksURL | default (printf "%s/keys" $issuer) -}}
{{- $hosts := list -}}
{{- range list $issuer $jwks -}}
{{- $host := (urlParse .).hostname -}}
{{- if and $host (not (regexMatch "^[0-9.:]+$" $host)) (not (has $host $hosts)) }}{{ $hosts = append $hosts $host }}{{ end -}}
{{- end -}}
{{- $entry := dict "issuer" $issuer "jwksURI" $jwks "audiences" (include "toolchain-manager.audiences" . | splitList ",") "acceptedTypHeaders" (list "" "JWT") "allowPrivateIPJWKSHosts" $hosts "openIDProvider" true -}}
{{- with $dex.caSecret.name -}}
{{- $ca := dict "volume" "dex-ca" "dir" "/etc/toolchain-manager/dex-ca" "secret" . "key" ($dex.caSecret.key | default "ca.crt") -}}
{{- $_ := set $entry "caFile" (printf "%s/%s" $ca.dir $ca.key) -}}
{{- $_ = set $r "mounts" (append $r.mounts $ca) -}}
{{- end -}}
{{- $issuers = list $entry -}}
{{- end -}}
{{- $_ := set $r "trustedIssuers" $issuers -}}
{{- if and $issuers $o.enabled -}}
{{- $servers := $rs.authorizationServers -}}
{{- if not $servers -}}
{{- range $issuers }}{{ if .openIDProvider }}{{ $servers = append $servers .issuer }}{{ end }}{{ end -}}
{{- end -}}
{{- if not $servers -}}
{{- fail "oauth.resourceServer.authorizationServers names no issuer and no trusted issuer is marked openIDProvider: MCP clients discover the authorization server from the protected resource metadata (RFC 9728)" -}}
{{- end -}}
{{- $_ = set $r "authorizationServers" $servers -}}
{{- $domain := dig "domain" "" (.Values.global | default dict) -}}
{{- $derived := ternary (printf "https://%s.%s" (include "name" .) $domain) "" (ne $domain "") -}}
{{- $issuer := required "oauth.authorizationServer.issuer is required with a trusted issuer (or set global.domain): the https URL this server names itself by in its protected resource metadata (RFC 9728)" ($o.authorizationServer.issuer | default $derived) -}}
{{- $_ = set $r "issuer" $issuer -}}
{{- $host := (urlParse $issuer).hostname -}}
{{- $_ = set $r "insecure" (and (hasPrefix "http://" $issuer) (not (has $host (list "localhost" "127.0.0.1" "::1")))) -}}
{{- $_ = set $r "resource" $rs.resource -}}
{{- end -}}
{{- $_ = set $r "requestState" (ternary $o.requestStateSecret .Values.auth.requestStateSecret (ne $o.requestStateSecret.name "")) -}}
{{- toJson $r -}}
{{- end -}}

{{/*
The trusted audiences: auth.trustedAudiences and the ones muster requests
(toolchain-manager.requiredAudiences), which every forwarded token carries.
*/}}
{{- define "toolchain-manager.audiences" -}}
{{- $a := concat (.Values.auth.trustedAudiences | default list) (include "toolchain-manager.requiredAudiences" . | fromJsonArray) | uniq -}}
{{- if not $a }}{{ fail "auth.trustedAudiences names no audience: the Dex client ids whose ID tokens muster forwards" }}{{ end -}}
{{- join "," $a -}}
{{- end -}}
