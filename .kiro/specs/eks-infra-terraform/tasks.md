# Implementation Plan: EKS Infrastructure Terraform

## Overview

This plan implements the Terraform module for provisioning AWS EKS infrastructure to host the QUACK scheduler system. Files are created in dependency order: provider/backend first, then VPC networking, IAM roles, security groups, EKS cluster, node groups with sched_ext support, and finally outputs. Each task produces a complete, valid Terraform file in the `infra/` directory.

## Tasks

- [x] 1. Create provider configuration and variables
  - [x] 1.1 Create `infra/main.tf` with Terraform version constraint (>= 1.7.0), AWS provider (~> 5.50), S3 backend configuration with DynamoDB locking, and default tags block using variables
    - Pin provider and Terraform versions
    - Configure S3 backend with bucket, key, region, dynamodb_table, and encrypt settings
    - Set up default_tags with Project, Environment, and ManagedBy=terraform
    - _Requirements: 1.4, 1.5, 10.1_

  - [x] 1.2 Create `infra/variables.tf` with all input variables including aws_region, project_name, environment, cluster_name, cluster_version, vpc_cidr, node_instance_types, node scaling params, node_disk_size, and benchmark_cidr
    - Each variable must have a description, type, and default value where specified in the design
    - Include validation blocks where appropriate (e.g., CIDR format, version format)
    - _Requirements: 1.2, 2.1, 4.1, 5.1, 5.2, 5.6, 6.4, 10.3_

  - [x] 1.3 Create `infra/terraform.tfvars.example` documenting all required variable values without exposing secrets
    - Include commented descriptions for each variable
    - Provide sensible example values matching the design defaults
    - _Requirements: 1.3_

- [x] 2. Implement VPC networking
  - [x] 2.1 Create `infra/vpc.tf` with VPC resource (configurable CIDR), 2 public subnets (10.0.1.0/24, 10.0.2.0/24) and 2 private subnets (10.0.10.0/24, 10.0.20.0/24) across 2 AZs
    - Tag public subnets with `kubernetes.io/role/elb = 1`
    - Tag private subnets with `kubernetes.io/role/internal-elb = 1`
    - Tag all subnets with `kubernetes.io/cluster/${cluster_name} = shared`
    - Add Component tag "networking" to all resources
    - _Requirements: 2.1, 2.2, 2.5, 10.2_

  - [x] 2.2 Add Internet Gateway, NAT Gateway (with EIP), and route tables to `infra/vpc.tf`
    - Create IGW attached to VPC
    - Create EIP and NAT Gateway in public-a subnet
    - Create public route table with 0.0.0.0/0 → IGW route
    - Create private route table with 0.0.0.0/0 → NAT Gateway route
    - Associate subnets with appropriate route tables
    - _Requirements: 2.3, 2.4, 2.6_

- [x] 3. Implement IAM roles and policies
  - [x] 3.1 Create `infra/iam.tf` with EKS cluster IAM role (trust eks.amazonaws.com) and attach AmazonEKSClusterPolicy
    - Define assume role policy document for EKS service
    - Create role and policy attachment
    - Add Component tag "security"
    - _Requirements: 3.1, 3.5, 10.2_

  - [x] 3.2 Add Node Group IAM role to `infra/iam.tf` with AmazonEKSWorkerNodePolicy, AmazonEKS_CNI_Policy, and AmazonEC2ContainerRegistryReadOnly attached
    - Define assume role policy document for EC2 service
    - Create role and all three policy attachments
    - _Requirements: 3.2, 3.5_

  - [x] 3.3 Add OIDC provider and QUACK service account IAM role to `infra/iam.tf`
    - Create IAM OIDC provider from EKS cluster OIDC issuer URL
    - Create QUACK service account role with trust policy restricted to `system:serviceaccount:default:quack-sa`
    - Attach minimal custom policy for QUACK service needs
    - _Requirements: 3.3, 3.4, 3.5_

- [x] 4. Implement security groups
  - [x] 4.1 Create `infra/security_groups.tf` with EKS control plane security group (inbound 443 from worker nodes) and worker node security group (inbound 1025-65535 from control plane, all inter-node traffic, NodePort 30000-32767 from benchmark_cidr)
    - Create control plane SG with inbound HTTPS from worker node SG
    - Create worker node SG with inbound from control plane on 1025-65535
    - Add self-referencing rule for inter-node communication
    - Add NodePort rule for benchmark access (30000-32767 from var.benchmark_cidr)
    - Add outbound all traffic rule for worker nodes
    - Add control plane outbound to worker nodes on 1025-65535
    - Add Component tag "security"
    - _Requirements: 6.1, 6.2, 6.3, 6.4, 6.5, 7.3, 10.2_

- [x] 5. Checkpoint - Validate foundation resources
  - Ensure `terraform fmt -check` and `terraform validate` pass for all files created so far. Ask the user if questions arise.

- [x] 6. Implement EKS cluster
  - [x] 6.1 Create `infra/eks.tf` with EKS cluster resource configured for Kubernetes 1.29, private subnet placement, public+private API endpoint access, and cluster logging enabled for all components
    - Reference cluster IAM role and private subnet IDs
    - Enable logging for api, audit, authenticator, controllerManager, scheduler
    - Set configurable timeouts for creation
    - Add Component tag "compute"
    - _Requirements: 4.1, 4.2, 4.3, 4.4, 10.2_

  - [x] 6.2 Add EKS add-ons (vpc-cni, coredns, kube-proxy) to `infra/eks.tf`
    - Create aws_eks_addon resources for each add-on
    - Set dependency on cluster creation
    - _Requirements: 4.5_

- [x] 7. Implement node groups with sched_ext support
  - [x] 7.1 Create `infra/node_groups.tf` with launch template containing user data for sched_ext kernel module loading, BPF filesystem mounting, and bpftool installation
    - Write cloud-init user data script that loads sched_ext module, mounts /sys/fs/bpf, installs bpftool
    - Configure 50 GiB gp3 root volume in launch template
    - Use AL2023_x86_64_STANDARD AMI type
    - _Requirements: 9.1, 9.2, 9.4, 5.6_

  - [x] 7.2 Add managed node group resource to `infra/node_groups.tf` with scaling config (min 2, desired 3, max 5), m5.xlarge instance type, node labels (scheduler-capable=true), and taint (scheduler=sched-ext:NoSchedule)
    - Reference launch template from 7.1
    - Configure scaling parameters from variables
    - Set node labels and taints for scheduler workload isolation
    - Place nodes in private subnets
    - Add Component tag "compute"
    - _Requirements: 5.1, 5.2, 5.3, 5.4, 5.5, 9.5, 7.1, 7.4, 10.2_

- [x] 8. Implement outputs
  - [x] 8.1 Create `infra/outputs.tf` with all output values: cluster_name, cluster_endpoint, cluster_ca_data, vpc_id, public_subnet_ids, private_subnet_ids, node_group_role_arn, cluster_security_group_id, node_security_group_id, and kubeconfig_command
    - Output the ready-to-use `aws eks update-kubeconfig` command string
    - Include descriptions for all outputs
    - _Requirements: 8.1, 8.2, 8.3, 8.4, 8.5, 7.2_

- [x] 9. Final checkpoint - Full validation
  - Run `terraform fmt -check`, `terraform validate`, and review that all requirements are covered. Ensure all files are syntactically correct and internally consistent. Ask the user if questions arise.

## Notes

- No property-based tests are included as the design explicitly identifies this as IaC where PBT does not apply
- Validation is performed via `terraform fmt`, `terraform validate`, and plan-based checks
- Tasks are ordered by dependency: VPC → IAM → Security Groups → EKS → Node Groups → Outputs
- Each task references specific requirements for traceability
- Checkpoints ensure incremental validation of the Terraform configuration
- The `infra/` directory will be created as part of the first task
