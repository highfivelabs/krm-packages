# Module source fixtures (BND-216)

`app/` is a small module (a network, subnetwork, zonal cluster and node
pool, its node service account, and an optional bucket from a local
child module) read as evidence beside its states.

`fleet/<instance>/terraform.tfstate` are synthetic states, made by
`offramp synth` (Terraform 1.5.4 planning `app/` offline) from each
instance's `terraform.tfvars`, with `app/modules` copied into the work
directory so the local child module resolves:

    offramp synth --root ../../app --tfvars terraform.tfvars --terraform terraform \
      --project acme-prod --work <scratch with app/modules copied in> --out terraform.tfstate

They are what Terraform itself makes of the source, so they check the
in-process evaluation too (`TestEvaluateMatchesTerraform`). auth's and
cart's `network_description` equal their `name` on purpose: with only
those two, the states alone cannot tell that from a pattern.

`google-provider-schema.json` is `terraform providers schema -json` for
hashicorp/google 8.12.0, cut to the seven resource types the module uses.

`drift/` is one of them changed by hand (its README says how).
`wrapper/` wraps a registry module the reader does not fetch; its two
states are written by hand.
