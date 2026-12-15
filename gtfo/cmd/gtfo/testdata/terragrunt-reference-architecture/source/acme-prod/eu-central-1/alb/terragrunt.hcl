terraform {
  source = "git::git@github.com:terraform-aws-modules/terraform-aws-alb.git?ref=v5.4.0"
}

dependencies {
  paths = ["../acm", "../vpc", "../alb-security-group"]
}

dependency "acm" {
  config_path = "../acm"
}

dependency "vpc" {
  config_path = "../vpc"
}

dependency "alb-security-group" {
  config_path = "../alb-security-group"
}

inputs = {
  vpc_id          = dependency.vpc.outputs.vpc_id
  subnets         = dependency.vpc.outputs.public_subnets
  security_groups = [dependency.alb-security-group.outputs.this_security_group_id]
  https_listeners = [{
    certificate_arn = dependency.acm.outputs.this_acm_certificate_arn
  }]
}
