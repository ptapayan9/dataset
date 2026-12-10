variable "region" {
  description = "AWS region to deploy into."
  type        = string
  default     = "us-west-2"
}

variable "name" {
  description = "Application name; used as the prefix for all resources."
  type        = string
}

variable "environment" {
  description = "Environment name, e.g. dev, staging, prod."
  type        = string
}

variable "vpc_cidr" {
  description = "CIDR block for the VPC."
  type        = string
  default     = "10.0.0.0/16"
}

variable "kubernetes_version" {
  description = "EKS Kubernetes version."
  type        = string
  default     = "1.34"
}

variable "cluster_endpoint_public_access_cidrs" {
  description = "CIDRs allowed to reach the public Kubernetes API endpoint (e.g. your office/VPN IP as x.x.x.x/32)."
  type        = list(string)
}

variable "single_nat_gateway" {
  description = "Use one shared NAT gateway (cheaper) instead of one per AZ (highly available). Set false for prod."
  type        = bool
  default     = true
}

variable "db_engine_version" {
  description = "Postgres major version for RDS (matches docker-compose)."
  type        = string
  default     = "16"
}

variable "db_instance_class" {
  description = "RDS instance size. db.t4g.micro is enough for a demo; size up for real traffic."
  type        = string
  default     = "db.t4g.micro"
}

variable "db_allocated_storage_gb" {
  description = "RDS storage in GiB."
  type        = number
  default     = 20
}

variable "db_multi_az" {
  description = "Standby in a second AZ. Set true for prod."
  type        = bool
  default     = false
}

variable "db_deletion_protection" {
  description = "Block deleting the database and take a final snapshot on destroy. Set true for prod."
  type        = bool
  default     = false
}
