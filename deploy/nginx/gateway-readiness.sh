#!/bin/sh
# Run within Edge. Only discovered ingress addresses can enter the upstream.
set -eu

configuration=/etc/nginx/gateway-upstream.conf
scratch=$(mktemp -d /etc/nginx/.gateway-readiness.XXXXXX)
trap 'rm -r "$scratch"' EXIT
trap 'exit 0' INT TERM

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
  set -- "$scratch"/ready.*
  if [ -f "$1" ]; then
    {
      printf 'upstream ready_gateways {\n'
      for result do
        printf '    server %s:28410;\n' "${result##*/ready.}"
      done
      printf '}\nmap $host $gateway_backend { default http://ready_gateways; }\n'
    } > "$scratch/next"
    rm "$@"
  else
    # A DNS-selected Gateway can still report the current dependency failure.
    printf 'map $host $gateway_backend { default http://gateway:28410; }\n' > "$scratch/next"
  fi
  if ! cmp -s "$configuration" "$scratch/next"; then
    cp "$configuration" "$scratch/previous"
    mv "$scratch/next" "$configuration"
    if ! nginx -t -q || ! nginx -s reload; then
      mv "$scratch/previous" "$configuration"
      echo "Gateway readiness upstream reload failed" >&2
    fi
  fi
  sleep 2
done
