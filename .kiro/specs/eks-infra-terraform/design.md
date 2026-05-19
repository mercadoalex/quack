# Design Document: EKS Infrastructure Terraform

## Overview

This design describes the Terraform module architecture for provisioning AWS infrastructure to host the QUACK (Quick Unified AI Container Kernel) scheduler system. The infrastructure supports an EKS cluster running the AI decision engine, Redis workloads for benchmarking via memtier_benchmark on NodePort 30001, stress-ng pods for CPU contention simulation, and the sched_ext eBPF custom scheduler on cluster nodes.

The Terraform code lives in `infra/` at the repository root and follows a single-module, multi-file layout. State is stored remotely in S3 with DynamoDB locking. The design prioritizes reproducibility, least-privilege security, and kernel-level compatibility for sched_ext/eBPF.

### Design Decisions

| Decision | Choice | Rationale |
|----------|--------|-----------|
| Module style | Single flat module (no nested modules) | Simpler for a single-cluster deployment; avoids module versioning overhead |
| AMI | Amazon Linux 2023 (AL2023) | Ships with kernel 6.1+ required for sched_ext; official EKS support |
| Instance type | `m5.xlarge` (4 vCPU, 16 GiB) | Meets stress-ng 6-core request + Redis + QUACK overhead; 10 Gbps network |
| State backend | S3 + DynamoDB | Industry standard for team collaboration and state locking |
| Subnet strategy | 2 AZ, 2 public + 2 private | Minimum HA for EKS control plane; cost-efficient for dev/benchmark |

---

## Architecture

```mermaid
graph TB
    subgraph AWS["AWS Account"]
        subgraph VPC["VPC 10.0.0.0/16"]
            subgraph PubSubnets["Public Subnets"]
                PubA["10.0.1.0/24 (AZ-a)"]
                PubB["10.0.2.0/24 (AZ-b)"]
            end
            subgraph PrivSubnets["Private Subnets"]
                PrivA["10.0.10.0/24 (AZ-a)"]
                PrivB["10.0.20.0/24 (AZ-b)"]
            end
            IGW["Internet Gateway"]
            NAT["NAT Gateway (AZ-a)"]
            
            IGW --> PubA
            IGW --> PubB
            NAT --> PrivA
            NAT --> PrivB
        end
        
        subgraph EKS["EKS Cluster"]
            CP["Control Plane (AWS-managed)"]
            subgraph NodeGroup["Managed Node Group"]
                N1["Node 1 (m5.xlarge)"]
                N2["Node 2 (m5.xlarge)"]
                N3["Node 3 (m5.xlarge)"]
            end
        end
        
        S3["S3 State Bucket"]
        DDB["DynamoDB Lock Table"]
    end
    
    ExtBench["memtier_benchmark (external)"] -->|"NodePort 30001"| N1
    CP --> NodeGroup
    NodeGroup --> PrivSubnets
```

### File Organization

```
infra/
├── main.tf              # Provider config, backend, data sources
├── variables.tf         # All input variables with defaults
├── outputs.tf           # All output values
├── vpc.tf               # VPC, subnets, IGW, NAT, route tables
├── iam.tf               # IAM roles, policies, OIDC provider
├── security_groups.tf   # All security group rules
├── eks.tf               # EKS cluster resource and add-ons
├── node_groups.tf       # Managed node group + launch template
└── terraform.tfvars.example  # Example variable values
```

---

## Components and Interfaces

### 1. Provider and Backend (`main.tf`)

```hcl
terraform {
  required_version = ">= 1.7.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.50"
    }
  }

  backend "s3" {
    bucket         = "quack-terraform-state"
    key            = "eks/terraform.tfstate"
    region         = "us-east-2"
    dynamodb_table = "quack-terraform-locks"
    encrypt        = true
  }
}

provider "aws" {
  region = var.aws_region

  default_tags {
    tags = {
      Project     = var.project_name
      Environment = var.environment
      ManagedBy   = "terraform"
    }
  }
}
```

### 2. VPC Networking (`vpc.tf`)

**CIDR Layout:**

| Subnet | CIDR | Type | AZ | Purpose |
|--------|------|------|----|---------|
| public-a | 10.0.1.0/24 | Public | us-east-2a | NAT Gateway, ALB |
| public-b | 10.0.2.0/24 | Public | us-east-2b | ALB (HA) |
| private-a | 10.0.10.0/24 | Private | us-east-2a | EKS worker nodes |
| private-b | 10.0.20.0/24 | Private | us-east-2b | EKS worker nodes |

**Routing:**
- Public subnets → Internet Gateway (0.0.0.0/0)
- Private subnets → NAT Gateway in public-a (0.0.0.0/0)

**EKS Discovery Tags:**
- Public subnets: `kubernetes.io/role/elb = 1`
- Private subnets: `kubernetes.io/role/internal-elb = 1`
- All subnets: `kubernetes.io/cluster/${cluster_name} = shared`

### 3. IAM Roles (`iam.tf`)

```mermaid
graph LR
    subgraph Roles
        CR["EKS Cluster Role"]
        NR["Node Group Role"]
        SR["QUACK Service Account Role"]
    end
    
    subgraph Policies
        P1["AmazonEKSClusterPolicy"]
        P2["AmazonEKSWorkerNodePolicy"]
        P3["AmazonEKS_CNI_Policy"]
        P4["AmazonEC2ContainerRegistryReadOnly"]
        P5["Custom QUACK Policy (Splunk HEC, etc.)"]
    end
    
    CR --> P1
    NR --> P2
    NR --> P3
    NR --> P4
    SR --> P5
```

**Trust Relationships:**

| Role | Trusted Principal | Condition |
|------|-------------------|-----------|
| EKS Cluster Role | `eks.amazonaws.com` | None |
| Node Group Role | `ec2.amazonaws.com` | None |
| QUACK Service Account Role | OIDC Provider | `sub = system:serviceaccount:default:quack-sa` |

**OIDC Provider:** Created from the EKS cluster's OIDC issuer URL to enable IRSA (IAM Roles for Service Accounts).

### 4. EKS Cluster (`eks.tf`)

| Setting | Value |
|---------|-------|
| Kubernetes version | 1.29 (configurable) |
| API endpoint access | Public + Private |
| Subnet placement | Private subnets only |
| Logging | api, audit, authenticator, controllerManager, scheduler |
| Add-ons | vpc-cni, coredns, kube-proxy |

### 5. Node Groups and Launch Template (`node_groups.tf`)

**Scaling Configuration:**

| Parameter | Value |
|-----------|-------|
| min_size | 2 |
| desired_size | 3 |
| max_size | 5 |
| instance_types | ["m5.xlarge"] |
| ami_type | AL2023_x86_64_STANDARD |
| disk_size | 50 GiB (gp3) |

**Launch Template User Data (cloud-init):**

```bash
#!/bin/bash
# Load sched_ext kernel module
modprobe sched_ext || true

# Ensure BPF filesystem is mounted
if ! mountpoint -q /sys/fs/bpf; then
  mount -t bpf bpf /sys/fs/bpf
fi
chmod 755 /sys/fs/bpf

# Install bpftool
yum install -y bpftool || dnf install -y bpftool

# Create BPF map directory for QUACK scheduler
mkdir -p /sys/fs/bpf
```

**Node Labels:**
- `scheduler-capable=true`

**Node Taints:**
- `scheduler=sched-ext:NoSchedule` (only scheduler DaemonSet tolerates this)

### 6. Security Groups (`security_groups.tf`)

**Security Group Rule Matrix:**

| SG | Direction | Protocol | Port Range | Source/Dest | Purpose |
|----|-----------|----------|------------|-------------|---------|
| EKS Control Plane | Inbound | TCP | 443 | Worker Node SG | API server access from nodes |
| Worker Nodes | Inbound | TCP | 1025-65535 | Control Plane SG | kubelet, kube-proxy, pods |
| Worker Nodes | Inbound | All | All | Self (Worker Node SG) | Inter-node pod communication |
| Worker Nodes | Inbound | TCP | 30000-32767 | `var.benchmark_cidr` | NodePort access (Redis 30001) |
| Worker Nodes | Outbound | All | All | 0.0.0.0/0 | Internet access via NAT |
| Control Plane | Outbound | TCP | 1025-65535 | Worker Node SG | Control plane to node communication |

---

## Data Models

### Input Variables (`variables.tf`)

| Variable | Type | Default | Description |
|----------|------|---------|-------------|
| `aws_region` | string | `"us-east-2"` | AWS region for deployment (Ohio) |
| `project_name` | string | `"quack"` | Project name for tagging |
| `environment` | string | `"dev"` | Environment name |
| `cluster_name` | string | `"quack-eks"` | EKS cluster name |
| `cluster_version` | string | `"1.29"` | Kubernetes version |
| `vpc_cidr` | string | `"10.0.0.0/16"` | VPC CIDR block |
| `node_instance_types` | list(string) | `["m5.xlarge"]` | EC2 instance types for nodes |
| `node_min_size` | number | `2` | Minimum node count |
| `node_desired_size` | number | `3` | Desired node count |
| `node_max_size` | number | `5` | Maximum node count |
| `node_disk_size` | number | `50` | Root volume size in GiB |
| `benchmark_cidr` | string | `"0.0.0.0/0"` | CIDR allowed to access NodePort 30001 |
| `state_bucket` | string | — | S3 bucket for Terraform state |
| `lock_table` | string | — | DynamoDB table for state locking |

### Output Values (`outputs.tf`)

| Output | Description |
|--------|-------------|
| `cluster_name` | EKS cluster name |
| `cluster_endpoint` | EKS API server endpoint URL |
| `cluster_ca_data` | Base64-encoded cluster CA certificate |
| `vpc_id` | VPC identifier |
| `public_subnet_ids` | List of public subnet IDs |
| `private_subnet_ids` | List of private subnet IDs |
| `node_group_role_arn` | IAM role ARN for the node group |
| `cluster_security_group_id` | Control plane security group ID |
| `node_security_group_id` | Worker node security group ID |
| `kubeconfig_command` | Ready-to-use `aws eks update-kubeconfig` command |

---

## Error Handling

| Failure Scenario | Handling Strategy |
|------------------|-------------------|
| VPC CIDR conflict | Terraform plan fails with clear error; user adjusts `vpc_cidr` variable |
| EKS cluster creation timeout | Terraform retries with configurable timeout (default 30 min); outputs failing component |
| NAT Gateway allocation failure | Depends on EIP availability; Terraform surfaces AWS error directly |
| Node group launch failure | Launch template validated at plan time; AMI compatibility checked via `ami_type` |
| sched_ext module not available | User data script uses `modprobe ... || true` to avoid boot failure; node still joins cluster but without scheduler capability |
| State lock contention | DynamoDB provides automatic lock with force-unlock available via `terraform force-unlock` |
| Insufficient IAM permissions | Terraform plan fails early with permission denied; documented in tfvars.example |
| Security group rule conflict | Terraform detects duplicate rules at plan time |

---

## Testing Strategy

### Why Property-Based Testing Does Not Apply

This feature is **Infrastructure as Code (Terraform)** — declarative configuration that provisions cloud resources. There are no pure functions, parsers, serializers, or business logic with meaningful input variation. PBT is not appropriate because:

1. Terraform configurations are declarative, not functional — there's no input/output behavior to test across a range of inputs
2. The "correctness" of IaC is verified by whether the provisioned infrastructure matches the desired state
3. Running 100+ iterations of infrastructure tests would be prohibitively expensive and provide no additional value over targeted checks

### Recommended Testing Approach

**1. Static Validation**
- `terraform fmt -check` — formatting consistency
- `terraform validate` — syntax and internal consistency
- `tflint` — Terraform-specific linting rules
- `tfsec` / `checkov` — security policy compliance (e.g., no overly permissive security groups, encryption enabled)

**2. Plan-Based Tests**
- `terraform plan` with known inputs → verify expected resource counts
- Assert specific resource attributes in plan output (e.g., instance type, CIDR blocks, tags)
- Use `terraform show -json` to programmatically validate plan output

**3. Integration Tests (Post-Apply)**
- Verify EKS cluster is reachable: `aws eks describe-cluster`
- Verify nodes join the cluster: `kubectl get nodes`
- Verify sched_ext module loaded: SSH to node, check `lsmod | grep sched_ext`
- Verify BPF filesystem mounted: SSH to node, check `mountpoint /sys/fs/bpf`
- Verify NodePort 30001 accessible from benchmark CIDR
- Verify Redis pod can be deployed using existing `manifests/redis.yaml`
- Verify stress-ng pod can be deployed using existing `manifests/stress-noise.yaml`

**4. Smoke Tests**
- Apply Terraform in a test account → verify all outputs are non-empty
- Run `aws eks update-kubeconfig` using the output command → verify kubectl access
- Deploy Redis manifest → verify memtier_benchmark can connect on port 30001

**5. Teardown**
- `terraform destroy` in test account after integration tests complete
- Verify no orphaned resources (EIPs, ENIs, security groups)
