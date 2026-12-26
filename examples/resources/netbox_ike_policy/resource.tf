resource "netbox_ike_proposal" "test" {
  name                     = "Test IKE Proposal"
  authentication_method    = "preshared-keys"
  encryption_algorithm     = "aes-256-cbc"
  authentication_algorithm = "hmac-sha256"
  group                    = 14
}

resource "netbox_ike_policy" "test" {
  name      = "Test IKE Policy"
  version   = 2
  proposals = [netbox_ike_proposal.test.id]
}

import {
  to = netbox_ike_policy.test
  id = "123"
}
