{{/*
One Deployment. Context: root, name, component.
*/}}
{{- define "assemble.deployment" -}}
{{- $root := .root -}}
{{- $name := .name -}}
{{- $c := .component -}}
{{- $port := $c.containerPort | default 8080 -}}
{{- if eq $name "mcp" -}}
{{- $port = $root.Values.mcp.port | default $port -}}
{{- end -}}
{{- $replicas := $c.replicaCount | default 1 -}}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "assemble.serviceName" (dict "root" $root "name" $name) }}
  labels:
    {{- include "assemble.componentLabels" (dict "root" $root "name" $name) | nindent 4 }}
spec:
  replicas: {{ $replicas }}
  selector:
    matchLabels:
      {{- include "assemble.selector" (dict "root" $root "name" $name) | nindent 6 }}
  template:
    metadata:
      labels:
        {{- include "assemble.selector" (dict "root" $root "name" $name) | nindent 8 }}
        {{- with $root.Values.podLabels }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
      annotations:
        checksum/secret: {{ include (print $root.Template.BasePath "/secret.yaml") $root | sha256sum }}
        {{- with $root.Values.podAnnotations }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
    spec:
      automountServiceAccountToken: {{ $root.Values.automountServiceAccountToken }}
      {{- with $root.Values.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      securityContext:
        {{- toYaml $root.Values.podSecurityContext | nindent 8 }}
      containers:
        - name: assemble
          image: {{ include "assemble.image" $root }}
          imagePullPolicy: {{ $root.Values.image.pullPolicy }}
          args:
            {{- toYaml $c.args | nindent 12 }}
          securityContext:
            {{- toYaml $root.Values.securityContext | nindent 12 }}
          ports:
            - name: http
              containerPort: {{ $port }}
              protocol: TCP
            {{- if and (eq $name "all") $root.Values.mcp.enabled }}
            - name: mcp
              containerPort: {{ $root.Values.mcp.port }}
              protocol: TCP
            {{- end }}
          env:
            {{- range $k, $v := $c.env }}
            - name: {{ $k }}
              value: {{ $v | quote }}
            {{- end }}
            {{- $mcpEnv := $c.env | default dict }}
            {{- $injectMCP := or (and (eq $name "all") $root.Values.mcp.enabled) (eq $name "mcp") }}
            {{- if and $injectMCP (not (hasKey $mcpEnv "MCP_HTTP_ADDR")) }}
            - name: MCP_HTTP_ADDR
              value: {{ printf ":%v" $root.Values.mcp.port | quote }}
            {{- end }}
            {{- if and $injectMCP (not (hasKey $mcpEnv "MCP_LOG_LEVEL")) }}
            - name: MCP_LOG_LEVEL
              value: {{ $root.Values.mcp.logLevel | default "info" | quote }}
            {{- end }}
            {{- if and $injectMCP (not (hasKey $mcpEnv "MCP_PUBLIC_URL")) }}
            - name: MCP_PUBLIC_URL
              value: {{ include "assemble.mcpPublicURL" $root | quote }}
            {{- end }}
            {{- if and $injectMCP (not (hasKey $mcpEnv "MCP_OIDC_ISSUER")) }}
            - name: MCP_OIDC_ISSUER
              value: {{ include "assemble.mcpIssuer" $root | quote }}
            {{- end }}
            {{- if and (eq $name "mcp") (not (hasKey $mcpEnv "MCP_ACCOUNTS_BASE_URL")) }}
            - name: MCP_ACCOUNTS_BASE_URL
              value: {{ printf "http://%s:%v" (include "assemble.serviceName" (dict "root" $root "name" "accounts")) ($root.Values.services.accounts.service.port | default $root.Values.service.port) | quote }}
            {{- end }}
            {{- if and (eq $name "mcp") (not (hasKey $mcpEnv "MCP_BOARD_BASE_URL")) }}
            - name: MCP_BOARD_BASE_URL
              value: {{ printf "http://%s:%v" (include "assemble.serviceName" (dict "root" $root "name" "board")) ($root.Values.services.board.service.port | default $root.Values.service.port) | quote }}
            {{- end }}
            {{- if and (eq $name "mcp") (not (hasKey $mcpEnv "MCP_STATIONS_BASE_URL")) }}
            - name: MCP_STATIONS_BASE_URL
              value: {{ printf "http://%s:%v" (include "assemble.serviceName" (dict "root" $root "name" "stations")) ($root.Values.services.stations.service.port | default $root.Values.service.port) | quote }}
            {{- end }}
            {{- if and (eq $name "gateway") (not (hasKey $c.env "GATEWAY_ACCOUNTS_BASE_URL")) }}
            - name: GATEWAY_ACCOUNTS_BASE_URL
              value: {{ printf "http://%s:%v" (include "assemble.serviceName" (dict "root" $root "name" "accounts")) ($root.Values.services.accounts.service.port | default $root.Values.service.port) | quote }}
            {{- end }}
            {{- if and (eq $name "gateway") (not (hasKey $c.env "GATEWAY_STATIONS_BASE_URL")) }}
            - name: GATEWAY_STATIONS_BASE_URL
              value: {{ printf "http://%s:%v" (include "assemble.serviceName" (dict "root" $root "name" "stations")) ($root.Values.services.stations.service.port | default $root.Values.service.port) | quote }}
            {{- end }}
            {{- if and (eq $name "gateway") (not (hasKey $c.env "GATEWAY_BOARD_BASE_URL")) }}
            - name: GATEWAY_BOARD_BASE_URL
              value: {{ printf "http://%s:%v" (include "assemble.serviceName" (dict "root" $root "name" "board")) ($root.Values.services.board.service.port | default $root.Values.service.port) | quote }}
            {{- end }}
            {{- if and (eq $name "gateway") (hasKey $root.Values.services "artifacts") (not (hasKey $c.env "GATEWAY_ARTIFACTS_BASE_URL")) }}
            - name: GATEWAY_ARTIFACTS_BASE_URL
              value: {{ printf "http://%s:%v" (include "assemble.serviceName" (dict "root" $root "name" "artifacts")) ($root.Values.services.artifacts.service.port | default $root.Values.service.port) | quote }}
            {{- end }}
            {{- if and (eq $name "board") (not (hasKey $c.env "BOARD_ACCOUNTS_BASE_URL")) }}
            - name: BOARD_ACCOUNTS_BASE_URL
              value: {{ printf "http://%s:%v" (include "assemble.serviceName" (dict "root" $root "name" "accounts")) ($root.Values.services.accounts.service.port | default $root.Values.service.port) | quote }}
            {{- end }}
            {{- if and (eq $name "board") (hasKey $root.Values.services "artifacts") (not (hasKey $c.env "BOARD_ARTIFACTS_BASE_URL")) }}
            - name: BOARD_ARTIFACTS_BASE_URL
              value: {{ printf "http://%s:%v" (include "assemble.serviceName" (dict "root" $root "name" "artifacts")) ($root.Values.services.artifacts.service.port | default $root.Values.service.port) | quote }}
            {{- end }}
            {{- $env := $c.env | default dict }}
            {{- $secretEnv := $c.secretEnv | default list }}
            {{- $artifacts := $root.Values.artifacts }}
            {{- $injectArtifacts := include "assemble.artifactsWorkload" (dict "name" $name) }}
            {{- if and $injectArtifacts (not (hasKey $env "ARTIFACTS_S3_ENDPOINT")) }}
            - name: ARTIFACTS_S3_ENDPOINT
              value: {{ $artifacts.s3.endpoint | quote }}
            {{- end }}
            {{- if and $injectArtifacts (not (hasKey $env "ARTIFACTS_S3_BUCKET")) }}
            - name: ARTIFACTS_S3_BUCKET
              value: {{ $artifacts.s3.bucket | quote }}
            {{- end }}
            {{- if and $injectArtifacts (not (hasKey $env "ARTIFACTS_S3_REGION")) }}
            - name: ARTIFACTS_S3_REGION
              value: {{ $artifacts.s3.region | quote }}
            {{- end }}
            {{- if and $injectArtifacts (not (hasKey $env "ARTIFACTS_S3_PATH_STYLE")) }}
            - name: ARTIFACTS_S3_PATH_STYLE
              value: {{ $artifacts.s3.pathStyle | toString | quote }}
            {{- end }}
            {{- if and $injectArtifacts (not (hasKey $env "ARTIFACTS_MAX_ARTIFACT_BYTES")) }}
            - name: ARTIFACTS_MAX_ARTIFACT_BYTES
              value: {{ include "assemble.artifactBytes" $artifacts.limits.maxArtifactBytes | quote }}
            {{- end }}
            {{- if and $injectArtifacts (not (hasKey $env "ARTIFACTS_MAX_TYPE_BYTES")) }}
            - name: ARTIFACTS_MAX_TYPE_BYTES
              value: {{ include "assemble.artifactBytes" $artifacts.limits.maxTypeBytes | quote }}
            {{- end }}
            {{- if and (or (eq $name "all") (eq $name "gateway")) (not (hasKey $env "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES")) }}
            - name: GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES
              value: {{ include "assemble.artifactBytes" $artifacts.limits.maxArtifactBytes | quote }}
            {{- end }}
            {{- range $key := $secretEnv }}
            {{- if or $root.Values.mcp.enabled (not (hasPrefix "MCP_" $key)) }}
            - name: {{ $key }}
              valueFrom:
                secretKeyRef:
                  name: {{ include "assemble.secretName" $root }}
                  key: {{ $key }}
            {{- end }}
            {{- end }}
            {{- if $injectArtifacts }}
            {{- range $key := list "ARTIFACTS_S3_ACCESS_KEY" "ARTIFACTS_S3_SECRET_KEY" }}
            {{- if and (not (has $key $secretEnv)) (not (hasKey $env $key)) }}
            - name: {{ $key }}
              valueFrom:
                secretKeyRef:
                  name: {{ include "assemble.secretName" $root }}
                  key: {{ $key }}
                  optional: true
            {{- end }}
            {{- end }}
            {{- end }}
            {{- with $c.extraEnv }}
            {{- toYaml . | nindent 12 }}
            {{- end }}
          {{- /* Probes stay on the http port. In mode all that is the gateway.
                The mcp port is not probed: Mount failing exits the process,
                so this readiness check covers the listener. */}}
          startupProbe:
            httpGet:
              path: {{ $root.Values.probes.startup.path }}
              port: http
            periodSeconds: {{ $root.Values.probes.startup.periodSeconds }}
            timeoutSeconds: {{ $root.Values.probes.startup.timeoutSeconds }}
            failureThreshold: {{ $root.Values.probes.startup.failureThreshold }}
          livenessProbe:
            httpGet:
              path: {{ $root.Values.probes.liveness.path }}
              port: http
            periodSeconds: {{ $root.Values.probes.liveness.periodSeconds }}
            timeoutSeconds: {{ $root.Values.probes.liveness.timeoutSeconds }}
            failureThreshold: {{ $root.Values.probes.liveness.failureThreshold }}
          readinessProbe:
            httpGet:
              path: {{ $root.Values.probes.readiness.path }}
              port: http
            periodSeconds: {{ $root.Values.probes.readiness.periodSeconds }}
            timeoutSeconds: {{ $root.Values.probes.readiness.timeoutSeconds }}
            failureThreshold: {{ $root.Values.probes.readiness.failureThreshold }}
          {{- $res := $c.resources | default $root.Values.resources }}
          {{- if $res }}
          resources:
            {{- toYaml $res | nindent 12 }}
          {{- end }}
          {{- if $root.Values.securityContext.readOnlyRootFilesystem }}
          volumeMounts:
            - name: tmp
              mountPath: /tmp
          {{- end }}
      {{- if $root.Values.securityContext.readOnlyRootFilesystem }}
      volumes:
        - name: tmp
          emptyDir: {}
      {{- end }}
      {{- with $root.Values.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $root.Values.affinity }}
      affinity:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with $root.Values.tolerations }}
      tolerations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
{{- end }}

{{/*
ClusterIP (or configured type) Service for one workload.
*/}}
{{- define "assemble.service" -}}
{{- $root := .root -}}
{{- $name := .name -}}
{{- $c := .component -}}
{{- $enabled := true -}}
{{- $svc := $c.service | default dict -}}
{{- if hasKey $svc "enabled" -}}
{{- $enabled = $svc.enabled -}}
{{- end -}}
{{- $listen := $svc.port | default $root.Values.service.port -}}
{{- if eq $name "mcp" -}}
{{- $listen = $root.Values.mcp.port | default $listen -}}
{{- end -}}
{{- if $enabled }}
apiVersion: v1
kind: Service
metadata:
  name: {{ include "assemble.serviceName" (dict "root" $root "name" $name) }}
  labels:
    {{- include "assemble.componentLabels" (dict "root" $root "name" $name) | nindent 4 }}
spec:
  type: {{ $svc.type | default $root.Values.service.type }}
  selector:
    {{- include "assemble.selector" (dict "root" $root "name" $name) | nindent 4 }}
  ports:
    - name: http
      port: {{ $listen }}
      targetPort: http
      protocol: TCP
    {{- if and (eq $name "all") $root.Values.mcp.enabled }}
    - name: mcp
      port: {{ $root.Values.mcp.port }}
      targetPort: mcp
      protocol: TCP
    {{- end }}
{{- end }}
{{- end }}
