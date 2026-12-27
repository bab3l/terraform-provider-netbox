# NetBox doesn't store which prefix a prefix was allocated from.
# Import with "parent_prefix_id:<parent prefix ID>:<prefix ID>" to set it
terraform import netbox_available_prefix.office parent_prefix_id:12:345

# With only the ID of the prefix, the next apply adds the parent from the
# configuration to the state. It doesn't allocate a new prefix
terraform import netbox_available_prefix.office 345

# The ID in an identity has the same formats:
#   import {
#     to       = netbox_available_prefix.office
#     identity = { id = "parent_prefix_id:12:345" }
#   }
