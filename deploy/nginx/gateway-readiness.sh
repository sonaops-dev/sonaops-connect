#!/bin/sh
# Run within Edge. Only discovered ingress addresses can enter the upstream.
set -eu

configuration=/etc/nginx/gateway-upstream.conf
scratch=$1
recheck=$2
trap 'wait; exit 0' INT TERM

discover_gateways() {
  nslookup -type=A gateway 127.0.0.11 2>/dev/null | awk '
    /^Name:/ { answer = 1 }
    answer && $1 == "Address:" && split($2, part, ".") == 4 {
      for (i = 1; i <= 4; i++) {
        if (part[i] !~ /^[0-9]+$/ || length(part[i]) > 3 || part[i] > 255) next
      }
      print $2
    }
  ' | sort -u
}

while [ ! -s /var/run/nginx.pid ]; do
  sleep 1
done

while :; do
  addresses=$(discover_gateways)
  # Wait for all probes so an unavailable replica cannot delay healthy peers by
  # more than one probe timeout. Each job writes only its own result.
  for address in $addresses; do
    (
      if wget -q -T 2 -O /dev/null "http://$address:28410/readyz"; then
        printf '%s\n' "$address" > "$scratch/ready.$address"
      fi
    ) &
  done
  wait
  ready=
  for address in $addresses; do
    if [ -f "$scratch/ready.$address" ]; then
      ready="$ready $address"
      rm "$scratch/ready.$address"
    fi
  done
  # A discovered but unready Gateway can still report why it is unable to serve.
  targets=${ready:-$addresses}
  if [ -n "$targets" ]; then
    {
      printf 'upstream gateway_targets {\n'
      for address in $targets; do
        printf '    server %s:28410;\n' "$address"
      done
      printf '}\nmap $host $gateway_backend { default http://gateway_targets; }\n'
    } > "$scratch/next"
  else
    printf 'map $host $gateway_backend { default ""; }\n' > "$scratch/next"
  fi
  if [ "$recheck" -eq 1 ] || ! cmp -s "$configuration" "$scratch/next"; then
    cp "$configuration" "$scratch/previous"
    mv "$scratch/next" "$configuration"
    if ! nginx -t -q || ! nginx -s reload; then
      mv "$scratch/previous" "$configuration"
      echo "Gateway readiness upstream reload failed" >&2
      exit 1
    fi
    recheck=0
  fi
  sleep 2
done
