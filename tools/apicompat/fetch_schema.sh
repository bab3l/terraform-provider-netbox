#!/usr/bin/env bash
#
# Start a throwaway NetBox of the given release with the repository's
# docker-compose.yml, save its OpenAPI schema as JSON, and remove the stack
# (including its volumes) again.
#
# Usage: tools/apicompat/fetch_schema.sh <netbox-image-tag> <output.json>
#   e.g. tools/apicompat/fetch_schema.sh v4.7.7 schemas/4.7.7.json
#
# NETBOX_PORT picks the host port (default 0: any free port), so this never
# collides with a NetBox already running on 8000.

set -euo pipefail

if [ $# -ne 2 ]; then
    echo "usage: $0 <netbox-image-tag> <output.json>" >&2
    exit 2
fi
tag="$1"
out="$2"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
project="apicompat-$(echo "$tag" | tr -c 'a-zA-Z0-9\n' '-' | tr 'A-Z' 'a-z')"
token="0123456789abcdef0123456789abcdef01234567"   # throwaway test instance token, not a secret

export NETBOX_VERSION="$tag"
export NETBOX_PORT="${NETBOX_PORT:-0}"
compose=(docker compose -f "$root/docker-compose.yml" -p "$project")

trap '"${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true' EXIT

echo "Starting NetBox $tag (project $project) ..."
"${compose[@]}" up -d --wait --wait-timeout 900 netbox

mkdir -p "$(dirname "$out")"
"${compose[@]}" exec -T netbox curl -sf -H "Authorization: Token $token" \
    "http://localhost:8080/api/schema/?format=json" > "$out.tmp"
mv "$out.tmp" "$out"
echo "Saved the NetBox $tag schema to $out"
