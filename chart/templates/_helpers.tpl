{{- define "mychart.app" -}}
app_name: {{ .Chart.Name }}
app_version: "{{ .Chart.Version }}"
{{- end -}}

{{/* autoscaling.mode, validated: off | hpa | keda */}}
{{- define "hello.autoscalingMode" -}}
{{- $mode := .Values.autoscaling.mode | default "off" -}}
{{- if not (has $mode (list "off" "hpa" "keda")) -}}
{{- fail (printf "autoscaling.mode must be off, hpa or keda (got %q)" $mode) -}}
{{- end -}}
{{- if and (eq $mode "hpa") (lt (int .Values.autoscaling.minReplicas) 1) -}}
{{- fail "autoscaling.minReplicas must be >= 1 with mode hpa (scale to zero needs mode keda)" -}}
{{- end -}}
{{- $mode -}}
{{- end }}

{{/* Lowest replica count the Deployment can run at; decides whether a PDB makes sense. */}}
{{- define "hello.minReplicas" -}}
{{- if eq (include "hello.autoscalingMode" .) "off" -}}
{{- .Values.replicaCount -}}
{{- else -}}
{{- .Values.autoscaling.minReplicas -}}
{{- end -}}
{{- end }}
