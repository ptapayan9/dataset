# Infrastructure

Terraform for the app's AWS base: a VPC, an EKS cluster in Auto Mode, and an ECR repository.

```
infra/
├── bootstrap/   # one-time: S3 bucket for Terraform state (local state)
└── cluster/     # VPC + EKS (Auto Mode) + ECR (remote state in S3)
```

## Prerequisites

Terraform >= 1.10, AWS CLI with credentials for the target account, and kubectl.

## 1. Bootstrap the state bucket (once per account)

```sh
cd infra/bootstrap
terraform init
terraform apply -var state_bucket_name=<unique-bucket-name>
```

## 2. Create the cluster

```sh
cd infra/cluster
cp backend.hcl.example backend.hcl            # set bucket, key, region
cp terraform.tfvars.example terraform.tfvars  # set name, env, your IP
terraform init -backend-config=backend.hcl
terraform plan -out tfplan
terraform apply tfplan
```

The first apply takes about 15 minutes.

## 3. Connect

```sh
$(terraform output -raw configure_kubectl)
kubectl get nodes   # empty until a workload is scheduled; Auto Mode adds nodes on demand
```

## What Auto Mode gives you

Nodes are provisioned on demand, so you don't manage node groups. `Service type=LoadBalancer` and
`Ingress` work through the built-in AWS load balancer integration (use `ingressClassName` backed by
`eks.amazonaws.com/alb`). PVCs work with a StorageClass whose provisioner is
`ebs.csi.eks.amazonaws.com`. CoreDNS, kube-proxy and the VPC CNI are managed by AWS.

## Environments

Use one state key per environment, for example `cluster/prod/terraform.tfstate` in a separate
`backend.hcl`, with its own tfvars. For prod, set `single_nat_gateway = false`.
