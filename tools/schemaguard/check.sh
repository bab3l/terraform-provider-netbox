#!/usr/bin/env bash
# Compare the provider schema of the working tree with the last release.
#
#   tools/schemaguard/check.sh            # run the check
#   tools/schemaguard/check.sh baseline   # only print the release it compares with
#
# Needs go, terraform and an authenticated gh. The release's schema is kept in
# $SCHEMAGUARD_CACHE (default ~/.cache/schemaguard), so each release is
# downloaded once.
set -euo pipefail

cd "$(dirname "$0")/../.."
guard=tools/schemaguard
cache="${SCHEMAGUARD_CACHE:-$HOME/.cache/schemaguard}"
repo="${SCHEMAGUARD_REPO:-bab3l/terraform-provider-netbox}"

tags="$(gh release list --repo "$repo" --exclude-drafts --exclude-pre-releases --limit 500 --json tagName --jq '.[].tagName')"
baseline="$(python3 "$guard/schemaguard.py" baseline <<< "$tags")"
if [ "${1:-}" = baseline ]; then
  echo "$baseline"
  exit 0
fi
released="$cache/$baseline.json"

# Inside the repository because Go may run in a container that only sees it;
# build/ is ignored by git.
mkdir -p build
work="$(mktemp -d "$PWD/build/schemaguard.XXXXXX")"
trap 'rm -rf "$work"' EXIT

if [ ! -s "$released" ]; then
  echo "Downloading $baseline"
  archive="terraform-provider-netbox_${baseline#v}_$(uname -s | tr '[:upper:]' '[:lower:]')_$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/').zip"
  mkdir "$work/release"
  gh release download "$baseline" --repo "$repo" --dir "$work/release" --pattern "$archive" --pattern '*_SHA256SUMS'
  (cd "$work/release" && grep -F "  $archive" ./*_SHA256SUMS | sha256sum --check --strict -)
  python3 -m zipfile -e "$work/release/$archive" "$work/release"
  "$guard/dump_schema.sh" "$work/release/terraform-provider-netbox_$baseline" "$released"
fi

echo "Building the working tree"
go build -o "$work/terraform-provider-netbox" .
"$guard/dump_schema.sh" "$work/terraform-provider-netbox" "$work/current.json"

python3 "$guard/schemaguard.py" compare --baseline "$baseline" "$released" "$work/current.json"
