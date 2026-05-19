# Requirements Document

## Introduction

This document defines the requirements for provisioning AWS infrastructure using Terraform to host the QUACK (Quick Unified AI Container Kernel) scheduler system. The infrastructure must support an EKS cluster running the AI decision engine, Redis workloads for benchmarking, stress-testing pods, the sched_ext eBPF scheduler on cluster nodes, and integration with Splunk for observability. All Terraform configuration files will be organized in a dedicated `infra/` directory with modular separation of concerns.

## Glossary

- **Terraform_Module**: A self-contained Terraform configuration file or set of files responsible for provisioning a specific infrastructure component
- **EKS_Cluster**: An Amazon Elastic Kubernetes Service cluster that orchestrates containerized workloads
- **VPC**: A Virtual Private Cloud providing isolated network infrastructure on AWS
- **Node_Group**: A managed group of EC2 instances that serve as worker nodes in the EKS cluster
- **IAM_Role**: An AWS Identity and Access Management role that defines permissions for AWS services and resources
- **NAT_Gateway**: A network address translation gateway enabling private subnet resources to access the internet
- **Security_Group**: A virtual firewall controlling inbound and outbound traffic for AWS resources
- **Redis_Pod**: A Kubernetes pod running the Redis in-memory data store used as a benchmark target
- **BPF_Map**: A Berkeley Packet Filter map used by the sched_ext scheduler to communicate priority decisions between user space and kernel space
- **QUACK_Service**: The main Go application (ai-splunk-scheduler-priority) that collects metrics, makes scheduling decisions, and applies them via BPF maps
- **Scheduler_Node**: A cluster node with kernel support for sched_ext and eBPF, capable of running the custom scheduler binary

## Requirements

### Requirement 1: Terraform Project Structure

**User Story:** As a DevOps engineer, I want Terraform files organized in a dedicated `infra/` directory with separate files per concern, so that the infrastructure code is maintainable and reviewable.

#### Acceptance Criteria

1. THE Terraform_Module SHALL organize all infrastructure code within an `infra/` directory at the repository root
2. THE Terraform_Module SHALL separate configuration into distinct files: `main.tf`, `variables.tf`, `outputs.tf`, `vpc.tf`, `eks.tf`, `iam.tf`, `security_groups.tf`, and `node_groups.tf`
3. THE Terraform_Module SHALL define a `terraform.tfvars.example` file documenting all required variable values without exposing secrets
4. THE Terraform_Module SHALL pin the AWS provider and Terraform version to specific compatible versions
5. THE Terraform_Module SHALL store Terraform state in an S3 backend with DynamoDB locking

### Requirement 2: VPC Networking

**User Story:** As a DevOps engineer, I want a properly configured VPC with public and private subnets, so that the EKS cluster has secure and reliable network connectivity.

#### Acceptance Criteria

1. THE Terraform_Module SHALL provision a VPC with a configurable CIDR block (default 10.0.0.0/16)
2. THE Terraform_Module SHALL create at least 2 public subnets and 2 private subnets across different availability zones
3. THE Terraform_Module SHALL provision an Internet Gateway attached to the VPC for public subnet internet access
4. THE Terraform_Module SHALL provision a NAT_Gateway in a public subnet to allow private subnet resources outbound internet access
5. THE Terraform_Module SHALL tag all subnets with the required EKS cluster discovery tags (`kubernetes.io/cluster/<cluster-name>` and `kubernetes.io/role/elb` or `kubernetes.io/role/internal-elb`)
6. THE Terraform_Module SHALL configure route tables associating public subnets with the Internet Gateway and private subnets with the NAT_Gateway

### Requirement 3: IAM Roles and Policies

**User Story:** As a DevOps engineer, I want properly scoped IAM roles for the EKS cluster and node groups, so that the system follows the principle of least privilege.

#### Acceptance Criteria

1. THE Terraform_Module SHALL create an IAM_Role for the EKS control plane with the `AmazonEKSClusterPolicy` attached
2. THE Terraform_Module SHALL create an IAM_Role for the Node_Group with `AmazonEKSWorkerNodePolicy`, `AmazonEKS_CNI_Policy`, and `AmazonEC2ContainerRegistryReadOnly` policies attached
3. THE Terraform_Module SHALL create an IAM OIDC provider for the EKS cluster to enable IAM Roles for Service Accounts (IRSA)
4. WHEN the QUACK_Service requires access to AWS services, THE Terraform_Module SHALL create a dedicated service account IAM_Role with only the permissions required by that service
5. THE Terraform_Module SHALL define trust policies restricting role assumption to the appropriate EKS principals

### Requirement 4: EKS Cluster Provisioning

**User Story:** As a DevOps engineer, I want an EKS cluster provisioned with appropriate configuration, so that the QUACK system workloads can be deployed reliably.

#### Acceptance Criteria

1. THE Terraform_Module SHALL provision an EKS_Cluster with a configurable Kubernetes version (default 1.29)
2. THE Terraform_Module SHALL configure the EKS_Cluster to use the private subnets for worker nodes
3. THE Terraform_Module SHALL enable the EKS_Cluster API server endpoint for both public and private access
4. THE Terraform_Module SHALL configure cluster logging for API server, audit, authenticator, controller manager, and scheduler components
5. THE Terraform_Module SHALL install the Amazon VPC CNI, CoreDNS, and kube-proxy EKS add-ons
6. IF the EKS_Cluster provisioning fails, THEN THE Terraform_Module SHALL output a descriptive error identifying the failing component

### Requirement 5: Node Groups

**User Story:** As a DevOps engineer, I want managed node groups with appropriate instance types and scaling, so that the cluster can run the QUACK scheduler, Redis, and stress workloads.

#### Acceptance Criteria

1. THE Terraform_Module SHALL create a managed Node_Group with configurable instance types (default `m5.xlarge` for general workloads)
2. THE Terraform_Module SHALL configure the Node_Group with a minimum of 2 nodes, a desired count of 3 nodes, and a maximum of 5 nodes
3. THE Terraform_Module SHALL configure Node_Group instances with Amazon Linux 2023 AMI that supports kernel version 6.1 or later for sched_ext compatibility
4. THE Terraform_Module SHALL label nodes with `scheduler-capable=true` when the node AMI supports eBPF and sched_ext
5. THE Terraform_Module SHALL configure Node_Group instances with at least 4 vCPUs and 8 GiB memory to support the stress-ng workload (6 CPU cores) and Redis concurrently
6. THE Terraform_Module SHALL configure node root volumes with at least 50 GiB of gp3 storage for BPF programs and container images

### Requirement 6: Security Groups

**User Story:** As a DevOps engineer, I want security groups that allow required traffic while restricting unnecessary access, so that the cluster is secure by default.

#### Acceptance Criteria

1. THE Terraform_Module SHALL create a Security_Group for the EKS control plane allowing inbound HTTPS (port 443) from worker nodes
2. THE Terraform_Module SHALL create a Security_Group for worker nodes allowing inbound traffic from the control plane on ports 1025-65535
3. THE Terraform_Module SHALL create a Security_Group rule allowing inter-node communication on all ports within the worker node Security_Group
4. THE Terraform_Module SHALL create a Security_Group rule allowing inbound traffic on NodePort range 30000-32767 from a configurable CIDR for benchmark access (port 30001 for Redis)
5. THE Terraform_Module SHALL restrict all Security_Group rules to the minimum required CIDR ranges, defaulting to VPC CIDR for internal traffic

### Requirement 7: Redis Infrastructure Support

**User Story:** As a DevOps engineer, I want the infrastructure to support Redis pods with appropriate networking and resource allocation, so that the benchmark suite can measure scheduler performance.

#### Acceptance Criteria

1. THE Terraform_Module SHALL configure the Node_Group with sufficient capacity to run the Redis_Pod (100m CPU, 128Mi memory) alongside the stress-ng pod (500m CPU, 64Mi memory) and the QUACK_Service
2. WHEN the EKS_Cluster is provisioned, THE Terraform_Module SHALL output the cluster endpoint and kubeconfig command needed to deploy the existing Redis and stress-noise Kubernetes manifests
3. THE Terraform_Module SHALL configure the NodePort Security_Group rule to allow external access on port 30001 for memtier_benchmark connectivity to the Redis_Pod
4. THE Terraform_Module SHALL ensure the Node_Group instances have sufficient network bandwidth for Redis benchmark traffic (at least 10 Gbps baseline)

### Requirement 8: Outputs and Integration

**User Story:** As a DevOps engineer, I want Terraform outputs that provide all information needed to configure kubectl and deploy workloads, so that the transition from infrastructure provisioning to application deployment is seamless.

#### Acceptance Criteria

1. THE Terraform_Module SHALL output the EKS_Cluster name, endpoint URL, and certificate authority data
2. THE Terraform_Module SHALL output the VPC ID, public subnet IDs, and private subnet IDs
3. THE Terraform_Module SHALL output the Node_Group IAM role ARN for use in Kubernetes RBAC configuration
4. THE Terraform_Module SHALL output a ready-to-use `aws eks update-kubeconfig` command for cluster access
5. THE Terraform_Module SHALL output the Security_Group IDs for reference in additional resource provisioning

### Requirement 9: Scheduler Node Configuration

**User Story:** As a DevOps engineer, I want cluster nodes configured to support the sched_ext eBPF scheduler, so that the QUACK custom scheduler binary can run on the cluster nodes.

#### Acceptance Criteria

1. THE Terraform_Module SHALL configure a Node_Group launch template with user data that loads the `sched_ext` kernel module on boot
2. THE Terraform_Module SHALL configure the launch template to mount `/sys/fs/bpf` with appropriate permissions for BPF_Map access
3. THE Terraform_Module SHALL configure node instance roles with permissions to access the BPF filesystem
4. WHEN a Scheduler_Node boots, THE Node_Group launch template SHALL ensure the `bpftool` utility is available on the node
5. THE Terraform_Module SHALL apply a Kubernetes taint `scheduler=sched-ext:NoSchedule` to scheduler-capable nodes so that only the scheduler DaemonSet tolerates it

### Requirement 10: Tagging and Cost Management

**User Story:** As a DevOps engineer, I want all resources tagged consistently, so that costs can be tracked and resources can be identified easily.

#### Acceptance Criteria

1. THE Terraform_Module SHALL apply a configurable set of default tags to all provisioned resources including `Project`, `Environment`, and `ManagedBy=terraform`
2. THE Terraform_Module SHALL tag all resources with a `Component` tag identifying their role (e.g., "networking", "compute", "security")
3. THE Terraform_Module SHALL use a configurable cluster name prefix for all resource naming to support multiple environments
