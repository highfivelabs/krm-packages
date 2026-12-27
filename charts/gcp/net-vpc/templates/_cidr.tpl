{{- /*
Copyright 2026 High Five Labs
SPDX-License-Identifier: Apache-2.0
Address math. Canonical copy: lib/_cidr.tpl; hack/sync-lib.sh puts it into the
charts that use it.

cidrsubnet (list PREFIX NEWBITS NETNUM): PREFIX lengthened by NEWBITS bits, and
of the blocks of that size the one numbered NETNUM, from 0. The name, arguments
and results are those of Terraform's function of the same name.
(list "10.0.0.0/16" 4 3) is 10.0.48.0/20. IPv4 only.
*/ -}}
{{- define "cidrsubnet.pow2" -}}{{- $p := 1 -}}{{- range until (int .) -}}{{- $p = mul $p 2 -}}{{- end -}}{{- $p -}}{{- end -}}

{{/* cidrsubnet.overlap (list A B): "true" when the two IPv4 ranges share an address. */}}
{{- define "cidrsubnet.overlap" -}}
{{- $a := splitList "/" (include "cidrsubnet" (list (index . 0) 0 0)) -}}
{{- $b := splitList "/" (include "cidrsubnet" (list (index . 1) 0 0)) -}}
{{- /* They do when they agree up to the shorter prefix. */ -}}
{{- $len := min (atoi (index $a 1)) (atoi (index $b 1)) -}}
{{- if eq (include "cidrsubnet" (list (printf "%s/%d" (index $a 0) $len) 0 0)) (include "cidrsubnet" (list (printf "%s/%d" (index $b 0) $len) 0 0)) -}}true{{- end -}}
{{- end -}}

{{- define "cidrsubnet" -}}
{{- $prefix := index . 0 -}}
{{- if contains ":" $prefix -}}{{- fail (printf "cidrsubnet: %s is IPv6: only IPv4 is supported" $prefix) -}}{{- end -}}
{{- if not (regexMatch `^(0*(25[0-5]|2[0-4][0-9]|1?[0-9]?[0-9])\.){3}0*(25[0-5]|2[0-4][0-9]|1?[0-9]?[0-9])/0*(3[0-2]|[12]?[0-9])$` $prefix) -}}
{{- fail (printf "cidrsubnet: %s is not an IPv4 range" $prefix) -}}
{{- end -}}
{{- /* toJson writes a whole number of 0 or more as digits only; int would read "a" as 0. */ -}}
{{- range list (index . 1) (index . 2) -}}
{{- if not (regexMatch `^[0-9]+$` (toJson .)) -}}{{- fail (printf "cidrsubnet: %s: newbits and netnum must be whole numbers of 0 or more, not %s" $prefix (toJson .)) -}}{{- end -}}
{{- end -}}
{{- $newbits := int (index . 1) -}}{{- $netnum := int64 (index . 2) -}}
{{- $p := splitList "/" $prefix -}}{{- $have := atoi (index $p 1) -}}{{- $o := splitList "." (index $p 0) -}}
{{- $size := int (add $have $newbits) -}}
{{- if gt $size 32 -}}{{- fail (printf "cidrsubnet: %s has no room for %d more bits" $prefix $newbits) -}}{{- end -}}
{{- $blocks := int64 (include "cidrsubnet.pow2" $newbits) -}}
{{- if ge $netnum $blocks -}}{{- fail (printf "cidrsubnet: %d more bits of %s number %d blocks; netnum %d is outside them" $newbits $prefix $blocks $netnum) -}}{{- end -}}
{{- $a := add (mul (atoi (index $o 0)) 16777216) (mul (atoi (index $o 1)) 65536) (mul (atoi (index $o 2)) 256) (atoi (index $o 3)) -}}
{{- /* Clear the bits after the prefix, then count blocks from there. */ -}}
{{- $a = sub $a (mod $a (int64 (include "cidrsubnet.pow2" (sub 32 $have)))) -}}
{{- $a = add $a (mul $netnum (int64 (include "cidrsubnet.pow2" (sub 32 $size)))) -}}
{{- printf "%d.%d.%d.%d/%d" (div $a 16777216) (mod (div $a 65536) 256) (mod (div $a 256) 256) (mod $a 256) $size -}}
{{- end -}}
