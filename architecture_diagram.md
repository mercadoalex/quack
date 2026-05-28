# 🦆 QUACK Architecture Diagram

## Quick Unified AI Container Kernel Scheduler

```mermaid
flowchart TB
    subgraph EKS["☸️ EKS Cluster (Kernel 6.12 + sched_ext)"]
        direction TB
        
        subgraph NODE["Node (Custom AMI - Linux 6.12.0)"]
            direction LR
            
            subgraph KERNEL["🐧 Kernel Space"]
                BPF["SCX_MUS\neBPF Scheduler"]
                BPFMAP["/sys/fs/bpf/\nhigh_prio_cgroups"]
            end
            
            subgraph USERSPACE["⚡ User Space (QUACK Service)"]
                COLLECTOR["Metrics\nCollector\n(every 10s)"]
                LOCALSTORE["In-Memory\nMetrics Store"]
                ENGINE["AI Decision\nEngine"]
                SAFETY["Safety\nController"]
                UPDATER["BPF Map\nWriter"]
            end
            
            subgraph WORKLOADS["📦 Workloads"]
                REDIS["redis-target\n(latency-sensitive)"]
                STRESS["stress-noise\n(noisy neighbor)"]
                NGINX["nginx-api"]
                GRPC["grpc-service"]
            end
        end
    end

    subgraph SPLUNK["☁️ Splunk Platform"]
        direction LR
        HEC["HEC\n(port 8088)"]
        INDEX["scx_mus_metrics\nIndex"]
        AITK["AI Toolkit\nRandomForest Model"]
        DASHBOARD["Real-time\nDashboard"]
    end

    subgraph METRICS["📊 Kubernetes"]
        METRICSSERVER["metrics-server\n(CPU/Memory)"]
    end

    %% Data Collection Flow
    METRICSSERVER -->|"① Read pod metrics"| COLLECTOR
    COLLECTOR -->|"② Store locally"| LOCALSTORE
    COLLECTOR -->|"③ Send via ngrok"| HEC

    %% AI Decision Flow
    LOCALSTORE -->|"④ Feed features"| ENGINE
    ENGINE -->|"⑤ Score pods\n(4 signals)"| SAFETY
    SAFETY -->|"⑥ Validate\n(rate limit, cooldown)"| UPDATER
    UPDATER -->|"⑦ Write cgroup ID"| BPFMAP

    %% Kernel Scheduling
    BPFMAP -->|"⑧ Read on every\nscheduling decision"| BPF
    BPF -->|"4x CPU weight"| REDIS
    BPF -->|"normal weight"| STRESS

    %% Splunk Flow
    HEC --> INDEX
    INDEX --> DASHBOARD
    INDEX --> AITK

    %% Styling
    style EKS fill:#232f3e,color:#fff
    style KERNEL fill:#1a1a2e,color:#fff
    style USERSPACE fill:#2196F3,color:#fff
    style WORKLOADS fill:#37474f,color:#fff
    style SPLUNK fill:#65a637,color:#fff
    style METRICS fill:#ff9800,color:#fff
```

---

## Data Flow Summary

```
┌─────────────────────────────────────────────────────────────────────────┐
│                         EKS Node (kernel 6.12)                          │
│                                                                         │
│  ┌─────────────┐     ┌──────────────────┐     ┌──────────────────┐     │
│  │  Collector  │────▶│ Local Memory Store│────▶│  Decision Engine │     │
│  │ (every 10s) │     └────────┬─────────┘     │  (4 signals)     │     │
│  └──────┬──────┘              │               └────────┬─────────┘     │
│         │                     │                        │               │
│         │                     │               ┌────────▼─────────┐     │
│         │                     │               │ Safety Controller │     │
│         │                     │               │ (10/hr, 60s cool) │     │
│         │                     │               └────────┬─────────┘     │
│         │                     │                        │               │
│         ▼                     │               ┌────────▼─────────┐     │
│  ┌─────────────┐              │               │  BPF Map Writer  │     │
│  │  Splunk HEC │              │               └────────┬─────────┘     │
│  │  (dashboard)│              │                        │               │
│  └──────┬──────┘              │               ┌────────▼─────────┐     │
│         │                     │               │ /sys/fs/bpf/     │     │
│         │                     │               │ high_prio_cgroups│     │
│         │                     │               └────────┬─────────┘     │
│         │                     │                        │               │
│         │                     │               ┌────────▼─────────┐     │
│         │                     │               │  SCX_MUS Kernel  │     │
│         │                     │               │  Scheduler       │     │
│         │                     │               │  (4x vruntime)   │     │
│         │                     │               └──────────────────┘     │
│         │                     │                                         │
└─────────┼─────────────────────┼─────────────────────────────────────────┘
          │ ngrok tunnel        │
          ▼                     │
   ┌─────────────┐             │
   │   Splunk    │             │
   │  Dashboard  │             │
   │  + AITK     │             │
   └─────────────┘             │
```

---

## AI Scoring Signals

| Signal | What It Measures | Weight |
|--------|-----------------|--------|
| `dispatch_latency_trend` | Is scheduling getting slower for this pod? | 30% |
| `cpu_usage_ratio` | How saturated is the pod's CPU allocation? | 25% |
| `network_traffic_anomaly` | Unusual traffic patterns (z-score)? | 20% |
| `request_latency_degradation` | Is response time getting worse (P95 ratio)? | 25% |

---

## Key Design Decisions

| Decision | Rationale |
|----------|-----------|
| **sched_ext over cgroups** | Cgroups waste CPU with hard limits. sched_ext is proportional — priority only matters during contention. |
| **BPF map as bridge** | O(1) hash lookup in kernel memory. Zero overhead. Changes take effect on the next scheduling decision (microseconds). |
| **Local scorer + AITK** | Local scorer works without network. AITK provides ML-trained predictions when Splunk Search API is reachable. |
| **Safety controller** | Rate limiting (10 changes/hour), cooldown (60s), stale data detection. Prevents oscillation. |
| **DaemonSet deployment** | One QUACK instance per node. Each reads local metrics and writes to the local BPF map. No cross-node coordination needed. |

---

## Technology Stack

| Layer | Technology |
|-------|-----------|
| Kernel | Linux 6.12, sched_ext, eBPF (BPF CO-RE) |
| Scheduler | Custom SCX_MUS (C + BPF), vmlinux.h from kernel BTF |
| AI/ML | Splunk AI Toolkit (RandomForest), local weighted scorer (Go) |
| Observability | Splunk HEC, custom dashboard, decision logging |
| Infrastructure | AWS EKS, Terraform, custom AMI (kernel 6.12), ECR |
| Application | Go 1.22, BPF/C, libbpf |
| Networking | ngrok (HEC tunnel), Kubernetes metrics-server |
