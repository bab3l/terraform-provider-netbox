# Example for the plural/query prefixes data source.
#
# Notes:
# - Multiple `filter` blocks are ANDed together.
# - Multiple values inside one filter block are ORed together.
# - The datasource returns `ids`, `cidrs`, and `prefixes` (list of `{id,prefix,scope_type,scope_id}` objects).

resource "netbox_prefix" "example" {
  prefix = "10.10.0.0/24"
  status = "active"
}

data "netbox_prefixes" "by_prefix" {
  filter {
    name   = "prefix"
    values = [netbox_prefix.example.prefix]
  }
}

# Prefixes scoped to one site
data "netbox_prefixes" "by_scope" {
  filter {
    name   = "scope_type"
    values = ["dcim.site"]
  }
  filter {
    name   = "scope_id"
    values = ["1"]
  }
}

output "prefix_ids" {
  value = data.netbox_prefixes.by_prefix.ids
}

output "prefix_cidrs" {
  value = data.netbox_prefixes.by_prefix.cidrs
}

output "prefix_objects" {
  value = data.netbox_prefixes.by_prefix.prefixes
}
