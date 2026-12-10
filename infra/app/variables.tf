variable "state_bucket" {
  description = "S3 bucket holding the cluster stack's state (from infra/bootstrap)."
  type        = string
}

variable "cluster_state_key" {
  description = "State key of the cluster stack."
  type        = string
  default     = "cluster/dev/terraform.tfstate"
}

variable "state_region" {
  description = "Region of the state bucket."
  type        = string
  default     = "us-west-2"
}

variable "image_tag" {
  description = "Tag of the MES image in the cluster's ECR repository (make image-push prints it)."
  type        = string
}

variable "allowed_cidrs" {
  description = "Who can reach the load balancer. Default: anyone; writes still need the ingest token."
  type        = list(string)
  default     = ["0.0.0.0/0"]
}
