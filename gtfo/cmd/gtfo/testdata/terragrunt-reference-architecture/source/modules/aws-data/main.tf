data "aws_availability_zones" "available" {}

output "available_aws_availability_zones_names" {
  value = data.aws_availability_zones.available.names
}
