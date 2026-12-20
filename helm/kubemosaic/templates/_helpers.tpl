{{/*
Expand the name of the chart.
*/}}
{{- define "kubemosaic.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "kubemosaic.fullname" -}}
{{- printf "%s-%s" .Release.Name (include "kubemosaic.name" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "kubemosaic.labels" -}}
app.kubernetes.io/name: {{ include "kubemosaic.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version | replace "+" "_" }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "kubemosaic.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kubemosaic.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}
