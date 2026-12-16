variable "aws_region" {
  description = "AWS region. Placeholder value."
  type        = string
  default     = "us-west-2"
}

variable "github_repo" {
  description = "GitHub repository (owner/name) allowed to assume the CI role."
  type        = string
  default     = "ptapayan9/dataset"
}

variable "ecr_repository_name" {
  description = "ECR repository that holds the MES demo image."
  type        = string
  default     = "mes-demo"
}

variable "ci_role_name" {
  description = "Name of the IAM role GitHub Actions assumes through OIDC."
  type        = string
  default     = "github-actions-ecr-push"
}

variable "create_github_oidc_provider" {
  description = "Create the GitHub OIDC provider. Set to false if the account already has one (only one is allowed per account)."
  type        = bool
  default     = true
}

variable "eks_cluster_name" {
  description = "Existing EKS cluster that runs the staging and production workloads. Placeholder value."
  type        = string
  default     = "mes-staging"
}

variable "eks_node_group_name" {
  description = "Existing EKS managed node group whose IAM role must be able to pull from ECR. Placeholder value."
  type        = string
  default     = "mes-staging-default"
}

variable "attach_ecr_read_only_to_node_role" {
  description = "Attach AmazonEC2ContainerRegistryReadOnly to the node role so nodes can pull images."
  type        = bool
  default     = true
}
