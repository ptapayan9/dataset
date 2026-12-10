# Infrastructure

Terraform that runs the MES service on AWS with a public URL, so the mock PLC on your laptop can
send to it.

```
infra/
├── bootstrap/   # one-time: S3 bucket for Terraform state (local state)
├── cluster/     # VPC + EKS (Auto Mode) + ECR + Postgres (RDS)
└── app/         # the service on the cluster, behind an internet-facing load balancer
```

```
laptop: plcsim ──HTTP + bearer token──▶ ALB ──▶ mes pod (EKS) ──▶ Postgres (RDS, private)
browser ─────────────────────────────▶ ALB ──▶ the page and read API (public)
```

The page and every read are public. Writes (PLC events, master data, benchmark runs) need the
ingest token, so nobody else can post data. The URL is plain HTTP on the load balancer's
hostname: fine for a demo, but add a domain and an ACM certificate before sending real data.

Running everything costs roughly $4–5 a day (EKS control plane, NAT gateway, load balancer,
a small RDS instance and the node). Step 6 tears it all down.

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

## 4. Push the image

```sh
make image-push            # from the repo root; prints image_tag = "<tag>"
```

## 5. Deploy the service

```sh
cd infra/app
cp backend.hcl.example backend.hcl            # same bucket, key app/dev/terraform.tfstate
cp terraform.tfvars.example terraform.tfvars  # state_bucket and image_tag from step 4
terraform init -backend-config=backend.hcl
terraform apply
terraform output url                          # the page; the load balancer takes ~2 minutes
```

Point the mock PLC on your laptop at it:

```sh
export MES_INGEST_TOKEN=$(terraform -chdir=infra/app output -raw ingest_token)
URL=$(terraform -chdir=infra/app output -raw url)
go run ./cmd/plcsim master -url $URL
go run ./cmd/plcsim replay -url $URL -file data/plc_events_v2.jsonl
```

`plcsim` reads `MES_INGEST_TOKEN` itself (or pass `-token`). Without it, writes get
`401 MES-REQ-006`.

To ship a new version, run `make image-push` again, then `terraform apply -var image_tag=<tag>`.

## 6. Tear down

```sh
terraform -chdir=infra/app destroy        # first, so the load balancer is removed
terraform -chdir=infra/cluster destroy
```

## Why the app has its own node pool

This cluster's control plane uses the intra subnets, which have no internet route. Auto Mode's
built-in node pools launch nodes in the cluster's subnets, so a pod there cannot pull its image
from ECR. `infra/app` adds a `NodeClass` and `NodePool` named `mes` that launch nodes in the
private subnets (internet through the NAT gateway), and the service is pinned to that pool.

## What Auto Mode gives you

Nodes are provisioned on demand, so you don't manage node groups. `Service type=LoadBalancer` and
`Ingress` work through the built-in AWS load balancer integration (use `ingressClassName` backed by
`eks.amazonaws.com/alb`). PVCs work with a StorageClass whose provisioner is
`ebs.csi.eks.amazonaws.com`. CoreDNS, kube-proxy and the VPC CNI are managed by AWS.

## Environments

Use one state key per environment, for example `cluster/prod/terraform.tfstate` in a separate
`backend.hcl`, with its own tfvars. For prod, set `single_nat_gateway = false`.
