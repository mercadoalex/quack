# 🦆 QUACK Build & Deploy Guide

## Overview

This document captures the complete build and deploy process for the SCX_MUS scheduler on EKS with kernel 6.12. It includes all the problems encountered and their solutions.

---

## Prerequisites

- AWS CLI configured with `experiment` profile
- Docker Desktop installed (Mac)
- `kubectl` configured for the EKS cluster
- Terraform >= 1.7.0
- Custom AMI: `ami-050d60469a0ca94cf` (kernel 6.12 + sched_ext + ENA built-in)

---

## Infrastructure Deployment

### Key Learnings

1. **EKS managed node groups do NOT support custom kernels.** You must use a self-managed ASG.
2. **The `custom_ami_id` variable** must be passed to terraform: `terraform apply -var 'custom_ami_id=ami-050d60469a0ca94cf'`
3. **Volume size must be >= 100GB** because the custom AMI snapshot is 100GB. Setting `node_disk_size=50` will fail with: `Volume of size 50GB is smaller than snapshot, expect size >= 100GB`
4. **Self-managed nodes need `aws-auth` ConfigMap** to join the cluster. Managed node groups create this automatically, but self-managed ASGs don't.
5. **CoreDNS addon will timeout (DEGRADED)** if no nodes exist yet. Just re-run `terraform apply` after nodes join — it resolves itself.

### Deploy Steps

```bash
cd infra

# Deploy (takes ~15 min for EKS control plane)
terraform apply -var 'custom_ami_id=ami-050d60469a0ca94cf' -auto-approve

# Update kubeconfig
aws eks update-kubeconfig --region us-east-2 --name quack-eks --profile experiment

# Create aws-auth ConfigMap (REQUIRED for self-managed nodes)
kubectl apply -f - <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata:
  name: aws-auth
  namespace: kube-system
data:
  mapRoles: |
    - rolearn: arn:aws:iam::340341089363:role/quack-eks-node-role
      username: system:node:{{EC2PrivateDNSName}}
      groups:
        - system:bootstrappers
        - system:nodes
EOF

# Wait ~60s for nodes to register, then verify
kubectl get nodes -o wide
# KERNEL-VERSION should show 6.12.0
```

### If CoreDNS is stuck in DEGRADED

Just re-run apply after nodes are Ready:
```bash
terraform apply -var 'custom_ami_id=ami-050d60469a0ca94cf' -auto-approve
```

---

## Generating vmlinux.h

The BPF scheduler needs `vmlinux.h` generated from a kernel 6.12 node with `CONFIG_SCHED_CLASS_EXT=y`.

### Steps

1. **SSM into a node:**
```bash
aws ssm start-session --target <INSTANCE_ID> --region us-east-2 --profile experiment
```

2. **Install bpftool and generate:**
```bash
sudo dnf install -y bpftool
bpftool btf dump file /sys/kernel/btf/vmlinux format c > /tmp/vmlinux.h
grep "struct sched_ext_ops" /tmp/vmlinux.h | head -1  # verify
```

3. **Upload to S3 (node doesn't have S3 access by default):**

On your Mac, add temp S3 write permission:
```bash
aws iam put-role-policy --role-name quack-eks-node-role --policy-name temp-s3-write \
  --policy-document '{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:PutObject","Resource":"arn:aws:s3:::quack-terraform-state-340341089363/vmlinux.h"}]}' \
  --profile experiment
```

On the node (SSM session):
```bash
aws s3 cp /tmp/vmlinux.h s3://quack-terraform-state-340341089363/vmlinux.h
```

On your Mac, download it:
```bash
aws s3 cp s3://quack-terraform-state-340341089363/vmlinux.h scheduler/bpf/vmlinux.h --profile experiment
```

Clean up temp policy:
```bash
aws iam delete-role-policy --role-name quack-eks-node-role --policy-name temp-s3-write --profile experiment
```

### Key Learnings

- `bpftool` is NOT pre-installed on the AMI — install with `sudo dnf install -y bpftool`
- The node IAM role doesn't have S3 write access — add a temp inline policy
- The file is ~121K lines, too large for SSM output — use S3 as intermediary

---

## Building the Scheduler Container

### CRITICAL: Build for linux/amd64

Your Mac is ARM (Apple Silicon). EKS nodes are x86_64. You MUST specify the platform:

```bash
docker build --platform linux/amd64 --no-cache -t scx-mus:latest -f scheduler/Dockerfile scheduler/
```

**Without `--platform linux/amd64`** you get: `exec format error` at runtime.

### Key Learnings

1. **Do NOT let the Dockerfile generate vmlinux.h from the build container's BTF.** The Docker container runs on a kernel without sched_ext. Always use the pre-generated `vmlinux.h` from a 6.12 node.

2. **The `scx_exit_info` struct** in kernel 6.12 has `reason` as `const char *` (not `s64`). Use `ei->exit_code` for the numeric exit code.

3. **The Dockerfile no longer clones the sched-ext/scx repo.** It uses `vmlinux.h` + libbpf headers only.

### Build & Push

```bash
# Login to ECR
aws ecr get-login-password --region us-east-2 --profile experiment | \
  docker login --username AWS --password-stdin 340341089363.dkr.ecr.us-east-2.amazonaws.com

# Build for x86_64
docker build --platform linux/amd64 --no-cache -t scx-mus:latest -f scheduler/Dockerfile scheduler/

# Tag and push
docker tag scx-mus:latest 340341089363.dkr.ecr.us-east-2.amazonaws.com/scx-mus:latest
docker push 340341089363.dkr.ecr.us-east-2.amazonaws.com/scx-mus:latest
```

---

## Deploying to EKS

```bash
kubectl apply -f k8s/scx-mus-daemonset.yaml
```

### Verify

```bash
# Check pods are running
kubectl get pods -n quack-system -o wide

# Check scheduler activated
kubectl logs -n quack-system -l app=scx-mus --tail=10
# Should show: >>> SUCCESS! SCX_MUS IS RUNNING! <<<

# Verify sched_ext on a node
kubectl exec -n quack-system <pod> -- cat /sys/kernel/sched_ext/state
```

### Restart after image update

```bash
kubectl rollout restart daemonset/scx-mus -n quack-system
```

---

## Splunk AITK Model Training

### Transform cluster metrics to training data

```bash
python3 evaluation/transform_metrics.py \
  --metrics cluster-metrics.txt cluster-metrics-Mon005-25-2026_14-35-12-62.txt \
  --resources cluster-resources-20260525_145114.txt \
  -o evaluation/datasets/aitk_training_combined.csv
```

### Upload to Splunk

1. Copy CSV to Splunk app directory:
```bash
mkdir -p /Applications/Splunk/etc/apps/scx_mus_app/lookups
cp evaluation/datasets/aitk_training_combined.csv /Applications/Splunk/etc/apps/scx_mus_app/lookups/
```

2. Restart Splunk:
```bash
/Applications/Splunk/bin/splunk restart
```

3. Create lookup definition:
   - Settings → Lookups → Lookup definitions → Add new
   - App: `scx_mus_app`
   - Name: `aitk_training_combined`
   - Type: File-based
   - File: `aitk_training_combined.csv`

### Key Learnings

- Uploading via Splunk UI puts the file in `etc/users/admin/...` (user-level) — the lookup dropdown won't find it there
- Must be in `etc/apps/scx_mus_app/lookups/` (app-level) for the definition dropdown to see it
- Restart Splunk after manually placing files on disk

### Train the model

```spl
| inputlookup aitk_training_combined.csv | fit RandomForestClassifier priority from dispatch_latency_trend cpu_usage_ratio network_traffic_anomaly request_latency_degradation into scx_mus_prioritizer
```

### Test prediction

```spl
| makeresults | eval dispatch_latency_trend=0.5, cpu_usage_ratio=0.7, network_traffic_anomaly=1.5, request_latency_degradation=3.2 | apply scx_mus_prioritizer
```

Expected: `predicted(priority) = 1`

---

## Troubleshooting

| Problem | Cause | Fix |
|---------|-------|-----|
| `exec format error` | Built on ARM Mac, running on x86_64 nodes | Add `--platform linux/amd64` to docker build |
| `variable has incomplete type 'struct sched_ext_ops'` | Dockerfile generated vmlinux.h from build container (kernel 6.1, no sched_ext) | Always use pre-generated vmlinux.h from a 6.12 node |
| `incompatible pointer to integer conversion` on `ei->reason` | `scx_exit_info.reason` is `const char *` in kernel 6.12 | Use `ei->exit_code` (s64) instead |
| `Volume of size 50GB is smaller than snapshot` | Custom AMI has 100GB root volume | Set volume_size to 100 in launch template |
| Nodes not joining cluster | Missing aws-auth ConfigMap | Apply the ConfigMap with node role ARN |
| CoreDNS DEGRADED timeout | No nodes available when addon was created | Re-run terraform apply after nodes join |
| Lookup file not in Splunk dropdown | File in user-level dir, not app-level | Copy to `/Applications/Splunk/etc/apps/scx_mus_app/lookups/` and restart |
| `The dataset has no events` in AITK fit | Ran `| fit` without piping data | Pipe: `| inputlookup ... | fit ...` on one line |

---

## Architecture Summary

```
Mac (build) → Docker (linux/amd64) → ECR → EKS DaemonSet → kernel sched_ext
                                                                    ↑
                                                              vmlinux.h from
                                                              kernel 6.12 node
```

## ECR Repository

```
340341089363.dkr.ecr.us-east-2.amazonaws.com/scx-mus:latest
```

## Important File Locations

| File | Purpose |
|------|---------|
| `scheduler/bpf/main.bpf.c` | BPF scheduler (kernel 6.12 mainline API) |
| `scheduler/bpf/vmlinux.h` | Generated from kernel 6.12 BTF (121K lines) |
| `scheduler/bpf/runner.c` | Userspace loader (loads BPF, pins map, activates sched_ext) |
| `scheduler/Dockerfile` | Builds scx-mus container (must use --platform linux/amd64) |
| `k8s/scx-mus-daemonset.yaml` | DaemonSet manifest for EKS deployment |
| `infra/node_groups.tf` | Self-managed ASG with custom AMI |
| `evaluation/transform_metrics.py` | Converts kubectl metrics to AITK training CSV |
