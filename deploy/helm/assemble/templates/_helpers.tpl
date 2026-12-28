{{/*
Expand the name of the chart.
*/}}
{{- define "assemble.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Full name of the release, truncated for a DNS label.
*/}}
{{- define "assemble.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- define "assemble.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "assemble.labels" -}}
helm.sh/chart: {{ include "assemble.chart" . }}
{{ include "assemble.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "assemble.selectorLabels" -}}
app.kubernetes.io/name: {{ include "assemble.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "assemble.image" -}}
{{- $tag := .Values.image.tag | default .Chart.AppVersion -}}
{{- printf "%s:%s" .Values.image.repository $tag -}}
{{- end }}

{{- define "assemble.secretName" -}}
{{- if .Values.secrets.existingSecret -}}
{{- .Values.secrets.existingSecret -}}
{{- else -}}
{{- include "assemble.fullname" . -}}
{{- end -}}
{{- end }}

{{/*
Service name for a workload. .root is the chart root, .name is all or a service key.
*/}}
{{- define "assemble.serviceName" -}}
{{- if eq .name "all" -}}
{{- include "assemble.fullname" .root -}}
{{- else -}}
{{- printf "%s-%s" (include "assemble.fullname" .root) .name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end }}

{{- define "assemble.componentLabels" -}}
{{ include "assemble.labels" .root }}
app.kubernetes.io/component: {{ .name }}
{{- end }}

{{- define "assemble.selector" -}}
{{ include "assemble.selectorLabels" .root }}
app.kubernetes.io/component: {{ .name }}
{{- end }}

{{- define "assemble.ingressBackend" -}}
{{- if .Values.ingress.serviceName -}}
{{- .Values.ingress.serviceName -}}
{{- else if eq .Values.mode "all" -}}
{{- include "assemble.fullname" . -}}
{{- else -}}
{{- printf "%s-gateway" (include "assemble.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end }}

{{- define "assemble.ingressPort" -}}
{{- if eq .Values.mode "split" -}}
{{- .Values.services.gateway.service.port | default .Values.service.port -}}
{{- else -}}
{{- .Values.all.service.port | default .Values.service.port -}}
{{- end -}}
{{- end }}

{{/*
Ingress path for the MCP listener. A missing leading slash is added.
*/}}
{{- define "assemble.mcpPath" -}}
{{- $path := .Values.mcp.path | default "/mcp" -}}
{{- if not (hasPrefix "/" $path) -}}
{{- printf "/%s" $path -}}
{{- else -}}
{{- $path -}}
{{- end -}}
{{- end -}}

{{/*
Protected-resource metadata, served by the mcp listener next to mcp.path.
*/}}
{{- define "assemble.mcpMetadataPath" -}}
/.well-known/oauth-protected-resource
{{- end -}}

{{/*
Service that receives Ingress traffic for the mcp paths.
Mode all uses the all-in-one Service. Split uses the mcp Service.
ingress.serviceName does not apply here.
*/}}
{{- define "assemble.mcpServiceName" -}}
{{- if eq .Values.mode "all" -}}
{{- include "assemble.fullname" . -}}
{{- else -}}
{{- include "assemble.serviceName" (dict "root" . "name" "mcp") -}}
{{- end -}}
{{- end -}}

{{/*
MCP_PUBLIC_URL. An explicit mcp.publicURL wins. Otherwise the URL is
https:// plus the first ingress host plus mcp.path, so it tracks the host
operators already set. The scheme is https; set mcp.publicURL for http.
*/}}
{{- define "assemble.mcpPublicURL" -}}
{{- if .Values.mcp.publicURL -}}
{{- .Values.mcp.publicURL -}}
{{- else -}}
{{- $host := "assemble.example.com" -}}
{{- if and .Values.ingress.hosts (index .Values.ingress.hosts 0).host -}}
{{- $host = (index .Values.ingress.hosts 0).host -}}
{{- end -}}
{{- printf "https://%s%s" $host (include "assemble.mcpPath" .) -}}
{{- end -}}
{{- end -}}

{{/*
MCP_OIDC_ISSUER. An explicit mcp.issuer wins. Otherwise the gateway issuer
for this mode, so the two cannot drift.
*/}}
{{- define "assemble.mcpIssuer" -}}
{{- if .Values.mcp.issuer -}}
{{- .Values.mcp.issuer -}}
{{- else if eq .Values.mode "split" -}}
{{- index .Values.services.gateway.env "GATEWAY_OIDC_ISSUER" | default "https://auth.example.com" -}}
{{- else -}}
{{- index .Values.all.env "GATEWAY_OIDC_ISSUER" | default "https://auth.example.com" -}}
{{- end -}}
{{- end -}}

{{/*
Byte limit as decimal digits. Helm can otherwise print large integers in
scientific notation.
*/}}
{{- define "assemble.artifactBytes" -}}
{{- printf "%d" (int64 .) -}}
{{- end -}}

{{/*
True when this workload reads ARTIFACTS_* storage settings.
mode all is the all-in-one container. In split mode that is services.artifacts.
*/}}
{{- define "assemble.artifactsWorkload" -}}
{{- if or (eq .name "all") (eq .name "artifacts") -}}
true
{{- end -}}
{{- end -}}

{{/*
Fail rendering when backup is on and a required setting is missing.
Each message names the values key so the operator can fill it in.
*/}}
{{- define "assemble.backupValidate" -}}
{{- if .Values.backup.enabled -}}
{{- if not .Values.backup.host -}}
{{- fail "backup.host is required when backup.enabled is true" -}}
{{- end -}}
{{- if not .Values.backup.databases -}}
{{- fail "backup.databases is required when backup.enabled is true" -}}
{{- end -}}
{{- if not .Values.backup.existingSecret -}}
{{- fail "backup.existingSecret is required when backup.enabled is true" -}}
{{- end -}}
{{- if not .Values.backup.existingClaim -}}
{{- fail "backup.existingClaim is required when backup.enabled is true" -}}
{{- end -}}
{{- end -}}
{{- end -}}
