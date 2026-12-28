{{/*
netvpc.googleApis: the private and restricted Google API addresses, as JSON,
written here alone and used by the routes and the DNS records.
https://docs.cloud.google.com/vpc/docs/configure-private-google-access
https://docs.cloud.google.com/vpc-service-controls/docs/private-connectivity
*/}}
{{- define "netvpc.googleApis" -}}
{{- toJson (dict
  "private" (dict
    "ipv4" (list "199.36.153.8" "199.36.153.9" "199.36.153.10" "199.36.153.11")
    "range" "199.36.153.8/30"
    "ipv6" "2600:2d00:2:2000::"
    "range6" "2600:2d00:2:2000::/64")
  "restricted" (dict
    "ipv4" (list "199.36.153.4" "199.36.153.5" "199.36.153.6" "199.36.153.7")
    "range" "199.36.153.4/30"
    "ipv6" "2600:2d00:2:1000::"
    "range6" "2600:2d00:2:1000::/64")) -}}
{{- end -}}
