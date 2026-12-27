{{- define "labels" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/* The relay's config file. It maps ports to senders; the NetworkPolicy maps sources to ports. */}}
{{- define "config" -}}
{{- $senders := list }}
{{- range .Values.senders }}
{{- $senders = append $senders (omit . "source") }}
{{- end }}
{{- toYaml (merge (dict "senders" $senders) .Values.config) }}
{{- end }}
