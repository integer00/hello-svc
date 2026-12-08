{{- define "mychart.app" -}}
app_name: {{ .Chart.Name }}
app_version: "{{ .Chart.Version }}"
{{- end -}}

{{/* autoscaling.mode, validated: off | hpa | keda */}}
{{- define "hello.autoscalingMode" -}}
{{- $mode := .Values.autoscaling.mode | default "off" -}}
{{- if not (has $mode (list "off" "hpa" "keda" "keda-http")) -}}
{{- fail (printf "autoscaling.mode must be off, hpa, keda or keda-http (got %q)" $mode) -}}
{{- end -}}
{{- if and (has $mode (list "hpa" "keda")) (lt (int .Values.autoscaling.minReplicas) 1) -}}
{{- fail (printf "autoscaling.minReplicas must be >= 1 with mode %s (scale to zero needs mode keda-http)" $mode) -}}
{{- end -}}
{{- if and (eq $mode "keda-http") (not .Values.gateway.enabled) -}}
{{- fail "autoscaling.mode keda-http needs gateway.enabled (traffic must reach the interceptor through the HTTPRoute)" -}}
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
