# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0

variable "project_id" {
  type        = string
  description = "The project every resource lives in."
}

variable "name" {
  type        = string
  description = "The app's short name; every resource is named from it."

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{2,11}$", var.name))
    error_message = "name is 3 to 12 lowercase letters, digits or dashes, starting with a letter."
  }
}

variable "region" {
  type        = string
  default     = "us-central1"
  description = "The region of the subnetwork and the cluster."
}

variable "machine_type" {
  type        = string
  default     = "e2-standard-4"
  description = "The node pool's machine type."

  validation {
    condition     = contains(["e2-standard-4", "e2-standard-8", "n2-standard-4"], var.machine_type)
    error_message = "machine_type is one of e2-standard-4, e2-standard-8, n2-standard-4."
  }
}

variable "node_count" {
  type        = number
  default     = 1
  description = "Nodes in the node pool."
}

variable "storage_class" {
  type        = string
  default     = "STANDARD"
  description = "The assets bucket's storage class."
}

variable "create_bucket" {
  type        = bool
  default     = true
  description = "Make the assets bucket."
}

variable "readers" {
  type        = list(string)
  default     = []
  description = "Members granted read on the assets bucket."
}

variable "network_description" {
  type        = string
  default     = "Managed by Terraform."
  description = "The network's description."
}
