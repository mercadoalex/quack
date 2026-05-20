# QUACK Project Roadmap

## Current Status

| Component | Status | Notes |
|-----------|--------|-------|
| Terraform infra (EKS) | ✅ Ready | PR #1 merged, us-east-2 |
| Splunk HEC integration | ✅ Working | Local Splunk Enterprise, token created |
| `scx_mus_metrics` index | ✅ Created | Receiving events |
| DSDL app | ✅ Installed | Splunk App for Data Science and Deep Learning 5.2.3 |
| QUACK K8s manifests | ✅ Created | DaemonSet + Secret + ConfigMap |
| Scheduler DaemonSet | ✅ Created | BPF scheduler container |
| Dockerfiles | ✅ Created | Multi-stage builds for both services |

---

## Pending Issues

### P0 — Blocking Deployment

| # | Issue | Description | Action Required |
|---|-------|-------------|-----------------|
| 1 | **Splunk AI Toolkit not installed** | AITK (app 2890) needed for `/ml/apply` endpoint. Splunkbase was unreachable. | Retry download from splunkbase.splunk.com/app/2890 when site is back |
| 2 | **Python for Scientific Computing not installed** | Downloaded `.tgz` but not yet installed via `splunk install app` | Run: `/Applications/Splunk/bin/splunk install app ~/Downloads/python-for-scientific-computing-for-mac-apple-silicon_431.tgz` |
| 3 | **Container images not built** | Dockerfiles created but images not pushed to registry | Build and push to `ghcr.io/mercadoalex/quack:latest` and `ghcr.io/mercadoalex/quack-scheduler:latest` |
| 4 | **Splunk not reachable from EKS** | Local Splunk on Mac can't be reached by EKS pods | Use ngrok tunnel, deploy Splunk on EC2, or use Splunk Cloud |
| 5 | **Terraform state bucket not created** | S3 bucket `quack-terraform-state` and DynamoDB table `quack-terraform-locks` don't exist yet | Create manually or with a bootstrap script before `terraform init` |

### P1 — Required Before Benchmarking

| # | Issue | Description | Action Required |
|---|-------|-------------|-----------------|
| 6 | **AITK model not trained** | No `scx_mus_prioritizer` model exists yet — need training data first | Collect metrics with local scorer, then train model in AITK |
| 7 | **Splunk password exposed in chat** | Admin password was shown in terminal output | Change Splunk admin password: `/Applications/Splunk/bin/splunk edit user admin -password NEW_PASSWORD -auth admin:OLD_PASSWORD` |
| 8 | **HEC SSL disabled** | Disabled for local testing — must re-enable for production | Re-enable in Global Settings before exposing to network |
| 9 | **benchmark_cidr is 0.0.0.0/0** | NodePort 30001 open to the world by default | Restrict to your IP/CIDR in `terraform.tfvars` before applying |
| 10 | **Scheduler binary compilation** | BPF scheduler needs to be compiled for AL2023 kernel | Build in Docker with matching kernel headers or on an EC2 instance |

### P2 — Nice to Have

| # | Issue | Description | Action Required |
|---|-------|-------------|-----------------|
| 11 | **CI/CD pipeline** | No automated build/deploy pipeline | Add GitHub Actions for Docker build + push + Terraform plan |
| 12 | **Monitoring/alerting** | No CloudWatch alarms or Splunk alerts configured | Add Terraform for CloudWatch alarms on node health |
| 13 | **Multi-environment support** | Only `dev` environment configured | Add `staging`/`prod` tfvars files |
| 14 | **Helm chart** | Raw manifests — no templating for different environments | Convert manifests to Helm chart |
| 15 | **Network policy** | No Kubernetes NetworkPolicy restricting pod traffic | Add NetworkPolicy for quack-system namespace |

---

## Deployment Sequence

```
1. Create AWS prerequisites
   └── S3 bucket + DynamoDB table for Terraform state

2. Provision infrastructure
   └── cd infra && terraform init && terraform apply

3. Configure kubectl
   └── aws eks update-kubeconfig --region us-east-2 --name quack-eks

4. Build and push container images
   ├── docker build -t ghcr.io/mercadoalex/quack:latest -f manifests/Dockerfile .
   ├── docker build -t ghcr.io/mercadoalex/quack-scheduler:latest -f manifests/Dockerfile.scheduler .
   └── docker push (both images)

5. Make Splunk reachable from EKS
   └── ngrok http 8088 (or deploy Splunk on EC2)

6. Update secrets in manifests
   └── Edit manifests/quack-service.yaml with real Splunk URL + token

7. Deploy workloads
   ├── kubectl apply -f manifests/quack-service.yaml
   ├── kubectl apply -f manifests/scheduler-daemonset.yaml
   ├── kubectl apply -f manifests/redis.yaml
   └── kubectl apply -f manifests/stress-noise.yaml

8. Run benchmarks
   └── memtier_benchmark against NodePort 30001
```

---

## Architecture (Deployed)

```
┌─────────────────────────────────────────────────────────────┐
│ EKS Cluster (us-east-2)                                     │
│                                                             │
│  ┌─────────────────────────────────────────────────────┐    │
│  │ Node (m5.xlarge, AL2023, sched_ext enabled)         │    │
│  │                                                     │    │
│  │  ┌──────────────┐  ┌──────────────┐                │    │
│  │  │ scx-scheduler│  │ quack-service│                │    │
│  │  │ (DaemonSet)  │  │ (DaemonSet)  │                │    │
│  │  │              │  │              │                │    │
│  │  │ BPF program  │◄─┤ AI decisions │──► Splunk HEC  │    │
│  │  │ /sys/fs/bpf  │  │ port 8080/81 │                │    │
│  │  └──────────────┘  └──────────────┘                │    │
│  │                                                     │    │
│  │  ┌──────────────┐  ┌──────────────┐                │    │
│  │  │ redis-target │  │ stress-noise │                │    │
│  │  │ (Deployment) │  │ (Deployment) │                │    │
│  │  │ port 30001   │  │ 6 CPU cores  │                │    │
│  │  └──────────────┘  └──────────────┘                │    │
│  └─────────────────────────────────────────────────────┘    │
│                                                             │
└─────────────────────────────────────────────────────────────┘
         │                              │
         ▼                              ▼
  memtier_benchmark              Splunk Enterprise
  (external client)              (HEC + Search API)
```
