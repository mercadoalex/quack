# 🦆 QUACK Architecture Diagram

## Quick Unified AI Container Kernel Scheduler

> **One sentence:** QUACK watches container metrics via Splunk, trains a model with AITK, decides who needs priority, and changes the Linux kernel scheduler — all in under 1 second, no restarts. 🦆

For implementation details see:
- [Build & Deploy Guide](docs/build-deploy-guide.md) — Full deployment steps and troubleshooting
- [AI Decision Engine](docs/ai-decision-engine.md) — Scoring algorithm details
- [Demo Script](docs/demo-script.md) — Live demo walkthrough
- [Splunk Dashboard](docs/splunk_dashboard.md) — Dashboard panel explanations
- [Roadmap](docs/ROADMAP.md) — Future enhancements and product vision

---

## High-Level System Architecture

```mermaid
flowchart TB
    subgraph EKS["☸️ EKS Cluster (Custom AMI — Linux 6.12.0 + sched_ext)"]
        direction TB
        
        subgraph NODE["Node (m5.xlarge, Amazon Linux 2023)"]
            direction LR
            
            subgraph KERNEL["🐧 Kernel Space (sched_ext)"]
                BPF["SCX_MUS\neBPF Scheduler\n(main.bpf.c)"]
                BPFMAP["/sys/fs/bpf/\nhigh_prio_cgroups\n(BPF_MAP_TYPE_HASH)"]
            end
            
            subgraph QUACK["⚡ QUACK Service (Go DaemonSet)"]
                COLLECTOR["Metrics\nCollector\n(collector/collector.go)"]
                LOCALSTORE["In-Memory\nMetrics Store\n(splunk/local_querier.go)"]
                ENGINE["AI Decision\nEngine\n(engine/engine.go)"]
                SAFETY["Safety\nController\n(engine/safety.go)"]
                UPDATER["BPF Map\nWriter\n(updater/)"]
                API["REST API\n:8080\n(api/server.go)"]
                MCP["MCP Server\n:8081\n(mcp/)"]
            end
            
            subgraph SCHEDULER["🔧 SCX_MUS DaemonSet"]
                RUNNER["runner.c\n(BPF loader)"]
            end
            
            subgraph WORKLOADS["📦 Application Workloads (default namespace)"]
                REDIS["redis-target\n(latency-sensitive)"]
                STRESS["stress-noise\n(noisy neighbor, 4 cores)"]
                NGINX["nginx-api\n(HTTP workload)"]
                GRPC["grpc-service\n(gRPC workload)"]
                LOADGEN["load-generator\n(traffic driver)"]
            end
        end
    end

    subgraph SPLUNK["☁️ Splunk Platform (Local Enterprise + ngrok)"]
        direction TB
        HEC["HEC Endpoint\nport 8088\n(/services/collector)"]
        INDEX["scx_mus_metrics\nIndex"]
        AITK["AI Toolkit (AITK)\nRandomForest Model\n(scx_mus_prioritizer)"]
        DASHBOARD["Real-time Dashboard\nscx_mus_dashboard"]
        SEARCHAPI["Search API\nport 8089\n(SPL queries)"]
    end

    subgraph K8SAPI["📊 Kubernetes Control Plane"]
        METRICSSERVER["metrics-server\n(CPU/Memory per pod)"]
        APISERVER["kube-apiserver\n(pod metadata, cgroup IDs)"]
    end

    %% Data Collection Flow (Steps 1-3)
    METRICSSERVER -->|"① Read pod CPU/memory\nevery 10s\n(collector/kubernetes.go)"| COLLECTOR
    APISERVER -->|"② Get pod metadata\ncgroup IDs, labels"| COLLECTOR
    COLLECTOR -->|"③a Store in memory\n(last 500 snapshots)"| LOCALSTORE
    COLLECTOR -->|"③b Send via ngrok\n(HEC JSON payload)"| HEC

    %% AI Decision Flow (Steps 4-7)
    LOCALSTORE -->|"④ Feed 4 feature signals\n(MetricsWindow)"| ENGINE
    ENGINE -->|"⑤ Score pods\n(local or aitk mode)"| SAFETY
    SAFETY -->|"⑥ Validate decision\n(rate limit, cooldown,\nstale data check)"| UPDATER
    UPDATER -->|"⑦ Write cgroup ID\n(bpf syscall)"| BPFMAP

    %% Kernel Scheduling (Step 8)
    BPFMAP -->|"⑧ Read on EVERY\nscheduling decision\n(thousands/sec)"| BPF
    BPF -->|"4x CPU weight\n(slower vruntime)"| REDIS
    BPF -->|"normal weight"| STRESS

    %% SCX_MUS loader
    RUNNER -->|"Loads BPF program\npins map at\n/sys/fs/bpf/"| BPF

    %% Splunk Internal Flow
    HEC --> INDEX
    INDEX --> DASHBOARD
    INDEX --> AITK
    AITK -.->|"AITK mode:\npredict via SPL\n| apply scx_mus_prioritizer"| SEARCHAPI
    SEARCHAPI -.->|"(requires port 8089\nreachable from EKS)"| ENGINE

    %% Load generation
    LOADGEN -->|"HTTP/gRPC traffic"| NGINX
    LOADGEN -->|"HTTP/gRPC traffic"| GRPC

    %% MCP queries
    MCP -.->|"Natural language:\n'Why redis?'"| ENGINE

    %% Styling
    style EKS fill:#232f3e,color:#fff
    style KERNEL fill:#1a1a2e,color:#fff
    style QUACK fill:#1565c0,color:#fff
    style SCHEDULER fill:#4a148c,color:#fff
    style WORKLOADS fill:#37474f,color:#fff
    style SPLUNK fill:#65a637,color:#fff
    style K8SAPI fill:#e65100,color:#fff
```

---

## Detailed Data Flow

### Step-by-Step Pipeline

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                    EKS Node (kernel 6.12.0 + sched_ext)                     │
│                                                                             │
│  ┌──────────────────────────────────────────────────────────────────────┐   │
│  │                    QUACK Service (Go DaemonSet)                       │   │
│  │                                                                      │   │
│  │  ┌─────────────────┐                                                │   │
│  │  │ Metrics Collector│  ← Reads from K8s metrics-server every 10s    │   │
│  │  │ collector.go     │  ← Reads pod CPU (millicores), memory (bytes) │   │
│  │  │                  │  ← Reads cgroup IDs from /proc/<pid>/cgroup   │   │
│  │  └────────┬─────────┘                                                │   │
│  │           │                                                          │   │
│  │           ├──────────────────────────────────────┐                   │   │
│  │           ▼                                      ▼                   │   │
│  │  ┌─────────────────┐                   ┌─────────────────┐          │   │
│  │  │ Local Memory     │                   │ Splunk HEC      │          │   │
│  │  │ Store            │                   │ (via ngrok)     │          │   │
│  │  │                  │                   │                 │          │   │
│  │  │ • 500 snapshots  │                   │ Sourcetypes:    │          │   │
│  │  │ • ~5 min window  │                   │ • scx_mus:pod_  │          │   │
│  │  │ • Per-pod metrics│                   │   metrics       │          │   │
│  │  │ • O(1) read      │                   │ • scx_mus:      │          │   │
│  │  └────────┬─────────┘                   │   decision      │          │   │
│  │           │                             │ • scx_mus:      │          │   │
│  │           ▼                             │   scheduler     │          │   │
│  │  ┌─────────────────┐                   └─────────────────┘          │   │
│  │  │ AI Decision      │                                                │   │
│  │  │ Engine           │  ← Runs every DECISION_INTERVAL (30s)         │   │
│  │  │                  │                                                │   │
│  │  │ Modes:           │                                                │   │
│  │  │ • local: Go code │  ← Weighted formula (see Scoring Signals)     │   │
│  │  │ • aitk: Splunk   │  ← Calls | apply scx_mus_prioritizer         │   │
│  │  │   ML model       │                                                │   │
│  │  └────────┬─────────┘                                                │   │
│  │           │                                                          │   │
│  │           ▼                                                          │   │
│  │  ┌─────────────────┐                                                │   │
│  │  │ Safety Controller│  ← Max 10 changes/hour                        │   │
│  │  │ safety.go        │  ← 60s cooldown between changes               │   │
│  │  │                  │  ← Stale data detection (2 min timeout)       │   │
│  │  │                  │  ← Confidence threshold check (>0.5)          │   │
│  │  └────────┬─────────┘                                                │   │
│  │           │                                                          │   │
│  │           ▼                                                          │   │
│  │  ┌─────────────────┐                                                │   │
│  │  │ BPF Map Writer   │  ← Writes winning pod's cgroup ID            │   │
│  │  │ updater/         │  ← Uses bpf() syscall                         │   │
│  │  │                  │  ← Map: /sys/fs/bpf/high_prio_cgroups         │   │
│  │  └────────┬─────────┘                                                │   │
│  │           │                                                          │   │
│  └───────────┼──────────────────────────────────────────────────────────┘   │
│              │                                                              │
│              ▼                                                              │
│  ┌──────────────────────────────────────────────────────────────────────┐   │
│  │                    KERNEL (sched_ext — SCX_MUS)                       │   │
│  │                                                                      │   │
│  │  On EVERY scheduling decision (thousands of times per second):       │   │
│  │                                                                      │   │
│  │  1. Task becomes runnable                                            │   │
│  │  2. Scheduler checks: is task's cgroup in high_prio_cgroups map?     │   │
│  │  3. YES → accumulate vruntime 4x SLOWER (gets scheduled 4x more)    │   │
│  │     NO  → normal vruntime accumulation                               │   │
│  │  4. Task with LOWEST vruntime runs next                              │   │
│  │                                                                      │   │
│  │  Result: Prioritized pod gets ~80% of CPU during contention          │   │
│  │  Fallback: If SCX_MUS exits, kernel reverts to CFS automatically     │   │
│  │                                                                      │   │
│  └──────────────────────────────────────────────────────────────────────┘   │
│                                                                             │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## Splunk Integration Details

### How QUACK Interacts with Splunk

```mermaid
flowchart LR
    subgraph QUACK["QUACK Service"]
        C["Collector"]
        E["Engine"]
        L["Logger"]
    end

    subgraph NGROK["ngrok Tunnel"]
        T["HTTPS tunnel\n(free tier: 1 port)"]
    end

    subgraph SPLUNK["Splunk Enterprise"]
        HEC["HEC :8088\n/services/collector"]
        IDX["scx_mus_metrics index"]
        SEARCH["Search :8089\n(SPL queries)"]
        AITK["AITK Model\nscx_mus_prioritizer"]
        DASH["Dashboard\nscx_mus_dashboard"]
    end

    C -->|"POST JSON events\nAuth: Splunk <token>\nContent-Type: application/json"| T
    L -->|"POST decision logs\nsourcetype=scx_mus:decision"| T
    T -->|"Forward to :8088"| HEC
    HEC --> IDX
    IDX --> DASH
    IDX --> SEARCH
    SEARCH --> AITK

    AITK -.->|"AITK mode only\n(needs port 8089\nreachable)"| E

    style QUACK fill:#1565c0,color:#fff
    style SPLUNK fill:#65a637,color:#fff
    style NGROK fill:#f57c00,color:#fff
```

### Splunk Sourcetypes

| Sourcetype | Description | Key Fields | Sent By |
|-----------|-------------|------------|---------|
| `scx_mus:pod_metrics` | Per-pod CPU/memory/network metrics | `pod_name`, `cpu_usage_pct`, `memory_bytes`, `net_bytes_in`, `net_bytes_out`, `latency_p95_ms`, `cgroup_id` | Collector (every 10s) |
| `scx_mus:decision` | AI priority decisions with reasoning | `scoring_mode`, `selected_pods`, `confidence_score`, `reasoning`, `applied`, `signals` | Engine (every 30s) |
| `scx_mus:scheduler` | Kernel scheduler stats (stub — see [Roadmap](docs/ROADMAP.md#future-vision)) | `dispatch_latency_us`, `queue_depth`, `vruntime_dist` | Collector (every 10s) |

### HEC Event Format

```json
{
  "time": 1716912000,
  "host": "ip-10-0-10-82.us-east-2.compute.internal",
  "source": "quack-service",
  "sourcetype": "scx_mus:pod_metrics",
  "index": "scx_mus_metrics",
  "event": {
    "pod_name": "redis-target-68c6db85f4-gsmpr",
    "namespace": "default",
    "node_name": "ip-10-0-10-82",
    "cpu_usage_pct": 2.5,
    "memory_bytes": 4194304,
    "net_bytes_in": 128000,
    "net_bytes_out": 256000,
    "latency_p95_ms": 0.67,
    "cgroup_id": 4532
  }
}
```

### Decision Event Format

```json
{
  "sourcetype": "scx_mus:decision",
  "event": {
    "scoring_mode": "local",
    "confidence_score": 0.94,
    "applied": true,
    "reasoning": "redis-target shows high request latency degradation under CPU contention",
    "selected_pods": [
      {
        "pod_name": "redis-target-68c6db85f4-gsmpr",
        "score": 0.94,
        "cgroup_id": 4532
      }
    ],
    "signals": {
      "latency_score": 0.8,
      "cpu_score": 0.6,
      "network_score": 0.3,
      "request_lat_score": 0.9
    }
  }
}
```

### Splunk Dashboard Queries (Key Panels)

See [docs/splunk_dashboard.md](docs/splunk_dashboard.md) for full panel explanations.

| Panel | SPL Query |
|-------|-----------|
| System Status | `index=scx_mus_metrics earliest=-15m \| stats count` |
| Currently Prioritized Pod | `index=scx_mus_metrics sourcetype="scx_mus:decision" applied=true \| head 1` |
| AI Decision Timeline | `index=scx_mus_metrics sourcetype="scx_mus:decision" applied=true \| timechart count by pod` |
| CPU Contention | `index=scx_mus_metrics sourcetype="scx_mus:pod_metrics" \| timechart avg(cpu_usage_pct) by pod_name` |

---

## AI Model Integration

### Dual-Mode Scoring Architecture

```mermaid
flowchart TD
    METRICS["MetricsWindow\n(last 500 snapshots)"]
    
    METRICS --> EXTRACT["Feature Extraction\n(engine/scorer_aitk.go)"]
    
    EXTRACT --> MODE{SCORING_MODE?}
    
    MODE -->|"local"| LOCAL["Local Weighted Scorer\n(engine/scorer_local.go)\n\nGo code, no external deps"]
    MODE -->|"aitk"| AITK["AITK Scorer\n(engine/scorer_aitk.go)\n\nCalls Splunk Search API"]
    
    LOCAL --> SCORES["ScoredContainer[]\nsorted by TotalScore"]
    AITK --> SCORES
    
    SCORES --> SAFETY["Safety Controller\nValidate + Apply"]

    style LOCAL fill:#2196F3,color:#fff
    style AITK fill:#65a637,color:#fff
```

### AI Scoring Signals (4 Features)

| # | Signal | Source | Computation | Weight (local mode) |
|---|--------|--------|-------------|---------------------|
| 1 | `dispatch_latency_trend` | Scheduler snapshots | Slope of dispatch latency over time window. Positive = getting worse. | 30% |
| 2 | `cpu_usage_ratio` | metrics-server | `cpu_usage_millicores / cpu_limit_millicores`. Closer to 1.0 = saturated. | 25% |
| 3 | `network_traffic_anomaly` | Pod metrics | Z-score of current network bytes vs historical mean. High = unusual traffic. | 20% |
| 4 | `request_latency_degradation` | Pod metrics | `current_P95 / historical_avg_P95`. Above 1.0 = degrading. | 25% |

### AITK Model Details

| Property | Value |
|----------|-------|
| Algorithm | RandomForestClassifier |
| Training data | 242 samples from live EKS cluster ([evaluation/datasets/aitk_training_combined.csv](evaluation/datasets/aitk_training_combined.csv)) |
| Classes | `priority=0` (normal, 125 samples), `priority=1` (needs priority, 117 samples) |
| Model name | `scx_mus_prioritizer` |
| Training command | `\| inputlookup aitk_training_combined.csv \| fit RandomForestClassifier priority from dispatch_latency_trend cpu_usage_ratio network_traffic_anomaly request_latency_degradation into scx_mus_prioritizer` |
| Prediction command | `\| makeresults \| eval ... \| apply scx_mus_prioritizer` |
| Retraining | Manual (see [Roadmap](docs/ROADMAP.md) for auto-retraining plans) |

### Local Scorer vs AITK Scorer

| Aspect | Local Scorer | AITK Scorer |
|--------|-------------|-------------|
| Implementation | `engine/scorer_local.go` | `engine/scorer_aitk.go` |
| Dependencies | None (pure Go) | Splunk Search API (port 8089) |
| Latency | <1ms | ~200ms (network round-trip) |
| Accuracy | Good (hand-tuned weights) | Better (trained on real data) |
| Availability | Always works | Requires Splunk reachable |
| Fallback | N/A | Falls back to local if unreachable |
| When to use | Free ngrok (1 tunnel), dev/testing | Production with Splunk Cloud |

---

## Service Interaction Map

### Component Communication

```
┌─────────────────────────────────────────────────────────────────────────┐
│                              EKS Cluster                                │
│                                                                         │
│  ┌─────────────┐         ┌─────────────┐         ┌─────────────┐       │
│  │ kube-apiserver│◄───────│ metrics-    │         │ CoreDNS     │       │
│  │             │         │ server      │         │             │       │
│  └──────┬──────┘         └──────┬──────┘         └─────────────┘       │
│         │                       │                                       │
│         │ Pod metadata          │ CPU/Memory                            │
│         ▼                       ▼                                       │
│  ┌──────────────────────────────────────┐                               │
│  │         QUACK Service (DaemonSet)     │                               │
│  │                                      │                               │
│  │  :8080 → REST API (GET /decisions)   │                               │
│  │  :8081 → MCP Server (AI Assistant)   │                               │
│  │                                      │                               │
│  │  Reads: metrics-server, pod cgroups  │                               │
│  │  Writes: BPF map, Splunk HEC         │                               │
│  └──────────────┬───────────────────────┘                               │
│                 │                                                        │
│         ┌───────┼───────────────────────┐                               │
│         │       │                       │                               │
│         ▼       ▼                       ▼                               │
│  ┌───────────┐ ┌───────────────┐ ┌──────────────┐                      │
│  │ SCX_MUS   │ │ Splunk HEC    │ │ Decision Log │                      │
│  │ BPF Map   │ │ (via ngrok)   │ │ (stdout)     │                      │
│  │           │ │               │ │              │                      │
│  │ kernel    │ │ Dashboard +   │ │ kubectl logs │                      │
│  │ scheduler │ │ AITK training │ │              │                      │
│  └───────────┘ └───────────────┘ └──────────────┘                      │
│                                                                         │
│  ┌───────────────────────────────────────────────────────────────────┐  │
│  │                    Application Workloads                           │  │
│  │                                                                   │  │
│  │  redis-target ←──── memtier_benchmark (external traffic)          │  │
│  │  nginx-api    ←──── load-generator (internal traffic)             │  │
│  │  grpc-service ←──── load-generator (internal traffic)             │  │
│  │  stress-noise       (CPU burn, no inbound traffic)                │  │
│  │                                                                   │  │
│  └───────────────────────────────────────────────────────────────────┘  │
│                                                                         │
└─────────────────────────────────────────────────────────────────────────┘
          │
          │ ngrok HTTPS tunnel (port 8088 only)
          ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                    Splunk Enterprise (Mac localhost)                     │
│                                                                         │
│  :8000 → Splunk Web (Dashboard UI)                                      │
│  :8088 → HEC (receives metrics from EKS via ngrok)                      │
│  :8089 → Search API (AITK model predictions, SPL queries)               │
│                                                                         │
│  Apps installed:                                                        │
│  • scx_mus_app (custom dashboard + lookups)                             │
│  • Splunk AI Toolkit 5.7.3 (fit/apply commands)                         │
│  • Python for Scientific Computing (ML runtime)                         │
│                                                                         │
└─────────────────────────────────────────────────────────────────────────┘
```

---

## BPF Map Bridge — How AI Talks to the Kernel

This is the core innovation. See [docs/build-deploy-guide.md](docs/build-deploy-guide.md#how-the-ai-talks-to-the-kernel-bpf-map) for full details.

```
┌──────────────────┐         ┌─────────────────────────────┐
│  QUACK Service   │         │  Kernel (SCX_MUS scheduler) │
│  (userspace Go)  │         │  (BPF program in kernel)    │
│                  │  write   │                             │
│  AI decides pod  │────────▶│  /sys/fs/bpf/               │
│  needs priority  │         │  high_prio_cgroups          │
│                  │         │                             │
└──────────────────┘         │  On every scheduling        │
                             │  decision, checks:          │
                             │  "Is this task's cgroup     │
                             │   in the map?"              │
                             │                             │
                             │  YES → 4x CPU weight        │
                             │       (vruntime * 0.25)     │
                             │  NO  → normal weight        │
                             │       (vruntime * 1.0)      │
                             └─────────────────────────────┘
```

### Why BPF Map (not cgroups, not pod annotations)?

| Approach | Latency to effect | Wastes CPU? | Requires restart? |
|----------|-------------------|-------------|-------------------|
| **BPF Map (QUACK)** | **Microseconds** | **No** | **No** |
| Kubernetes resource limits | N/A (static) | Yes (hard caps) | Yes (pod restart) |
| cgroup CPU shares | Seconds | Yes (reserves even when idle) | No |
| Pod priority classes | Minutes (rescheduling) | No | Yes (eviction + restart) |

---

## Safety Controller

See [engine/safety.go](engine/safety.go) for implementation.

```mermaid
flowchart TD
    DECISION["New Priority Decision"]
    
    DECISION --> STALE{"Metrics fresh?\n(< 2 min old)"}
    STALE -->|No| SAFE["SAFE MODE\n(no changes)"]
    STALE -->|Yes| CONFIDENCE{"Confidence\n> threshold?"}
    
    CONFIDENCE -->|No| SKIP["SKIP\n(low confidence)"]
    CONFIDENCE -->|Yes| COOLDOWN{"Cooldown\nelapsed?\n(60s since last)"}
    
    COOLDOWN -->|No| WAIT["WAIT\n(in cooldown)"]
    COOLDOWN -->|Yes| RATELIMIT{"Changes this hour\n< max (10)?"}
    
    RATELIMIT -->|No| BLOCK["BLOCKED\n(rate limited)"]
    RATELIMIT -->|Yes| APPLY["✅ APPLY\n(write to BPF map)"]

    style APPLY fill:#65a637,color:#fff
    style SAFE fill:#d93f3c,color:#fff
    style BLOCK fill:#d93f3c,color:#fff
```

---

## Infrastructure & Deployment

See [docs/build-deploy-guide.md](docs/build-deploy-guide.md) for complete deployment steps.

### Key Infrastructure Decisions

| Decision | Rationale |
|----------|-----------|
| **Self-managed ASG** (not EKS managed node group) | EKS managed nodes don't support custom AMIs with custom kernels |
| **Custom AMI** (kernel 6.12 + sched_ext + ENA) | No cloud provider ships kernel 6.12 with sched_ext enabled |
| **DaemonSet deployment** | One QUACK instance per node; each reads local metrics and writes to local BPF map |
| **ngrok tunnel** | Free tier: 1 HTTPS tunnel to expose Splunk HEC from Mac to EKS |
| **In-memory metrics store** | Avoids needing 2nd ngrok tunnel for Splunk Search API (port 8089) |
| **ECR for container images** | Private registry, same region as EKS, no rate limits |

### Build & Push Pipeline

```
Mac (Apple Silicon)
    │
    │  docker build --platform linux/amd64
    │  (MUST cross-compile for x86_64 EKS nodes)
    ▼
ECR: 340341089363.dkr.ecr.us-east-2.amazonaws.com/scx-mus:latest
    │
    │  DaemonSet pulls image
    ▼
EKS Node (x86_64, kernel 6.12.0)
    │
    │  runner loads BPF program
    ▼
Kernel: sched_ext active, SCX_MUS running
```

---

## Technology Stack

| Layer | Technology | File Reference |
|-------|-----------|----------------|
| Kernel scheduler | Linux 6.12, sched_ext, eBPF (BPF CO-RE) | `scheduler/bpf/main.bpf.c` |
| BPF loader | C, libbpf | `scheduler/bpf/runner.c` |
| Kernel types | vmlinux.h (121K lines, from kernel BTF) | `scheduler/bpf/vmlinux.h` |
| AI service | Go 1.22 | `main.go`, `engine/`, `collector/` |
| Metrics collection | Kubernetes metrics-server API | `collector/kubernetes.go` |
| Decision engine | Dual-mode scorer (local + AITK) | `engine/scorer_local.go`, `engine/scorer_aitk.go` |
| Safety controller | Rate limiting, cooldown, stale detection | `engine/safety.go` |
| Splunk integration | HEC client, AITK client | `splunk/hec.go`, `splunk/aitk.go` |
| MCP server | Model Context Protocol for AI Assistant | `mcp/` |
| REST API | Standard Go net/http | `api/server.go` |
| Infrastructure | Terraform, AWS EKS, ECR, custom AMI | `infra/` |
| Observability | Splunk Enterprise, custom dashboard | `splunk-app/` |
| ML training | Splunk AI Toolkit (RandomForest) | Splunk SPL commands |
| Benchmarking | memtier_benchmark, Python analysis | `evaluation/` |

---

## Performance Characteristics

| Metric | Value | Notes |
|--------|-------|-------|
| Metrics collection interval | 10 seconds | Configurable via `METRICS_INTERVAL` |
| Decision interval | 30 seconds | Configurable via `DECISION_INTERVAL` |
| Time from decision to kernel effect | **< 1 microsecond** | BPF map write + next scheduling decision |
| BPF map lookup overhead | **O(1)** | Hash table in kernel memory |
| QUACK service CPU usage | ~6m per pod | Minimal overhead |
| QUACK service memory | ~8Mi per pod | In-memory store: 500 snapshots |
| Safety: max changes/hour | 10 | Prevents oscillation |
| Safety: cooldown period | 60 seconds | Min time between changes |
| Safety: stale data timeout | 2 minutes | Enters safe mode if no fresh data |

---

## References

| Document | Description |
|----------|-------------|
| [docs/build-deploy-guide.md](docs/build-deploy-guide.md) | Complete build, deploy, and troubleshooting guide |
| [docs/demo-script.md](docs/demo-script.md) | Hackathon presentation script with timing |
| [docs/ai-decision-engine.md](docs/ai-decision-engine.md) | AI scoring algorithm details |
| [docs/splunk_dashboard.md](docs/splunk_dashboard.md) | Dashboard panel explanations and talking points |
| [docs/sched-ext-landscape.md](docs/sched-ext-landscape.md) | sched_ext ecosystem overview |
| [docs/kernel-6.12-ami-guide.md](docs/kernel-6.12-ami-guide.md) | Custom kernel AMI build process |
| [docs/obi-setup.md](docs/obi-setup.md) | Splunk OBI integration notes |
| [docs/ROADMAP.md](docs/ROADMAP.md) | Future vision and product roadmap |
| [docs/wow-factor.md](docs/wow-factor.md) | What makes QUACK unique |
| [evaluation/scheduler_analysis.ipynb](evaluation/scheduler_analysis.ipynb) | Benchmark analysis notebook |
