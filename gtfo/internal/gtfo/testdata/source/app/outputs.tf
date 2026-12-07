# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0

output "cluster_name" {
  description = "The cluster's name."
  value       = google_container_cluster.main.name
}

output "network_id" {
  description = "The network's ID."
  value       = google_compute_network.vpc.id
}

output "bucket_url" {
  description = "The assets bucket's URL, when it is made."
  value       = var.create_bucket ? module.assets[0].url : null
}
