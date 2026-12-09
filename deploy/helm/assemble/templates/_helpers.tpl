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
