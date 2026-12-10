output "url" {
  description = "The service's public URL: the page, the API and the PLC ingest endpoint."
  value       = "http://${kubernetes_ingress_v1.mes.status[0].load_balancer[0].ingress[0].hostname}"
}

output "ingest_token" {
  description = "Bearer token for writes: export MES_INGEST_TOKEN=$(terraform output -raw ingest_token)"
  value       = random_password.ingest_token.result
  sensitive   = true
}
