terraform { source = "git::git@github.com:gruntwork-io/terragrunt-infrastructure-modules-example.git//modules/asg-alb-service?ref=v0.8.0" }
dependency "mysql" { config_path = "../mysql" }
inputs = { db_endpoint = dependency.mysql.outputs.endpoint }
