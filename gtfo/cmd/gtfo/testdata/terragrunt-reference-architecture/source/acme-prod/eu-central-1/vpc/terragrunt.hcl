terraform {
  source = "git::git@github.com:terraform-aws-modules/terraform-aws-vpc.git?ref=v2.18.0"
}

dependencies {
  paths = ["../aws-data"]
}

dependency "aws-data" {
  config_path = "../aws-data"
}

inputs = {
  azs = [for v in dependency.aws-data.outputs.available_aws_availability_zones_names : v]
}
