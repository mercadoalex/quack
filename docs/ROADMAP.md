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
| 18 | **BPF stats map for dispatch latency & queue depth** | The dashboard panels "eBPF Scheduler - Dispatch Latency" and "Queue Depth" show no data because the scheduler binary (`runner.c`) only pins the priority map (`/sys/fs/bpf/high_prio_cgroups`) but does not expose a stats map for the Go service to read. The `bpfSchedulerReader` in `collector/scheduler.go` is a stub returning empty metrics. | Add a BPF stats map to `main.bpf.c` that tracks per-dispatch latency and queue depth, pin it at `/sys/fs/bpf/scx_mus/stats_map`, and implement real reading in `collector/scheduler.go` |

---

## Future Vision

### Immediate — Software Engineering Foundation

These three items are prerequisites for professional-grade development. They make the codebase testable, portable, and measurable before adding new features.

| # | Enhancement | Description | Impact |
|---|-------------|-------------|--------|
| A1 | **Architecture decoupling (Adapter / Engine / Actuator)** | Refactor into three strict layers: **Sources** (`sources/`) — all external I/O (K8s API, metrics backends, BPF map reads). Returns plain Go structs, no business logic. **Engine** (`engine/`) — pure decision logic. Takes metrics in, produces decisions out. Zero dependency on where metrics come from or where decisions go. **Actuators** (`actuators/`) — BPF map writer, REST API, logging, future integrations. Consumes engine output. The engine must be compilable and testable without K8s, Splunk, or BPF dependencies. Define Go interfaces at layer boundaries (`MetricsSource`, `Scorer`, `PriorityActuator`) so implementations are swappable. | Enables mock mode, vendor portability (swap Splunk for Prometheus/Datadog/OTel without touching the engine), unit testing without infrastructure, and clean onboarding for contributors. |
| A2 | **Mock / offline mode** | Add a `--mode mock` flag (or `QUACK_MODE=mock` env var) that runs the full decision loop with synthetic metrics and a dry-run actuator. Mock sources replay recorded or generated metric streams. The dry-run actuator logs what it *would* write to the BPF map without requiring root or a live kernel. Include a `mock/` package with: synthetic metric generators (configurable contention scenarios), recorded metric replay from CSV/JSON, and a `DryRunActuator` that writes decisions to stdout/file. | Development without a live cluster. CI pipeline can run the full decision loop. New contributors onboard without provisioning EKS or building kernel 6.12. Regression testing on scoring changes becomes trivial. |
| A3 | **Structured evaluation framework** | Build a scenario-based eval system under `evaluation/scenarios/`. Each scenario is a YAML file defining: workload config (which pods, what contention pattern), expected behavior (which pod should be prioritized, within what time window), and success criteria (P99 target, time-to-react). The framework replays scenarios in mock mode and produces a report: time-to-correct-decision, false positive rate, latency improvement delta. Automate with `go test ./evaluation/...` or a standalone CLI `quack-eval --scenario redis_contention`. | Measurable quality. Every scoring algorithm change gets a regression report. Confidence that changes improve behavior. Benchmarkable claims for documentation. |

### Near-Term (2-4 weeks)

| # | Enhancement | Description | Impact |
|---|-------------|-------------|--------|
| 1 | **Multi-pod priority (tiered scheduling)** | Currently QUACK picks a single winner. Extend to tiered priority — e.g., Redis gets 4x, API gateway gets 2x, batch jobs get 0.5x. The BPF map already supports multiple entries; the scoring engine needs to output a ranked list with different weights. | Proves the architecture scales beyond single-pod demo |
| 2 | **Real BPF stats map** | Implement dispatch latency and queue depth collection from the kernel. Add a stats BPF map to `main.bpf.c`, pin it, and read it from Go. | Full observability story — not just what the AI decided, but what the kernel actually did |
| 3 | **AITK mode with Splunk Cloud** | Replace the ngrok hack with a proper Splunk Cloud deployment. Both HEC (8088) and Search API (8089) become reachable, enabling true AITK scoring from the cluster. | Production-grade AI scoring pipeline |
| 4 | **Automated model retraining** | Schedule periodic retraining in Splunk (e.g., weekly) as workload patterns change. The model drifts as new services are deployed — auto-retraining keeps it accurate. | Self-improving system that adapts to workload evolution |

### Medium-Term (1-3 months)

| # | Enhancement | Description | Impact |
|---|-------------|-------------|--------|
| 5 | **Multi-cluster support** | One Splunk instance observing multiple EKS clusters, each with its own QUACK scheduler. Centralized AI decisions, distributed kernel enforcement. | Enterprise-scale deployment |
| 6 | **Custom scheduling policies via Splunk alerts** | Let ops teams define rules in Splunk: "If Redis P99 > 2ms for 5 minutes, force priority." Bridges the gap between AI automation and human override. | Human-in-the-loop control plane |
| 7 | **Workload-aware scheduling classes** | Instead of a single "priority" flag, define scheduling classes: `latency-critical`, `throughput-optimized`, `best-effort`. Each class gets different vruntime weights. Pods self-declare their class via labels. | Richer scheduling semantics without app changes |
| 8 | **GPU/accelerator-aware scheduling** | Extend beyond CPU — prioritize pods that need GPU time or network bandwidth. sched_ext can influence more than just CPU scheduling on newer kernels. | Covers ML/AI workloads and high-throughput networking |

### Long-Term (3-6 months)

| # | Enhancement | Description | Impact |
|---|-------------|-------------|--------|
| 9 | **Predictive scheduling** | Instead of reacting to current metrics, predict contention 30-60 seconds ahead using time-series forecasting in Splunk. Pre-emptively prioritize before latency spikes. | Proactive instead of reactive — prevents SLO breaches |
| 10 | **Federated learning across clusters** | Train the model across multiple clusters without sharing raw data. Each cluster contributes gradient updates to a shared model — better predictions with more diverse training data. | Privacy-preserving ML at scale |
| 11 | **Kernel 6.13+ migration** | Newer kernels have richer sched_ext APIs (per-CPU dispatch queues, better preemption control). Migrating unlocks finer-grained scheduling decisions. | Next-gen kernel capabilities |
| 12 | **Open-source release** | Package QUACK as a Helm chart + Splunk app bundle that anyone can deploy. Publish the BPF scheduler as a standalone sched_ext module. | Community adoption and ecosystem growth |

### Product Differentiation

| Angle | Pitch |
|-------|-------|
| **For Splunk customers** | "Your observability data already knows which pods matter. QUACK turns that insight into kernel-level action." |
| **For platform teams** | "Replace static resource limits with adaptive AI scheduling. No app changes required." |
| **For FinOps** | "Stop over-provisioning. QUACK protects SLOs with smarter scheduling instead of more hardware." |
| **For kernel community** | "First production AI-powered sched_ext scheduler. Proves the sched_ext vision works at scale." |

### CNCF Ecosystem Integration Strategy

Strategic integrations that strengthen QUACK's core value (better signals → smarter AI → faster actuation) without adding unnecessary complexity.

| Phase | Project | CNCF Status | What QUACK Gets | Integration Path |
|-------|---------|-------------|-----------------|------------------|
| **Phase 1** | **OpenTelemetry** | Graduated | Real application-level latency from distributed traces (actual P99, not estimated from CPU). Vendor-neutral metrics pipeline. Splunk natively supports OTel — removes custom HEC client code. Makes QUACK portable across observability backends. | Replace `collector/collector.go` with OTel Collector as DaemonSet. Receive traces + metrics via OTLP. Feed into in-memory store + Splunk HEC via Splunk OTel exporter. Adds a 5th signal: real request latency from traces. |
| **Phase 2** | **Kueue** | K8s SIG (kubernetes-sigs) | Enterprise workload governance story. Kueue handles macro-scheduling (should this job run?), QUACK handles micro-scheduling (how much CPU once running?). Together = complete AI workload stack. | Minimal coupling. Kueue labels jobs with priority classes. QUACK reads those labels as scoring input. No code dependency — just label convention. |
| **Phase 3** | **Hubble** (Cilium) | Incubating | Rich L7 network flow data — pod-to-pod traffic, request rates, DNS health, HTTP error rates. Replaces the rough `network_traffic_anomaly` z-score with actual flow intelligence. Both use eBPF — natural pairing. | Add Hubble flow reader to collector. Requires Cilium as CNI (replaces aws-vpc-cni). Bigger infra change — only after stable production deployment. |

**Why this order:**
1. **OTel first** — Immediate signal quality improvement. Better data in → better AI decisions out. Low complexity (replaces custom code).
2. **Kueue second** — Enterprise positioning with zero tight coupling. "QUACK + Kueue = admission control + kernel-level priority."
3. **Hubble third** — Deepest integration, highest infra cost (CNI change). Only worthwhile once multi-cluster production is achieved.

**Explicitly excluded:**
- **Kepler** — Requires RAPL hardware counters for accurate energy data. Not available on cloud VMs (EC2). Model-based estimation adds noise, not signal.
- **Volcano** — Full K8s scheduler replacement. Different layer, different problem. Competes with QUACK's positioning rather than complementing it.
- **Tetragon** — Security observability. Interesting for "security-aware deprioritization" but changes market positioning. Revisit only if expanding into workload governance.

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
