#!/bin/sh
set -eu
source="${1:?pass the path or URL of Kandu's openapi.json}"
out="$(dirname "$0")/../internal/cli/testdata/endpoints.json"
case "$source" in
  http://* | https://*) curl -fsSL "$source" ;;
  *) cat "$source" ;;
esac | jq -S '.paths | map_values([keys[] | select(. != "parameters")])' > "$out"
echo "Wrote $(jq 'length' "$out") paths to $out"
