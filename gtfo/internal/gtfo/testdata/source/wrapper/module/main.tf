# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
#
# A wrapper around a registry module, which the source reader does not
# fetch: what it makes is evidence from the states alone.

variable "project_id" {
  type = string
}

variable "name" {
  type = string
}

module "bucket" {
  source  = "terraform-google-modules/cloud-storage/google//modules/simple_bucket"
  version = "11.0.0"

  project_id = var.project_id
  name       = "${var.name}-data"
  location   = "US"
}
