# NetBox doesn't store which prefix or IP range an address was allocated from.
# Import with "prefix_id:<prefix ID>:<IP address ID>" or
# "ip_range_id:<IP range ID>:<IP address ID>" to set it
terraform import netbox_available_ip_address.web prefix_id:12:345

# With only the ID of the IP address, the next apply adds the prefix or the IP
# range from the configuration to the state. It doesn't allocate a new address
terraform import netbox_available_ip_address.web 345

# The ID in an identity has the same formats:
#   import {
#     to       = netbox_available_ip_address.web
#     identity = { id = "prefix_id:12:345" }
#   }
