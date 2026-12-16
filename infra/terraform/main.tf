data "aws_caller_identity" "current" {}

# ECR: immutable SHA tags, scanned on push.
resource "aws_ecr_repository" "mes_demo" {
  name                 = var.ecr_repository_name
  image_tag_mutability = "IMMUTABLE"

  image_scanning_configuration {
    scan_on_push = true
  }
}

# GitHub Actions OIDC: CI gets short-lived credentials, no stored AWS keys.
resource "aws_iam_openid_connect_provider" "github" {
  count = var.create_github_oidc_provider ? 1 : 0

  url            = "https://token.actions.githubusercontent.com"
  client_id_list = ["sts.amazonaws.com"]
}

locals {
  github_oidc_provider_arn = var.create_github_oidc_provider ? aws_iam_openid_connect_provider.github[0].arn : "arn:aws:iam::${data.aws_caller_identity.current.account_id}:oidc-provider/token.actions.githubusercontent.com"
}

data "aws_iam_policy_document" "ci_trust" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]

    principals {
      type        = "Federated"
      identifiers = [local.github_oidc_provider_arn]
    }

    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:aud"
      values   = ["sts.amazonaws.com"]
    }

    condition {
      test     = "StringLike"
      variable = "token.actions.githubusercontent.com:sub"
      values   = ["repo:${var.github_repo}:*"]
    }
  }
}

resource "aws_iam_role" "ci" {
  name               = var.ci_role_name
  assume_role_policy = data.aws_iam_policy_document.ci_trust.json
}

# Push to this one repository, plus describe-images so the prod promotion can
# check that a tag exists and read its digest. Nothing else.
data "aws_iam_policy_document" "ci_ecr" {
  statement {
    sid       = "EcrLogin"
    actions   = ["ecr:GetAuthorizationToken"]
    resources = ["*"]
  }

  statement {
    sid = "EcrPushAndDescribe"
    actions = [
      "ecr:BatchCheckLayerAvailability",
      "ecr:CompleteLayerUpload",
      "ecr:DescribeImages",
      "ecr:InitiateLayerUpload",
      "ecr:PutImage",
      "ecr:UploadLayerPart",
    ]
    resources = [aws_ecr_repository.mes_demo.arn]
  }
}

resource "aws_iam_role_policy" "ci_ecr" {
  name   = "ecr-push-mes-demo"
  role   = aws_iam_role.ci.id
  policy = data.aws_iam_policy_document.ci_ecr.json
}

# Existing EKS cluster and node group (not created here).
data "aws_eks_cluster" "this" {
  name = var.eks_cluster_name
}

data "aws_eks_node_group" "this" {
  cluster_name    = data.aws_eks_cluster.this.name
  node_group_name = var.eks_node_group_name
}

locals {
  node_role_arn_parts = split("/", data.aws_eks_node_group.this.node_role_arn)
  node_role_name      = element(local.node_role_arn_parts, length(local.node_role_arn_parts) - 1)
}

# Lets the nodes pull the image from ECR without image pull secrets.
resource "aws_iam_role_policy_attachment" "nodes_ecr_read" {
  count = var.attach_ecr_read_only_to_node_role ? 1 : 0

  role       = local.node_role_name
  policy_arn = "arn:aws:iam::aws:policy/AmazonEC2ContainerRegistryReadOnly"
}
