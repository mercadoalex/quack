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
| 1 | ~~**Splunk AI Toolkit not installed**~~ | ✅ DONE — AITK 5.7.3 installed | — |
| 2 | ~~**Python for Scientific Computing not installed**~~ | ✅ DONE — installed | — |
| 3 | ~~**Container images not built**~~ | ✅ DONE — `ghcr.io/mercadoalex/quack:latest` pushed | — |
| 4 | ~~**Splunk not reachable from EKS**~~ | ✅ DONE — ngrok tunnel working | — |
| 5 | ~~**Terraform state bucket not created**~~ | ✅ DONE — `quack-terraform-state-340341089363` + DynamoDB created | — |
| 6 | **Custom AMI build failing** | Packer kernel 6.12 build fails at `grubby --set-default` (boot entry issue) | Fix grubby command in Packer template, retry build |
| 7 | **EKS destroyed to save costs** | Infra torn down, needs redeployment with custom AMI | After AMI is built: `terraform apply -var 'custom_ami_id=ami-xxx'` |
| 8 | **sched_ext requires kernel 6.12+** | AL2023 ships with 6.1 (no sched_ext). Custom AMI needed. | Complete Packer build with kernel 6.12 |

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
| 16 | **Quack.js not loading in Splunk dashboard** | Splunk doesn't execute inline `<script>` or `application.js` in the scx_mus_app. Static files return empty. | Investigate Splunk app static file serving; may need `app.conf` settings or different JS loading approach |
| 17 | **Dashboard round() error** | `round()` still shows error despite `isnum()` fix — Splunk may be caching old XML | Clear Splunk KV store cache; verify dashboard XML is actually being read from the correct path |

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
