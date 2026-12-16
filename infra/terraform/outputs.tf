output "ecr_repository_url" {
  description = "Image repository URL used by CI and the Argo CD manifests."
  value       = aws_ecr_repository.mes_demo.repository_url
}

output "ci_role_arn" {
  description = "Set this as the AWS_ROLE_ARN repository variable in GitHub."
  value       = aws_iam_role.ci.arn
}

output "node_role_name" {
  description = "IAM role of the EKS node group that now has ECR pull access."
  value       = local.node_role_name
}

output "eks_cluster_endpoint" {
  description = "Endpoint of the existing cluster Argo CD deploys to."
  value       = data.aws_eks_cluster.this.endpoint
}
