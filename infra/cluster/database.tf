# Postgres for the MES service: a small managed instance in the private subnets,
# reachable only from inside the VPC (the cluster's pods).

resource "random_password" "db" {
  length  = 32
  special = false # goes into a connection URL
}

resource "aws_db_subnet_group" "mes" {
  name       = local.cluster_name
  subnet_ids = module.vpc.private_subnets
}

resource "aws_security_group" "db" {
  name        = "${local.cluster_name}-db"
  description = "Postgres, from inside the VPC only"
  vpc_id      = module.vpc.vpc_id

  ingress {
    description = "Postgres from the VPC"
    from_port   = 5432
    to_port     = 5432
    protocol    = "tcp"
    cidr_blocks = [var.vpc_cidr]
  }
}

resource "aws_db_instance" "mes" {
  identifier     = local.cluster_name
  engine         = "postgres"
  engine_version = var.db_engine_version
  instance_class = var.db_instance_class

  allocated_storage = var.db_allocated_storage_gb
  storage_type      = "gp3"
  storage_encrypted = true

  db_name  = "mes"
  username = "mes"
  password = random_password.db.result

  db_subnet_group_name   = aws_db_subnet_group.mes.name
  vpc_security_group_ids = [aws_security_group.db.id]
  publicly_accessible    = false
  multi_az               = var.db_multi_az

  backup_retention_period   = 7
  deletion_protection       = var.db_deletion_protection
  skip_final_snapshot       = !var.db_deletion_protection
  final_snapshot_identifier = var.db_deletion_protection ? "${local.cluster_name}-final" : null
  apply_immediately         = true
}
