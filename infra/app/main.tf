# The MES service on the EKS cluster: one Deployment behind an internet-facing
# ALB (EKS Auto Mode's built-in load balancing). The page and reads are public;
# writes (PLC events, master data, benchmark runs) need the ingest token.

data "terraform_remote_state" "cluster" {
  backend = "s3"
  config = {
    bucket = var.state_bucket
    key    = var.cluster_state_key
    region = var.state_region
  }
}

locals {
  cluster = data.terraform_remote_state.cluster.outputs
  name    = "mes"
  labels  = { "app.kubernetes.io/name" = local.name }
}

resource "random_password" "ingest_token" {
  length  = 40
  special = false
}

resource "kubernetes_namespace_v1" "mes" {
  metadata {
    name = local.name
  }
}

resource "kubernetes_secret_v1" "mes" {
  metadata {
    name      = local.name
    namespace = kubernetes_namespace_v1.mes.metadata[0].name
  }
  data = {
    MES_DATABASE_URL = local.cluster.database_url
    MES_INGEST_TOKEN = random_password.ingest_token.result
  }
}

resource "kubernetes_deployment_v1" "mes" {
  metadata {
    name      = local.name
    namespace = kubernetes_namespace_v1.mes.metadata[0].name
    labels    = local.labels
  }

  spec {
    # One replica: migrations run at startup without a lock, and a rolling
    # update only starts the new pod's migration after the old one finished.
    replicas = 1
    selector {
      match_labels = local.labels
    }

    template {
      metadata {
        labels = local.labels
      }
      spec {
        node_selector = { "kubernetes.io/arch" = "amd64" }

        container {
          name  = local.name
          image = "${local.cluster.ecr_repository_url}:${var.image_tag}"

          port {
            container_port = 8080
          }
          env_from {
            secret_ref {
              name = kubernetes_secret_v1.mes.metadata[0].name
            }
          }

          resources {
            requests = { cpu = "250m", memory = "256Mi" }
            limits   = { memory = "512Mi" }
          }

          readiness_probe {
            http_get {
              path = "/readyz"
              port = 8080
            }
            period_seconds = 5
          }
          liveness_probe {
            http_get {
              path = "/healthz"
              port = 8080
            }
            initial_delay_seconds = 10
            period_seconds        = 10
          }
        }
      }
    }
  }
}

resource "kubernetes_service_v1" "mes" {
  metadata {
    name      = local.name
    namespace = kubernetes_namespace_v1.mes.metadata[0].name
  }
  spec {
    selector = local.labels
    port {
      port        = 80
      target_port = 8080
    }
  }
}

# Auto Mode's ALB controller: an IngressClass plus its parameters.
resource "kubernetes_manifest" "alb_params" {
  manifest = {
    apiVersion = "eks.amazonaws.com/v1"
    kind       = "IngressClassParams"
    metadata   = { name = "alb" }
    spec       = { scheme = "internet-facing" }
  }
}

resource "kubernetes_ingress_class_v1" "alb" {
  metadata {
    name = "alb"
  }
  spec {
    controller = "eks.amazonaws.com/alb"
    parameters {
      api_group = "eks.amazonaws.com"
      kind      = "IngressClassParams"
      name      = kubernetes_manifest.alb_params.manifest.metadata.name
    }
  }
}

resource "kubernetes_ingress_v1" "mes" {
  metadata {
    name      = local.name
    namespace = kubernetes_namespace_v1.mes.metadata[0].name
    annotations = {
      "alb.ingress.kubernetes.io/target-type"      = "ip"
      "alb.ingress.kubernetes.io/healthcheck-path" = "/readyz"
      "alb.ingress.kubernetes.io/inbound-cidrs"    = join(",", var.allowed_cidrs)
    }
  }
  spec {
    ingress_class_name = kubernetes_ingress_class_v1.alb.metadata[0].name
    default_backend {
      service {
        name = kubernetes_service_v1.mes.metadata[0].name
        port {
          number = 80
        }
      }
    }
  }
  wait_for_load_balancer = true
}
