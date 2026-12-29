# 🦆 QUACK — Quick Unified AI Container Kernel scheduler

**Built by Alex 🦆 for the Splunk AI Hackathon 2026**

QUACK is an AI-powered container scheduling system that combines Splunk's AI platform with eBPF kernel-level actuation. It extends the scheduler with automated, intelligent container prioritization — no manual intervention, no pod restarts, sub-second response.

![QUACK](images/benchmark_results.png)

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

## Real-World Use Case

> **"Two or more latency-sensitive services are competing for CPU. The AI analyzes which one is suffering more and dynamically shifts priority. Watch as it switches between them based on real-time signals."**

### Example: E-Commerce Platform Under Load

Imagine a Kubernetes cluster running:
- **Redis** — session cache, needs sub-millisecond response
- **PostgreSQL** — product database, needs consistent query latency
- **Payment API** — processes transactions, latency = lost revenue
- **Batch ML pipeline** — training models, CPU-hungry but not time-critical

During a flash sale, all services spike. The default Linux scheduler (CFS) treats them equally — Redis P99 jumps from 0.5ms to 15ms, payment timeouts increase, customers abandon carts.

**With QUACK:**
- The AI detects Redis latency degrading (dispatch_latency_trend ↑)
- It sees the ML pipeline consuming 6 cores (cpu_usage_ratio = 0.95)
- The model predicts: prioritize Redis (confidence: 94%)
- sched_ext gives Redis 4x CPU weight — P99 drops back to 0.67ms
- 30 seconds later, Payment API starts suffering → AI shifts priority there
- The system continuously adapts without human intervention

### Benchmark Results (Live on EKS)

| Metric | Without QUACK (CFS) | With QUACK (sched_ext) |
|--------|---------------------|------------------------|
| Redis ops/sec | ~60,000 | **91,708** |
| Redis P50 latency | 1.2 ms | **0.383 ms** |
| Redis P99 latency | 5-10 ms | **0.671 ms** |
| Redis P99.9 latency | 15+ ms | **1.119 ms** |

*Measured with memtier_benchmark, 2 threads, 20 clients, 30s test, under 6-core CPU contention from stress-ng.*

## Architecture

For a detailed architecture diagram including data flow, design decisions, and technology stack, see [architecture_diagram.md](architecture_diagram.md).

![Architecture](images/diagramV2.png)

## Project Structure

```
├── main.go                    # QUACK entry point (AI Priority Service)
├── config/                    # Configuration from environment variables
├── models/                    # Data models (metrics, decisions, AITK, MCP)
├── splunk/                    # Splunk HEC, query, and AITK clients
├── collector/                 # Metrics collection (scheduler + K8s)
├── engine/                    # AI decision engine (dual-mode scoring)
├── neutral/                   # Neutral titanops events (mapper + emitters, off by default)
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

## Neutral titanops events

QUACK can describe each decision as a neutral titanops event
([titanops-events v0.2.0](https://github.com/mercadoalex/titanops/tree/main/shared/titanops-events), CloudEvents JSON).
The code is in `neutral/`.

| Part | Status |
|------|--------|
| Mapping from `models.Decision` to the neutral event, with `events.Check` and the secret screen | 🟡 built (code and unit tests, not run end to end) |
| Emitters `disabled` (Nop), `dryrun` (JSON line to stderr or a file), `http` (bearer token from a file) | 🟡 built (tested against `httptest`, not against a real receiver) |
| Emitter `grpc` (mTLS agent channel, identity from the client certificate, retry, backoff) | 🟡 built and tested against the in-process titanops server. Needs the unreleased titanops tag `shared/titanops-agentchannel/v0.1.0` for a normal build. Nothing was run against a real cluster, cert-manager or the deployed core |
| Receiver (titanops gateway ingest endpoint) and channel authentication (F3.8) | ⚪ planned |
| Events accepted by a real titanops instance | ⚪ planned |

Nothing is wired end to end until F3. **Every event is `trust_level=unauthenticated`**, so a receiver must not act on it as
if the sender were proven. The default is **disabled**: without `TITANOPS_EVENTS_MODE` QUACK builds no event, starts no
goroutine and makes no new network call.

### Configuration

| Variable | Meaning |
|----------|---------|
| `TITANOPS_EVENTS_MODE` | `disabled` (default), `dryrun`, `http` or `grpc`. Any other value stops the startup. |
| `TITANOPS_EVENTS_FILE` | `dryrun` only. Append one JSON line per event to this file (mode 0600). Default: stderr. |
| `TITANOPS_EVENTS_URL` | `http` only. `https://`, or `http://` with a loopback host. No credentials in the URL. |
| `TITANOPS_EVENTS_TOKEN_FILE` | `http` only. File with the bearer token (max 4 KiB, no spaces or control characters). Read at each send, so rotation works. With no readable token nothing is sent. |
| `TITANOPS_EVENTS_GRPC_ADDRESS` | `grpc` only. `host:port` of the titanops agent channel, no scheme. Add the host to `NO_PROXY`: startup fails if a proxy would be used. |
| `TITANOPS_EVENTS_GRPC_SERVER_NAME` | `grpc` only. Name the server certificate must match. Required, never skipped. |
| `TITANOPS_EVENTS_GRPC_CERT_FILE` | `grpc` only. Client certificate (PEM) with the URI SAN identity. Read again at each new connection. |
| `TITANOPS_EVENTS_GRPC_KEY_FILE` | `grpc` only. Private key of the client certificate. Read again at each new connection. |
| `TITANOPS_EVENTS_GRPC_CA_FILE` | `grpc` only. CA bundle that verifies the server. Read once at start. |

The HTTP emitter does not follow redirects, ignores proxy environment variables, times out after 5 s, sends
`Content-Type: application/cloudevents+json`, reads at most 4 KiB of the response and treats a non-2xx answer as an error.
Events go through a queue of 64 entries and one worker, so the decision loop never waits for the emitter. When the queue is
full, or an event fails validation, the event is dropped and counted. Logs name only the failed field and code, never the value.

### Event types and severity

| Event type | When | Severity |
|------------|------|----------|
| `quack.priority.decided` | A cycle scored containers, `applied=true` | informational |
| `quack.priority.decided` | A cycle scored containers, `applied=false` (safety check or confidence below threshold) | low |
| `quack.safe_mode.entered` | Metrics were stale, QUACK stayed quiet | medium |
| `quack.metrics.query_failed` | The metrics query returned an error | medium |

An unknown kind fails the conversion, there is no default severity. The subject is the namespace (`TARGET_NAMESPACE`) and, when
it is a valid DNS name, the selected pod. An invalid identifier is dropped and only its field name is recorded in the evidence
attribute `dropped_subject_fields`. With no valid subject field the event is not emitted.

### Evidence

Limits: 16 evidence items, 16 attributes each, summary 1024 bytes, attribute value 512 bytes (cut at a UTF-8 boundary, control
and format characters removed). Measurements are strings, with the unit in the key name.

| Kind | Content |
|------|---------|
| `decision` | summary = the reasoning text. Attributes `cycle_id`, `confidence_score`, `applied`, `scoring_mode`, `model_version`, `dropped_subject_fields` |
| `signals` | `latency_score`, `cpu_score`, `network_score`, `request_lat_score` (only these keys) |
| `selected_pod` | `score`, `cgroup_id` |

The reasoning text can contain error text from the metrics query. After sanitation the event goes through the titanops secret
screen, and an event that still looks like it holds a credential is dropped (fail closed).

## Full Installation Guide

### Prerequisites

Before starting, you need these set up and running:

```bash
# ═══════════════════════════════════════════════════════════════════════
# PREREQUISITE 1: Kubernetes Cluster
# ═══════════════════════════════════════════════════════════════════════
# You need a running Kubernetes cluster with metrics-server installed.
# Options (pick one):
#
# Option A: Minikube (local development)
#   brew install minikube        # macOS
#   minikube start --cpus=4 --memory=8192
#   minikube addons enable metrics-server
#
# Option B: kind (Kubernetes in Docker)
#   brew install kind
#   kind create cluster
#   kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml
#
# Option C: Real cluster (EKS, GKE, AKS, bare metal)
#   Make sure metrics-server is installed:
#   kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml
#
# Verify your cluster is working:
#   kubectl cluster-info
#   kubectl top nodes    # Should show CPU/memory (means metrics-server works)

# ═══════════════════════════════════════════════════════════════════════
# PREREQUISITE 2: Splunk Account & Instance
# ═══════════════════════════════════════════════════════════════════════
# You need a Splunk instance with admin access. Options:
#
# Option A: Splunk Cloud Trial (free 15-day trial)
#   1. Go to https://www.splunk.com/en_us/download.html
#   2. Sign up for Splunk Cloud Trial
#   3. Note your instance URL (e.g., https://prd-p-xxxxx.splunkcloud.com)
#
# Option B: Splunk Enterprise (local Docker)
#   docker run -d -p 8000:8000 -p 8088:8088 -p 8089:8089 \
#     -e SPLUNK_START_ARGS='--accept-license' \
#     -e SPLUNK_PASSWORD='changeme123' \
#     --name splunk \
#     splunk/splunk:latest
#   # Wait ~2 minutes, then access at http://localhost:8000
#   # Login: admin / changeme123
#   # HEC URL: https://localhost:8088
#   # REST API: https://localhost:8089
#
# Option C: Existing Splunk Enterprise instance
#   Make sure you have admin access to:
#   • Create indexes
#   • Create HEC tokens
#   • Install apps
#   • Run the AI Toolkit
#
# After setup, note these values (you'll need them in Step 7):
#   • SPLUNK_HEC_URL:    https://<your-splunk>:8088/services/collector
#   • SPLUNK_HEC_TOKEN:  (created in Step 6a)
#   • SPLUNK_SEARCH_URL: https://<your-splunk>:8089

# ═══════════════════════════════════════════════════════════════════════
# PREREQUISITE 3: Linux Node with sched_ext Support
# ═══════════════════════════════════════════════════════════════════════
# The eBPF scheduler MUST run on a Linux machine with kernel 6.12+
# and CONFIG_SCHED_CLASS_EXT=y. This is where the actual scheduling
# magic happens.
#
# Options:
# • Ubuntu 24.10+ (has kernel 6.12 in mainline)
# • Fedora 41+ (ships with sched_ext support)
# • Any distro with a custom-built 6.12+ kernel
# • A VM (VirtualBox, QEMU, cloud VM) running one of the above
#
# NOTE: macOS and Windows CANNOT run the eBPF scheduler.
# The QUACK AI service (Go binary) can run anywhere, but the
# scheduler/ component must be on a Linux node in your K8s cluster.

# ═══════════════════════════════════════════════════════════════════════
# PREREQUISITE 4: Development Tools
# ═══════════════════════════════════════════════════════════════════════
# • Go 1.21+          → go version
# • clang/llvm        → clang --version
# • gcc               → gcc --version
# • libbpf-dev        → dpkg -l | grep libbpf (Ubuntu)
# • kubectl           → kubectl version --client
# • git               → git --version
# • curl + jq         → for testing API endpoints
```

---

### Step 1: Clone the Repository

```bash
# Clone QUACK with all components (scheduler + AI service + Splunk app)
git clone https://github.com/mercadoalex/quack.git
cd quack
```

---

### Step 2: Set Up the Linux Kernel (sched_ext support)

```bash
# ─── Check if your kernel supports sched_ext ───────────────────────────
# You need kernel 6.12+ with CONFIG_SCHED_CLASS_EXT=y
uname -r
# Expected: 6.12.0 or higher

# Check if sched_ext is enabled in your kernel config
grep SCHED_CLASS_EXT /boot/config-$(uname -r)
# Expected: CONFIG_SCHED_CLASS_EXT=y

# ─── If not available, you need to build a custom kernel ───────────────
# See writeups/setup_environment.md for detailed kernel build instructions
# TL;DR:
#   1. Clone linux kernel source (6.12+)
#   2. Enable CONFIG_SCHED_CLASS_EXT=y in .config
#   3. Build and install the kernel
#   4. Reboot into the new kernel
```

---

### Step 3: Install System Dependencies

```bash
# ─── Ubuntu/Debian ─────────────────────────────────────────────────────
sudo apt update
sudo apt install -y \
    clang \
    llvm \
    gcc \
    libbpf-dev \
    linux-headers-$(uname -r) \
    golang-go \
    kubectl

# ─── Fedora/RHEL ──────────────────────────────────────────────────────
sudo dnf install -y \
    clang \
    llvm \
    gcc \
    libbpf-devel \
    kernel-headers \
    golang \
    kubectl
```

---

### Step 4: Compile and Load the eBPF Scheduler

```bash
# ─── Navigate to the scheduler directory ───────────────────────────────
cd scheduler/bpf

# ─── Compile the BPF scheduler program ────────────────────────────────
# This compiles main.bpf.c into a BPF object file that the kernel can load.
# The scheduler implements weighted virtual time with cgroup-based priority.
clang -O2 -target bpf -g \
    -I/usr/include \
    -I/usr/include/bpf \
    -c main.bpf.c -o main.bpf.o

# ─── Compile the userspace runner ──────────────────────────────────────
# The runner loads the BPF object into the kernel, pins the priority map
# at /sys/fs/bpf/high_prio_cgroups, and keeps the scheduler alive.
# When the runner exits, the kernel falls back to CFS automatically.
gcc -O2 -o runner runner.c -lbpf -lelf -lz

# ─── Load the scheduler into the kernel ────────────────────────────────
# This replaces CFS with our custom scheduler. Must run as root.
# The scheduler will stay active as long as this process is running.
# Press Ctrl+C or kill the process to revert to CFS.
sudo ./runner

# ─── Verify the scheduler is loaded ───────────────────────────────────
# Check that the BPF map is pinned
ls /sys/fs/bpf/high_prio_cgroups
# Expected: the file exists

# In another terminal, check dmesg for scheduler messages
dmesg | tail -5
# Expected: messages about sched_ext being loaded
```

---

### Step 5: Set Up Kubernetes Test Workloads

```bash
# ─── Go back to the project root ──────────────────────────────────────
cd ../../

# ─── Deploy Redis (the workload we want to prioritize) ─────────────────
# This creates a Redis deployment + service exposed on NodePort 30001.
# Redis is latency-sensitive — it's the pod QUACK will learn to prioritize.
kubectl apply -f manifests/redis.yaml

# ─── Deploy the noisy neighbor (stress-ng) ─────────────────────────────
# This creates a CPU-intensive pod that competes for resources.
# It simulates a batch workload that shouldn't get priority over Redis.
kubectl apply -f manifests/stress-noise.yaml

# ─── Verify pods are running ──────────────────────────────────────────
kubectl get pods
# Expected:
#   redis-xxxxx          1/1     Running
#   stress-noise-xxxxx   1/1     Running

# ─── Verify metrics-server is working ─────────────────────────────────
kubectl top pods
# Expected: CPU and memory usage for each pod
```

---

### Step 6: Configure Splunk

```bash
# ─── 6a. Enable HTTP Event Collector (HEC) in Splunk ──────────────────
# In Splunk Web:
#   Settings → Data Inputs → HTTP Event Collector → Global Settings
#   • Enable SSL: Yes
#   • HTTP Port Number: 8088
#   • Click "Save"
#
# Then create a new HEC token:
#   Settings → Data Inputs → HTTP Event Collector → New Token
#   • Name: "quack"
#   • Index: "scx_mus_metrics" (create this index first — see below)
#   • Source type: Automatic
#   • Click "Submit"
#   • Copy the token value — you'll need it in Step 7

# ─── 6b. Create the metrics index ─────────────────────────────────────
# In Splunk Web:
#   Settings → Indexes → New Index
#   • Index name: scx_mus_metrics
#   • Max size: 10 GB (or whatever fits your environment)
#   • Retention: 7 days
#   • Click "Save"

# ─── 6c. Install the QUACK Splunk App ─────────────────────────────────
# Package the app
tar -czf quack-splunk-app.tar.gz -C splunk-app .

# In Splunk Web:
#   Apps → Manage Apps → Install app from file
#   • Upload quack-splunk-app.tar.gz
#   • Click "Upload"
#
# This installs:
#   • The QUACK dashboard (6 panels showing AI decisions in real-time)
#   • Index configuration for scx_mus_metrics
#   • Source type definitions (scx_mus:scheduler, scx_mus:pod, scx_mus:decision)
#   • AITK model training saved search

# ─── 6d. Install Splunk AI Toolkit (AITK) ─────────────────────────────
# In Splunk Web:
#   Apps → Find More Apps → Search "AI Toolkit"
#   • Install "Splunk AI Toolkit"
#   • Restart Splunk when prompted
#
# This enables the `fit` and `apply` SPL commands used for model training.
```

---

### Step 7: Build and Run QUACK

```bash
# ─── Build the QUACK binary ───────────────────────────────────────────
go build -o quack .

# ─── Set required environment variables ────────────────────────────────
# Replace these with your actual Splunk connection details.

# REQUIRED: Splunk HEC endpoint (where metrics are sent)
export SPLUNK_HEC_URL="https://your-splunk-host:8088/services/collector"

# REQUIRED: The HEC token you created in Step 6a
export SPLUNK_HEC_TOKEN="your-hec-token-here"

# REQUIRED: Splunk REST API URL (for queries and AITK model invocation)
export SPLUNK_SEARCH_URL="https://your-splunk-host:8089"

# ─── Optional: Configure AI behavior ──────────────────────────────────

# Scoring mode: "local" (weighted formula) or "aitk" (Splunk-trained model)
# Start with "local" — switch to "aitk" after the model is trained (Step 8)
export SCORING_MODE="local"

# How often QUACK makes a decision (default: every 30 seconds)
export DECISION_INTERVAL="30s"

# Minimum confidence to act (0.0 to 1.0, default: 0.5)
export CONFIDENCE_THRESHOLD="0.5"

# Cooldown between priority changes (prevents thrashing)
export COOLDOWN_PERIOD="60s"

# Maximum priority changes per hour (rate limit)
export MAX_CHANGES_PER_HOUR="10"

# Kubernetes namespace to monitor
export TARGET_NAMESPACE="default"

# Enable MCP server for Splunk AI Assistant queries
export MCP_ENABLED="true"

# ─── Run QUACK ─────────────────────────────────────────────────────────
# Must run as root (or with CAP_BPF) to write to BPF maps.
# QUACK will start collecting metrics, making decisions, and updating
# the kernel scheduler priority map.
sudo -E ./quack

# Expected output:
# 🦆 QUACK — Quick Unified AI Container Kernel scheduler starting...
# [INFO] Built by Alex 🦆 for the Splunk AI Hackathon 2025
# [INFO] configuration loaded successfully
# [INFO] metrics collector started, interval=10s, namespace=default
# 🦆 all ducks in a row — QUACK is live, waiting for shutdown signal...
# 🦆 QUACK! Prioritizing pod redis-xxxxx (confidence: 0.87)
```

---

### Step 8: Train the AITK Model (After Collecting Data)

```bash
# ─── Wait for data to accumulate ──────────────────────────────────────
# QUACK needs at least 1 hour of metrics in Splunk before training.
# The metrics collector sends data every 10 seconds, so after 1 hour
# you'll have ~360 data points per pod — enough for a basic model.

# ─── Option A: Run the saved search manually ──────────────────────────
# In Splunk Web:
#   Settings → Searches, reports, and alerts
#   • Find "SCX_MUS Train Prioritization Model"
#   • Click "Run"
#   • Wait for it to complete (usually < 1 minute)
#
# This trains a RandomForestClassifier on your metrics and saves it
# as "scx_mus_prioritizer" — the model QUACK will use in Mode B.

# ─── Option B: Run via SPL directly ───────────────────────────────────
# In Splunk Search:
# index=scx_mus_metrics sourcetype="scx_mus:pod" earliest=-24h
# | stats avg(cpu_usage_pct) as cpu_usage_ratio
#         avg(latency_p95_ms) as request_latency
#         dc(net_bytes_in) as network_anomaly by pod_name, cgroup_id
# | join type=left pod_name
#     [search index=scx_mus_metrics sourcetype="scx_mus:decision" applied=true earliest=-24h
#      | mvexpand selected_pods{}.pod_name
#      | rename selected_pods{}.pod_name as pod_name
#      | stats count as priority_count by pod_name]
# | eval priority_needed=if(priority_count>0, 1, 0)
# | fit RandomForestClassifier priority_needed from cpu_usage_ratio request_latency network_anomaly into scx_mus_prioritizer

# ─── Switch QUACK to AITK mode ────────────────────────────────────────
# Stop QUACK (Ctrl+C), update the env var, and restart:
export SCORING_MODE="aitk"
export AITK_MODEL_ENDPOINT="https://your-splunk-host:8089"
export AITK_MODEL_NAME="scx_mus_prioritizer"
sudo -E ./quack

# QUACK will now use the Splunk-trained model for scoring.
# If the model is unavailable, it falls back to the local weighted model.
```
![QUACK priority](images/quack_priority.png)
---

### Step 9: Verify Everything is Working

```bash
# ─── Check the QUACK REST API ─────────────────────────────────────────
curl http://localhost:8080/decisions | jq .
# Expected: JSON array of recent decisions with confidence scores

# ─── Check the MCP endpoint ───────────────────────────────────────────
curl http://localhost:8081/mcp/resources/current-state \
  -H "Authorization: Splunk your-token" | jq .
# Expected: Current prioritization state with model info

# ─── Check the Splunk dashboard ───────────────────────────────────────
# In Splunk Web:
#   Apps → SCX_MUS AI Scheduler → Dashboard
#   • You should see real-time panels updating with decisions

# ─── Run benchmarks (optional) ────────────────────────────────────────
# Compare Redis performance with and without QUACK:
cd evaluation/benchmark
pip install redis
python benchmark.py
# This runs memtier_benchmark against Redis and captures latency/ops metrics
```

---

### Step 10: Query the AI via Splunk AI Assistant (MCP)

```bash
# ─── If you have Splunk AI Assistant configured with MCP ───────────────
# Ask natural language questions like:
#   "Why was redis-master prioritized?"
#   "What's the current scheduling state?"
#   "Show me the last 5 decisions"

# ─── Or query the MCP tools directly ──────────────────────────────────
# Get scheduling recommendation
curl -X POST http://localhost:8081/mcp/tools/get_scheduling_recommendation \
  -H "Authorization: Splunk your-token" \
  -H "Content-Type: application/json" | jq .

# Explain a specific decision
curl -X POST http://localhost:8081/mcp/tools/explain_decision \
  -H "Authorization: Splunk your-token" \
  -H "Content-Type: application/json" \
  -d '{"cycleID": "your-cycle-id-here"}' | jq .

# Get model info
curl -X POST http://localhost:8081/mcp/tools/get_model_info \
  -H "Authorization: Splunk your-token" \
  -H "Content-Type: application/json" | jq .
```

---

### Troubleshooting

```bash
# ─── Scheduler won't load ─────────────────────────────────────────────
# Check kernel support:
grep SCHED_CLASS_EXT /boot/config-$(uname -r)
# If not found, you need to rebuild the kernel with sched_ext support.

# ─── QUACK can't write to BPF map ─────────────────────────────────────
# Make sure the runner is still running (it pins the map):
ls /sys/fs/bpf/high_prio_cgroups
# If missing, restart the runner first, then QUACK.

# ─── No metrics in Splunk ─────────────────────────────────────────────
# Check HEC connectivity:
curl -k https://your-splunk:8088/services/collector/health
# Expected: {"text":"HEC is healthy","code":17}

# ─── AITK model not working ───────────────────────────────────────────
# Check if the model exists in Splunk:
# | rest /servicesNS/nobody/search/ml/models
# If empty, run the training saved search first (Step 8).

# ─── QUACK enters safe mode ───────────────────────────────────────────
# This means no fresh metrics for > 2 minutes. Check:
#   1. Is the metrics collector running? (check logs)
#   2. Is Splunk HEC reachable?
#   3. Is the Kubernetes API accessible?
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

- **Original sched-ext framework**: [sched-ext framework and tools](https://github.com/sched-ext/scx)
- **QUACK extension**: Built by Alex for the Splunk AI Hackathon 2026

## The WOW factor! 
Not quite impressed? See [docs/wow-factor.md](docs/wow-factor.md)

## Security

The REST API requires a bearer token for `/decisions`, and `/health` is open for probes. See [docs/security.md](docs/security.md).

## License
MIT — See [LICENSE](LICENSE)

![QUACK](images/QUACK.png)