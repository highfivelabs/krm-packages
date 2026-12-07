# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
#
# A small app module for the composer's source-evidence tests (BND-216):
# a network and subnetwork, a zonal cluster with one node pool, its node
# service account, and an optional assets bucket from a local child
# module. Every name is built from var.name by interpolation.

provider "google" {
  project = var.project_id
  region  = var.region
}

locals {
  # The zone is the region plus a letter.
  zone = "${var.region}-a"
}

resource "google_compute_network" "vpc" {
  name                    = var.name
  description             = var.network_description
  auto_create_subnetworks = false
  routing_mode            = "REGIONAL"
}

resource "google_compute_subnetwork" "nodes" {
  name          = "${var.name}-nodes"
  region        = var.region
  network       = google_compute_network.vpc.id
  ip_cidr_range = "10.20.0.0/24"

  secondary_ip_range {
    range_name    = "pods"
    ip_cidr_range = "10.21.0.0/20"
  }
}

resource "google_service_account" "nodes" {
  account_id   = "${var.name}-nodes"
  display_name = "Nodes of ${var.name}"
}

resource "google_container_cluster" "main" {
  name                     = var.name
  location                 = local.zone
  network                  = google_compute_network.vpc.id
  subnetwork               = google_compute_subnetwork.nodes.id
  remove_default_node_pool = true
  initial_node_count       = 1
  deletion_protection      = false

  ip_allocation_policy {
    cluster_secondary_range_name = "pods"
  }
}

resource "google_container_node_pool" "apps" {
  name       = "apps"
  cluster    = google_container_cluster.main.name
  location   = local.zone
  node_count = var.node_count

  node_config {
    machine_type    = var.machine_type
    service_account = google_service_account.nodes.email
    oauth_scopes    = ["https://www.googleapis.com/auth/cloud-platform"]
  }
}

module "assets" {
  source = "./modules/bucket"
  count  = var.create_bucket ? 1 : 0

  name          = "${var.project_id}-${var.name}-assets"
  location      = upper(var.region)
  storage_class = var.storage_class
  readers       = var.readers
}
