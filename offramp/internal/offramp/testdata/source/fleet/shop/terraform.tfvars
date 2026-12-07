project_id   = "acme-prod"
name         = "shop"
region       = "us-central1"
machine_type = "e2-standard-8"
node_count   = 3
readers      = ["group:shop-readers@acme.example"]
network_description = "The shop's network"
