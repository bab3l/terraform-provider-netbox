#!/usr/bin/env bash
# Write a provider binary's schema as JSON (`terraform providers schema -json`).
#
#   tools/schemaguard/dump_schema.sh <provider-binary> <output.json>
#
# The binary is used through dev_overrides, so nothing is downloaded and no
# NetBox is needed.
set -euo pipefail

if [ $# -ne 2 ]; then
  echo "usage: $0 <provider-binary> <output.json>" >&2
  exit 2
fi
binary="$(realpath "$1")"
output="$(realpath -m "$2")"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir "$work/bin" "$work/config"
cp "$binary" "$work/bin/terraform-provider-netbox"
chmod +x "$work/bin/terraform-provider-netbox"

cat > "$work/terraformrc" <<EOF
provider_installation {
  dev_overrides {
    "bab3l/netbox" = "$work/bin"
  }
  direct {}
}
EOF
cat > "$work/config/main.tf" <<'EOF'
terraform {
  required_providers {
    netbox = {
      source = "bab3l/netbox"
    }
  }
}
EOF

mkdir -p "$(dirname "$output")"
# Written to a temporary file first, so a failure never leaves a partial schema.
TF_CLI_CONFIG_FILE="$work/terraformrc" terraform -chdir="$work/config" providers schema -json > "$work/schema.json"
mv "$work/schema.json" "$output"
