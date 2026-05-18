# 🦆 QUACK — Quick Unified AI Container Kernel scheduler

**Built by Alex 🦆 for the Splunk AI Hackathon 2025**

QUACK is an AI-powered container scheduling system that combines Splunk's AI platform with eBPF kernel-level actuation. It extends the [SCX_MUS](https://github.com/patos-ufscar/Hackathon-eBPF-2025) scheduler with automated, intelligent container prioritization — no manual intervention, no pod restarts, sub-second response.

```mermaid
flowchart LR
    SCHED["eBPF Scheduler"] -->|"① Observe"| COLLECT["Metrics Collector"]
    COLLECT -->|"② Store"| SPLUNK["Splunk"]
    SPLUNK -->|"③ Train"| AITK["AITK Model"]
    AITK -->|"④ Score"| ENGINE["AI Engine"]
    ENGINE -->|"⑤ Decide"| UPDATE["Priority Updater"]
    UPDATE -->|"⑥ Act (< 1s)"| SCHED
```

## What it does

1. **Observes** — Collects kernel scheduler metrics (dispatch latency, vruntime) and Kubernetes pod metrics (CPU, network, latency)
2. **Stores** — Sends all metrics to Splunk via HEC in ML-ready format
3. **Trains** — Splunk AITK trains a RandomForest model on historical data
4. **Decides** — AI engine scores containers and picks which one needs priority
5. **Acts** — Updates the eBPF scheduler's priority map in < 1 second
6. **Explains** — Operators ask "Why?" via Splunk AI Assistant (MCP)

## Project Structure

```
├── main.go                    # QUACK entry point (AI Priority Service)
├── config/                    # Configuration from environment variables
├── models/                    # Data models (metrics, decisions, AITK, MCP)
├── splunk/                    # Splunk HEC, query, and AITK clients
├── collector/                 # Metrics collection (scheduler + K8s)
├── engine/                    # AI decision engine (dual-mode scoring)
├── updater/                   # BPF priority map updater
├── api/                       # REST API (GET /decisions)
├── mcp/                       # Splunk MCP Server integration
├── scheduler/                 # SCX_MUS eBPF scheduler (from original project)
│   ├── bpf/main.bpf.c        #   Kernel scheduler (sched_ext)
│   ├── bpf/runner.c           #   BPF loader/runner
│   └── main.go               #   Original TUI agent (replaced by QUACK)
├── splunk-app/                # Installable Splunk App (dashboard + configs)
├── manifests/                 # Kubernetes test workloads (Redis + stress-ng)
├── evaluation/                # Benchmarks and performance analysis
├── writeups/                  # Technical writeups on the system
├── docs/                      # Architecture diagrams and guides
└── images/                    # Project images
```

## Quick Start

### Prerequisites

- Linux kernel with sched_ext support (6.12+)
- Kubernetes cluster with metrics-server
- Splunk Enterprise or Cloud with HEC enabled
- Splunk AI Toolkit (AITK) installed
- Go 1.21+
- clang/llvm (for BPF compilation)

### 1. Deploy the eBPF Scheduler

```bash
cd scheduler/bpf
# Compile the BPF scheduler
clang -O2 -target bpf -c main.bpf.c -o main.bpf.o

# Compile and run the runner
gcc -o runner runner.c -lbpf
sudo ./runner
```

### 2. Deploy test workloads

```bash
kubectl apply -f manifests/redis.yaml
kubectl apply -f manifests/stress-noise.yaml
```

### 3. Configure and run QUACK

```bash
export SPLUNK_HEC_URL="https://your-splunk:8088/services/collector"
export SPLUNK_HEC_TOKEN="your-hec-token"
export SPLUNK_SEARCH_URL="https://your-splunk:8089"
export SCORING_MODE="local"  # or "aitk" for Splunk-trained model

go build -o quack .
sudo ./quack
```

### 4. Install the Splunk App

```bash
tar -czf quack-splunk-app.tar.gz splunk-app/
# Upload to Splunk via UI: Apps → Install app from file
```

### 5. Train the AITK model (after collecting data)

Run the saved search "SCX_MUS Train Prioritization Model" in Splunk, then switch to AITK mode:

```bash
export SCORING_MODE="aitk"
export AITK_MODEL_ENDPOINT="https://your-splunk:8089"
```

## Splunk AI Capabilities Used

| Capability | How QUACK uses it |
|---|---|
| **AI Toolkit (AITK)** | Trains the prioritization model using `fit RandomForestClassifier` |
| **DSDL** | Supports deep learning models via TensorFlow/PyTorch containers |
| **MCP Server** | Exposes decisions for natural language queries via AI Assistant |
| **OBI** | Complements custom metrics with zero-code eBPF trace collection |
| **HEC** | Ingests all metrics and decision logs |

## API Endpoints

| Endpoint | Description |
|---|---|
| `GET :8080/decisions` | Last 10 AI decisions |
| `GET :8081/mcp/resources/current-state` | Current prioritization state |
| `POST :8081/mcp/tools/explain_decision` | Explain a specific decision |
| `POST :8081/mcp/tools/get_model_info` | Current model info |

## Environment Variables

| Variable | Default | Description |
|---|---|---|
| `SPLUNK_HEC_URL` | (required) | Splunk HEC endpoint |
| `SPLUNK_HEC_TOKEN` | (required) | HEC authentication token |
| `SPLUNK_SEARCH_URL` | (required) | Splunk REST API URL |
| `SCORING_MODE` | `local` | `local` or `aitk` |
| `DECISION_INTERVAL` | `30s` | How often to make decisions |
| `CONFIDENCE_THRESHOLD` | `0.5` | Minimum confidence to act |
| `COOLDOWN_PERIOD` | `60s` | Min time between changes |
| `MAX_CHANGES_PER_HOUR` | `10` | Rate limit |
| `MCP_ENABLED` | `true` | Enable MCP server |

## Credits

- **Original SCX_MUS project**: [patos-ufscar/Hackathon-eBPF-2025](https://github.com/patos-ufscar/Hackathon-eBPF-2025)
- **Team PATOS** 🦆: Luiz Otávio, Lucas Cardoso, Oliver Miyar Ugarte, Rodrigo Coffani
- **QUACK extension**: Built by Alex for the Splunk AI Hackathon 2025

## License

MIT — See [LICENSE](LICENSE)
