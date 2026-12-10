output "cluster_name" {
  value = module.eks.cluster_name
}

output "cluster_endpoint" {
  value = module.eks.cluster_endpoint
}

output "vpc_id" {
  value = module.vpc.vpc_id
}

output "private_subnet_ids" {
  value = module.vpc.private_subnets
}

output "ecr_repository_url" {
  value = aws_ecr_repository.app.repository_url
}

output "configure_kubectl" {
  description = "Run this to point kubectl at the cluster."
  value       = "aws eks update-kubeconfig --region ${var.region} --name ${module.eks.cluster_name}"
}

output "region" {
  value = var.region
}

output "database_url" {
  description = "Connection URL for the MES service (read by infra/app)."
  value       = "postgres://${aws_db_instance.mes.username}:${random_password.db.result}@${aws_db_instance.mes.endpoint}/${aws_db_instance.mes.db_name}?sslmode=require"
  sensitive   = true
}
