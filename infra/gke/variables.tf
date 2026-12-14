variable "project_id" {
  description = "ID of the existing Google Cloud project for FraudPulseAI."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{4,28}[a-z0-9]$", var.project_id))
    error_message = "Use the 6 to 30 character Google Cloud project ID."
  }
}

variable "region" {
  description = "Google Cloud region for the cluster and image repository."
  type        = string
  default     = "europe-southwest1"
}
