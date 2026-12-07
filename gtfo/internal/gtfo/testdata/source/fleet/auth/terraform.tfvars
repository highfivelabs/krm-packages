project_id   = "acme-prod"
name         = "auth"
region       = "us-east1"
machine_type = "n2-standard-4"
node_count   = 1
readers      = ["group:auth-readers@acme.example", "user:ana@acme.example"]
network_description = "auth"
