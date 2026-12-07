# Drift

`legacy/terraform.tfstate` is `../fleet/cart/terraform.tfstate` with one
change made by hand: the subnetwork's `ip_cidr_range` is `10.30.0.0/24`,
where the module's source hardcodes `10.20.0.0/24`. It stands for a
change made outside Terraform: a field that varies across the fleet
while no variable declares it.
