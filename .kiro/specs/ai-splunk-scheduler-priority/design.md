# Design Document: AI Splunk Scheduler Priority

## Overview

This is the first system to combine Splunk's AI platform capabilities — including the AI Toolkit (AITK), Data Science and Deep Learning (DSDL), MCP Server, and OpenTelemetry eBPF Instrumentation (OBI) — with eBPF kernel-level actuation for container scheduling. Rather than operating at the Kubernetes abstraction layer like existing solutions, this system creates a true closed-loop from Splunk-trained AI models through real-time decisions to direct Linux kernel scheduler priority changes — all in sub-second latency, without pod restarts or rescheduling.

The design describes a closed-loop intelligent scheduling system that extends the existing SCX_MUS eBPF scheduler. The system collects scheduler and Kubernetes pod metrics (complemented by Splunk OBI for zero-code trace collection), forwards them to Splunk for indexing in an ML-ready format, and runs an AI decision engine — powered by models trained in Splunk AITK/DSDL — that analyzes the metrics to automatically determine which container(s) should receive HIGH_PRIORITY scheduling weight. Decisions are applied by updating the BPF priority map through the existing Go agent interface — bypassing the Kubernetes control plane entirely and acting directly on the kernel scheduler via eBPF/sched_ext. Operators can query the AI's reasoning via natural language through the Splunk MCP Server and Splunk AI Assistant for SPL.

The system operates as a sidecar-style Go service running alongside the existing scheduler agent. It introduces three new logical components: a Metrics Collector, an AI Decision Engine (with dual-mode scoring: local weighted model or Splunk AITK-trained model), and a Priority Updater. Additionally, a Splunk MCP integration layer exposes the decision engine's capabilities to external AI applications. These components form a pipeline that runs on a configurable decision cycle (default 30s).

**Key Design Decisions:**
- **Single Go binary**: All new components run in one process to minimize deployment complexity (hackathon scope)
- **Splunk HEC for ingestion**: Uses the standard HTTP Event Collector protocol via `fuyufjh/splunk-hec-go`
- **Splunk REST API for queries and model invocation**: The AI engine queries Splunk's search API to retrieve metrics windows and invoke AITK-trained models
- **Dual-mode AI scoring**: Mode A uses a local weighted scoring model in Go (hackathon MVP); Mode B uses a model trained in Splunk AITK/DSDL, invoked via Splunk REST API
- **Splunk MCP Server for natural language interaction**: Operators can query scheduling decisions via Splunk AI Assistant
- **Splunk OBI for complementary observability**: Zero-code eBPF-based trace collection alongside custom scheduler metrics
- **`pgregory.net/rapid`** for property-based testing: Modern Go PBT library with good ergonomics

## Innovation and Differentiation

This project occupies a unique position in the container orchestration landscape by building ON TOP of Splunk's latest AI capabilities — AITK, DSDL, MCP Server, and OBI — and combining them with eBPF kernel-level actuation. Rather than replacing Splunk's AI platform, this project extends it into a domain Splunk cannot reach alone: real-time kernel scheduler control.

### Building on Splunk's AI Platform

The project leverages Splunk's AI capabilities as foundational building blocks:

- **Splunk AITK/DSDL for model training**: The prioritization model is trained directly on Splunk data using AITK's `fit` command or DSDL's deep learning containers. This means the AI logic lives within the Splunk ecosystem, can be refined by data scientists using familiar Splunk tools, and benefits from Splunk's data pipeline.
- **Splunk MCP Server for AI interaction**: Operators interact with the scheduling AI through natural language via Splunk AI Assistant for SPL. The MCP Server exposes the decision engine as a queryable resource, enabling questions like "Why was pod X prioritized?" without writing SPL.
- **Splunk OBI for zero-code observability**: Complements the custom sched_ext metrics with Splunk's own eBPF-based trace collection, providing a complete observability picture without manual instrumentation.
- **Splunk as the intelligence backbone**: All metrics, model training data, decision logs, and audit trails live in Splunk — creating a single platform for the entire observe→train→decide→act→audit lifecycle.

### Closed-Loop Kernel-Level Scheduling

Unlike CAST AI, Kubernetes HPA/VPA, or Splunk ITSI — which all operate at the Kubernetes abstraction layer (scaling pods, moving workloads between nodes) — this system acts directly on the Linux kernel scheduler via eBPF/sched_ext. This means:

- **Sub-millisecond priority changes** without pod restarts, rescheduling, or node migrations
- **Per-process granularity** rather than per-pod or per-node decisions
- **Zero disruption** to running workloads — the container keeps running, only its scheduling weight changes
- **Immediate effect** — the kernel applies the new priority on the very next scheduling decision

Traditional Kubernetes-level solutions require seconds to minutes to take effect (HPA scaling, VPA resizing, pod migration). This system changes kernel scheduling priority in microseconds.

### Splunk as the Intelligence Backbone, Not Just Alerting

Splunk ITSI can detect anomalies and fire alerts, but it stops there — a human must interpret the alert and take action. This system uses Splunk as the **full AI platform** — from model training (AITK/DSDL) through decision-making to natural language interaction (MCP Server):

- Splunk collects and indexes both scheduler-level and application-level metrics in ML-ready format
- Splunk AITK trains the prioritization model directly on this data using SPL ML commands
- The AI Decision Engine invokes the trained model via Splunk REST API for scoring
- Decisions are made and applied automatically, closing the **observe → train → decide → act** loop
- Operators query the AI's reasoning via Splunk AI Assistant through the MCP Server
- Decision logs flow back into Splunk, creating a full audit trail and enabling meta-analysis of the AI's own behavior

### eBPF + AI Synergy (Extending Splunk OBI)

Splunk's own OpenTelemetry eBPF Instrumentation (OBI) uses eBPF solely for data collection. This project extends that paradigm: **eBPF is both the data source AND the actuation mechanism**. The same technology that observes the system also controls it:

- Splunk OBI provides zero-code trace and metric collection as the observability foundation
- Custom sched_ext eBPF maps provide real-time scheduler metrics (dispatch latency, vruntime, queue depth) beyond what OBI captures
- eBPF maps receive priority updates that immediately change kernel scheduling behavior
- This bidirectional use of eBPF — combined with Splunk OBI's collection — creates a tight feedback loop with minimal overhead
- The AITK-trained model processes data from both OBI and custom eBPF sources for comprehensive decision-making

### Comparison with Existing Solutions

| Capability | CAST AI | Splunk ITSI | Splunk OBI | K8s HPA/VPA | **This Project** |
|---|---|---|---|---|---|
| Observability / metrics collection | ✓ (K8s level) | ✓ (logs, metrics) | ✓ (eBPF-based) | ✓ (resource metrics) | **✓ (eBPF + K8s + OBI)** |
| Leverages Splunk AI platform (AITK/DSDL/MCP) | ✗ | Partial (ITSI rules) | ✗ | ✗ | **✓ (AITK model training, DSDL deep learning, MCP natural language)** |
| Anomaly detection | ✓ | ✓ | ✗ | ✗ | **✓ (AITK-trained model)** |
| Automatic remediation | ✓ (K8s scaling) | ✗ (alerts only) | ✗ | ✓ (pod scaling) | **✓ (kernel priority)** |
| Kernel scheduler control | ✗ | ✗ | ✗ | ✗ | **✓ (sched_ext/eBPF)** |
| Per-process priority | ✗ | ✗ | ✗ | ✗ | **✓** |
| Latency of action | Seconds–minutes | N/A (manual) | N/A (observe only) | Seconds–minutes | **< 1 second** |
| No pod restart required | ✗ (may reschedule) | N/A | N/A | ✗ (may restart) | **✓** |
| Natural language AI interaction | ✗ | ✗ | ✗ | ✗ | **✓ (via Splunk MCP + AI Assistant)** |
| Closed observe→decide→act loop | Partial (K8s only) | ✗ | ✗ | Partial (K8s only) | **✓ (full loop with AITK model)** |

**Summary:** This project is the first to deliver a full closed-loop from Splunk AITK-trained model → AI decision → kernel scheduler priority change in under 1 second, leveraging Splunk's AI platform (AITK, DSDL, MCP Server, OBI) as the intelligence backbone while operating at a level of granularity and speed that no existing Kubernetes or observability tool can match.

## Architecture

```mermaid
graph TD
    subgraph "Kubernetes Node"
        BPF[eBPF Scheduler - SCX_MUS]
        AGENT[Go Agent - existing]
        MAP[BPF Priority Map]
        OBI[Splunk OBI - zero-code eBPF traces]
    end

    subgraph "AI Priority Service (new Go binary)"
        MC[Metrics Collector]
        AI[AI Decision Engine - Dual Mode]
        PU[Priority Updater]
        REST[REST API /decisions]
        MCP[MCP Integration Layer]
    end

    subgraph "Splunk Platform"
        SPLUNK[Splunk Instance - Indexing]
        AITK[Splunk AITK/DSDL - Model Training]
        MCPSRV[Splunk MCP Server]
        AIASST[Splunk AI Assistant for SPL]
    end

    subgraph "External"
        K8S[Kubernetes API / metrics-server]
    end

    BPF -->|scheduler events| MC
    OBI -->|traces & metrics| SPLUNK
    K8S -->|pod metrics| MC
    MC -->|HEC POST| SPLUNK
    SPLUNK -->|training data| AITK
    AITK -->|trained model / scores| AI
    SPLUNK -->|search results| AI
    AI -->|decision| PU
    PU -->|update map| AGENT
    AGENT -->|write| MAP
    MAP -->|read| BPF
    AI -->|decision log| SPLUNK
    AI -->|last 10| REST
    MCP -->|expose decisions| MCPSRV
    MCPSRV -->|natural language queries| AIASST
    AIASST -->|operator queries| MCPSRV
    MCPSRV -->|query decisions| MCP
```

**Data Flow:**
1. Metrics Collector reads scheduler metrics from a shared memory / BPF map interface and pod metrics from the Kubernetes metrics API. Splunk OBI independently collects zero-code eBPF traces.
2. Metrics are batched and sent to Splunk via HEC in ML-ready format compatible with AITK
3. On each decision cycle, the AI engine either: (Mode A) runs the local weighted scoring model, or (Mode B) invokes the AITK-trained model via Splunk REST API
4. The scoring model produces a prioritization decision with a confidence score
5. If confidence ≥ 0.5 and safety checks pass, the Priority Updater writes to the BPF map via the existing agent's interface
6. All decisions are logged to Splunk and cached for the REST endpoint
7. Operators can query decisions via Splunk AI Assistant through the MCP Server integration

## Components and Interfaces

### 1. Metrics Collector

**Responsibilities:**
- Collect scheduler metrics (dispatch latency, vruntime distribution, queue depth) from BPF maps
- Collect Kubernetes pod metrics (CPU, network, request latency) from metrics-server and pod annotations
- Buffer metrics locally when Splunk is unreachable
- Forward metrics to Splunk HEC

**Interface:**
```go
type MetricsCollector interface {
    // Start begins periodic collection. Blocks until ctx is cancelled.
    Start(ctx context.Context) error
    
    // CollectSchedulerMetrics reads current scheduler state from BPF maps.
    CollectSchedulerMetrics() (*SchedulerSnapshot, error)
    
    // CollectPodMetrics reads current pod metrics from Kubernetes.
    CollectPodMetrics(namespace string) ([]PodMetricsSnapshot, error)
}

type HECClient interface {
    // SendBatch sends a batch of metric events to Splunk HEC.
    SendBatch(ctx context.Context, events []MetricEvent) error
    
    // IsHealthy returns true if Splunk HEC is reachable.
    IsHealthy(ctx context.Context) bool
}
```

**Buffering Strategy:**
- In-memory ring buffer (capacity: 1000 events)
- On HEC failure, events accumulate in buffer
- Background goroutine retries every 10 seconds
- Oldest events are dropped if buffer is full (acceptable for hackathon)

### 2. AI Decision Engine

**Responsibilities:**
- Execute decision cycles at configurable intervals
- Query Splunk for metric windows
- Score containers using either local weighted model (Mode A) or Splunk AITK-trained model (Mode B)
- Produce prioritization decisions with confidence scores
- Enforce safety controls (cooldown, rate limit, stale data detection)
- Log decisions to Splunk and maintain in-memory history
- Respond to queries from the Splunk MCP integration layer

**Interface:**
```go
type DecisionEngine interface {
    // Start begins the decision loop. Blocks until ctx is cancelled.
    Start(ctx context.Context) error
    
    // RunCycle executes a single decision cycle (exposed for testing).
    RunCycle(ctx context.Context) (*Decision, error)
    
    // GetRecentDecisions returns the last N decisions.
    GetRecentDecisions(n int) []Decision
    
    // GetCurrentState returns the current prioritization state for MCP queries.
    GetCurrentState() *PrioritizationState
    
    // ExplainDecision returns a human-readable explanation for a specific decision.
    ExplainDecision(cycleID string) (*DecisionExplanation, error)
}

type MetricsQuerier interface {
    // QueryMetrics fetches metrics from Splunk for the given time window.
    QueryMetrics(ctx context.Context, window time.Duration) (*MetricsWindow, error)
}

type Scorer interface {
    // Score evaluates all containers and returns scored results.
    Score(metrics *MetricsWindow) []ScoredContainer
}

// AITKModelClient invokes a trained model in Splunk AITK via REST API.
type AITKModelClient interface {
    // Predict sends features to the AITK model and returns scored predictions.
    Predict(ctx context.Context, features []ContainerFeatures) ([]ModelPrediction, error)
    
    // GetModelVersion returns the currently active model version.
    GetModelVersion(ctx context.Context) (string, error)
    
    // IsAvailable checks if the AITK model endpoint is reachable.
    IsAvailable(ctx context.Context) bool
}
```

**Dual-Mode Scoring:**

- **Mode A (Hackathon MVP — Local Weighted Model):** A weighted scoring model in Go that runs locally. Uses a weighted combination of signals:
  - Dispatch latency trend (weight: 0.3) — containers with increasing latency score higher
  - CPU usage relative to requests (weight: 0.25) — containers near CPU limits score higher
  - Network traffic anomaly (weight: 0.2) — containers with traffic spikes score higher
  - Request latency degradation (weight: 0.25) — containers with p95/p99 increases score higher

- **Mode B (Splunk-Native — AITK/DSDL Trained Model):** A model trained in Splunk AITK using the `fit` command (e.g., RandomForest, GradientBoosting) or in DSDL using TensorFlow/PyTorch. The model is either:
  - Exported from Splunk and loaded locally (pickle/ONNX format)
  - Invoked remotely via Splunk REST API (`/services/search/jobs/export` with `| apply` SPL)
  
  The AITK model uses the same feature set as Mode A but can learn non-linear relationships and feature interactions from historical data.

**Mode Selection:** Configured via `SCORING_MODE` environment variable (`local` or `aitk`). Falls back to Mode A if Mode B is unavailable.

Confidence is derived from signal agreement: if multiple signals point to the same container, confidence is higher. In Mode B, the model may also output a confidence score directly.

### 3. Priority Updater

**Responsibilities:**
- Receive decisions from the AI engine
- Validate cgroup IDs exist before writing
- Update BPF priority map via the existing Go agent
- Handle manual override mode
- Retry on failure

**Interface:**
```go
type PriorityUpdater interface {
    // ApplyDecision writes the decision to the BPF map.
    ApplyDecision(ctx context.Context, decision *Decision) error
    
    // ClearPriority resets all containers to NORMAL_PRIORITY.
    ClearPriority(ctx context.Context) error
    
    // SetManualOverride enables/disables manual override mode.
    SetManualOverride(enabled bool)
    
    // IsManualOverride returns current override state.
    IsManualOverride() bool
}

type CgroupValidator interface {
    // Exists checks if a cgroup ID is valid on this node.
    Exists(cgroupID uint64) bool
}
```

### 4. REST API

**Responsibilities:**
- Expose decision history for observability
- Simple HTTP server with a single endpoint

**Endpoint:**
```
GET /decisions
Response: JSON array of last 10 Decision objects
```

### 5. Splunk MCP Integration

**Responsibilities:**
- Expose the AI Decision Engine's capabilities via Splunk MCP Server protocol
- Enable natural language queries about scheduling decisions through Splunk AI Assistant
- Authenticate requests using Splunk session tokens
- Provide decision explanations and historical context

**Interface:**
```go
type MCPIntegration interface {
    // Start begins the MCP server listener. Blocks until ctx is cancelled.
    Start(ctx context.Context) error
    
    // HandleQuery processes a natural language query about scheduling decisions.
    HandleQuery(ctx context.Context, query string) (*MCPResponse, error)
    
    // GetResources returns the list of MCP-exposed resources.
    GetResources() []MCPResource
    
    // GetTools returns the list of MCP-exposed tools.
    GetTools() []MCPTool
}

// MCPResource represents a resource exposed via MCP protocol.
type MCPResource struct {
    URI         string `json:"uri"`
    Name        string `json:"name"`
    Description string `json:"description"`
    MimeType    string `json:"mimeType"`
}

// MCPTool represents a tool exposed via MCP protocol.
type MCPTool struct {
    Name        string      `json:"name"`
    Description string      `json:"description"`
    InputSchema interface{} `json:"inputSchema"`
}

// MCPResponse is the response to an MCP query.
type MCPResponse struct {
    Content     string `json:"content"`
    ContentType string `json:"contentType"`
}
```

**Exposed MCP Resources:**
- `splunk://scheduler/current-state` — Current prioritization state (which pods are prioritized, confidence, reasoning)
- `splunk://scheduler/decisions/{cycleID}` — Specific decision details
- `splunk://scheduler/history` — Last 10 decisions summary

**Exposed MCP Tools:**
- `get_scheduling_recommendation` — Request a prioritization recommendation for specific containers
- `explain_decision` — Get a detailed explanation of why a specific decision was made
- `get_model_info` — Return current model version and mode (local vs AITK)

**Authentication:** All MCP requests must include a valid Splunk session token. The integration validates tokens against the Splunk REST API before processing queries.

### 6. Configuration

```go
type Config struct {
    // Splunk connection
    SplunkHECURL   string        `env:"SPLUNK_HEC_URL"`
    SplunkHECToken string        `env:"SPLUNK_HEC_TOKEN"`
    SplunkSearchURL string       `env:"SPLUNK_SEARCH_URL"`
    SplunkIndex    string        `env:"SPLUNK_INDEX" default:"scx_mus_metrics"`
    
    // Collection
    MetricsInterval   time.Duration `env:"METRICS_INTERVAL" default:"10s"`
    TargetNamespace   string        `env:"TARGET_NAMESPACE" default:"default"`
    
    // Decision engine
    DecisionInterval  time.Duration `env:"DECISION_INTERVAL" default:"30s"`
    MetricsWindow     time.Duration `env:"METRICS_WINDOW" default:"10m"`
    ConfidenceThreshold float64     `env:"CONFIDENCE_THRESHOLD" default:"0.5"`
    ScoringMode       string        `env:"SCORING_MODE" default:"local"` // "local" or "aitk"
    
    // Splunk AITK/DSDL
    AITKModelEndpoint string        `env:"AITK_MODEL_ENDPOINT"` // Splunk REST API endpoint for model invocation
    AITKModelName     string        `env:"AITK_MODEL_NAME" default:"scx_mus_prioritizer"`
    ModelReloadInterval time.Duration `env:"MODEL_RELOAD_INTERVAL" default:"5m"`
    
    // Splunk MCP Server
    MCPEnabled        bool          `env:"MCP_ENABLED" default:"true"`
    MCPListenAddr     string        `env:"MCP_LISTEN_ADDR" default:":8081"`
    MCPAuthRequired   bool          `env:"MCP_AUTH_REQUIRED" default:"true"`
    
    // Safety
    CooldownPeriod    time.Duration `env:"COOLDOWN_PERIOD" default:"60s"`
    MaxChangesPerHour int           `env:"MAX_CHANGES_PER_HOUR" default:"10"`
    StaleDataTimeout  time.Duration `env:"STALE_DATA_TIMEOUT" default:"2m"`
    
    // Agent
    BPFMapPath        string        `env:"BPF_MAP_PATH" default:"/sys/fs/bpf/scx_mus/priority_map"`
    ManualOverride    bool          `env:"MANUAL_OVERRIDE" default:"false"`
}
```

## Data Models

### Metric Events (Splunk HEC payload)

```go
// SchedulerSnapshot represents a point-in-time view of scheduler state.
type SchedulerSnapshot struct {
    Timestamp       time.Time          `json:"timestamp"`
    DispatchLatency map[uint64]float64 `json:"dispatch_latency_us"` // cgroupID -> latency in µs
    VruntimeDist    map[uint64]uint64  `json:"vruntime_dist"`       // cgroupID -> vruntime
    QueueDepth      int                `json:"queue_depth"`
}

// PodMetricsSnapshot represents metrics for a single pod.
type PodMetricsSnapshot struct {
    Timestamp    time.Time `json:"timestamp"`
    PodName      string    `json:"pod_name"`
    Namespace    string    `json:"namespace"`
    CgroupID     uint64    `json:"cgroup_id"`
    CPUUsagePct  float64   `json:"cpu_usage_pct"`
    NetBytesIn   uint64    `json:"net_bytes_in"`
    NetBytesOut  uint64    `json:"net_bytes_out"`
    LatencyP50ms float64   `json:"latency_p50_ms"`
    LatencyP95ms float64   `json:"latency_p95_ms"`
    LatencyP99ms float64   `json:"latency_p99_ms"`
}

// MetricEvent is the envelope sent to Splunk HEC.
type MetricEvent struct {
    Time       float64     `json:"time"`       // epoch seconds
    Host       string      `json:"host"`
    Source     string      `json:"source"`     // "scheduler" or "kubernetes"
    SourceType string      `json:"sourcetype"` // "scx_mus:scheduler" or "scx_mus:pod"
    Index      string      `json:"index"`
    Event      interface{} `json:"event"`
}
```

### Decision Model

```go
// Decision represents a single AI prioritization decision.
type Decision struct {
    Timestamp       time.Time          `json:"timestamp"`
    CycleID         string             `json:"cycle_id"`
    SelectedPods    []SelectedPod      `json:"selected_pods"`
    ConfidenceScore float64            `json:"confidence_score"`
    Reasoning       string             `json:"reasoning"`
    Signals         map[string]float64 `json:"signals"`
    PreviousPods    []SelectedPod      `json:"previous_pods,omitempty"`
    Applied         bool               `json:"applied"`
    ScoringMode     string             `json:"scoring_mode"`     // "local" or "aitk"
    ModelVersion    string             `json:"model_version,omitempty"` // set when scoring_mode is "aitk"
}

// SelectedPod identifies a container chosen for prioritization.
type SelectedPod struct {
    PodName  string `json:"pod_name"`
    CgroupID uint64 `json:"cgroup_id"`
    Score    float64 `json:"score"`
}

// ScoredContainer is the output of the scoring model for one container.
type ScoredContainer struct {
    PodName          string
    CgroupID         uint64
    LatencyScore     float64
    CPUScore         float64
    NetworkScore     float64
    RequestLatScore  float64
    TotalScore       float64
}
```

### Metrics Window (query result)

```go
// MetricsWindow holds aggregated metrics for the decision engine.
type MetricsWindow struct {
    Start             time.Time
    End               time.Time
    SchedulerSnapshots []SchedulerSnapshot
    PodSnapshots      []PodMetricsSnapshot
}
```

### Safety State

```go
// SafetyState tracks rate limiting and cooldown state.
type SafetyState struct {
    LastChangeTime    time.Time
    ChangesThisHour  int
    HourWindowStart  time.Time
    LastMetricsTime  time.Time
    InSafeMode       bool
}
```

### AITK Model Integration

```go
// ContainerFeatures represents the feature vector sent to the AITK model.
type ContainerFeatures struct {
    CgroupID              uint64  `json:"cgroup_id"`
    PodName               string  `json:"pod_name"`
    DispatchLatencyTrend  float64 `json:"dispatch_latency_trend"`  // slope of latency over window
    CPUUsageRatio         float64 `json:"cpu_usage_ratio"`         // usage / request
    NetworkTrafficAnomaly float64 `json:"network_traffic_anomaly"` // z-score of traffic
    RequestLatencyDegradation float64 `json:"request_latency_degradation"` // p95 increase ratio
}

// ModelPrediction represents the AITK model's output for one container.
type ModelPrediction struct {
    CgroupID        uint64  `json:"cgroup_id"`
    PodName         string  `json:"pod_name"`
    PriorityScore   float64 `json:"priority_score"`   // 0.0 to 1.0
    ConfidenceScore float64 `json:"confidence_score"` // model's self-reported confidence
}

// ModelInfo describes the currently active AITK model.
type ModelInfo struct {
    ModelName    string    `json:"model_name"`
    Version      string    `json:"version"`
    TrainedAt    time.Time `json:"trained_at"`
    Algorithm    string    `json:"algorithm"`    // e.g., "RandomForest", "GradientBoosting", "DNN"
    FeatureCount int       `json:"feature_count"`
    Mode         string    `json:"mode"`         // "local" or "aitk"
}

// PrioritizationState represents the current state exposed via MCP.
type PrioritizationState struct {
    CurrentDecision  *Decision  `json:"current_decision"`
    ModelInfo        ModelInfo  `json:"model_info"`
    SafetyState      SafetyState `json:"safety_state"`
    UptimeSeconds    float64    `json:"uptime_seconds"`
}

// DecisionExplanation provides a detailed explanation for MCP queries.
type DecisionExplanation struct {
    CycleID         string             `json:"cycle_id"`
    Decision        *Decision          `json:"decision"`
    FeatureValues   []ContainerFeatures `json:"feature_values"`
    ModelOutput     []ModelPrediction   `json:"model_output,omitempty"`
    SignalBreakdown map[string]map[string]float64 `json:"signal_breakdown"` // container -> signal -> value
}
```


## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system — essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.*

### Property 1: Metric serialization round-trip

*For any* valid SchedulerSnapshot or PodMetricsSnapshot, serializing it into a MetricEvent JSON payload and deserializing it back SHALL produce an equivalent snapshot with all fields preserved.

**Validates: Requirements 1.4, 2.4**

### Property 2: Buffer preserves events on delivery failure

*For any* sequence of metric events and any pattern of HEC delivery successes/failures where the buffer is not full, all events that entered the buffer SHALL eventually be delivered when HEC becomes available, and no events SHALL be duplicated.

**Validates: Requirements 1.5**

### Property 3: Decision engine produces valid decisions

*For any* valid MetricsWindow containing at least one pod's metrics, the decision engine SHALL produce a Decision where: SelectedPods contains zero or more entries, ConfidenceScore is in [0.0, 1.0], Reasoning is non-empty, and Timestamp is set.

**Validates: Requirements 4.3, 4.4**

### Property 4: Low confidence preserves current state

*For any* MetricsWindow that produces a Decision with ConfidenceScore below 0.5, the Priority Updater SHALL not modify the BPF priority map, and the decision SHALL be marked as Applied=false.

**Validates: Requirements 4.5**

### Property 5: All scoring signals contribute to decisions

*For any* MetricsWindow, independently increasing a single signal (dispatch latency, CPU usage, network traffic, or request latency) for one container while holding others constant SHALL change that container's total score.

**Validates: Requirements 4.6**

### Property 6: High-confidence decisions applied only for valid cgroups

*For any* Decision with ConfidenceScore ≥ 0.5 and safety checks passing, the Priority Updater SHALL write to the BPF map only those cgroup IDs from SelectedPods that pass cgroup existence validation.

**Validates: Requirements 5.1, 5.4**

### Property 7: Empty selection clears priority map

*For any* Decision with ConfidenceScore ≥ 0.5 and an empty SelectedPods list, the Priority Updater SHALL clear the BPF priority map to reset all containers to NORMAL_PRIORITY.

**Validates: Requirements 5.2**

### Property 8: Decision log completeness

*For any* completed decision cycle, the resulting Decision SHALL contain a non-zero Timestamp, the ConfidenceScore, a non-empty Reasoning string, and the Signals map. Additionally, when the selected container(s) differ from the previous decision, PreviousPods SHALL be populated.

**Validates: Requirements 6.1, 6.4**

### Property 9: Decision cache is bounded and ordered

*For any* sequence of N decisions (N > 10), the decision cache SHALL contain exactly the 10 most recent decisions ordered by timestamp descending.

**Validates: Requirements 6.3**

### Property 10: Cooldown period enforcement

*For any* sequence of decisions, no two applied priority changes (Applied=true with different SelectedPods) SHALL have timestamps closer together than the configured cooldown period.

**Validates: Requirements 7.1**

### Property 11: Manual override blocks all AI changes

*For any* Decision produced by the AI engine, when manual override mode is enabled, the Priority Updater SHALL not modify the BPF priority map regardless of confidence score or decision content.

**Validates: Requirements 7.2**

### Property 12: Rate limit enforcement

*For any* sequence of decisions within a sliding 1-hour window, at most 10 priority changes (Applied=true with different SelectedPods) SHALL be applied.

**Validates: Requirements 7.3**

### Property 13: Stale data triggers safe mode

*For any* decision cycle where the most recent metric timestamp is older than the configured stale data timeout (default 2 minutes), the engine SHALL enter safe mode, produce a Decision with Applied=false, and log the staleness condition in Reasoning.

**Validates: Requirements 7.4**

### Property 14: AITK model feature vector completeness

*For any* valid MetricsWindow, the ContainerFeatures vector produced for AITK model invocation SHALL contain all four required features (dispatch_latency_trend, cpu_usage_ratio, network_traffic_anomaly, request_latency_degradation) with finite numeric values for each container in the window.

**Validates: Requirements 8.6**

### Property 15: Scoring mode fallback

*For any* decision cycle where the AITK model endpoint is unavailable and ScoringMode is "aitk", the AI Decision Engine SHALL fall back to the local weighted scoring model (Mode A) and produce a valid Decision. The fallback SHALL be noted in the Decision's Reasoning field.

**Validates: Requirements 4.7, 4.8**

### Property 16: Dual-mode scoring equivalence on ranking

*For any* valid MetricsWindow, both Mode A (local) and Mode B (AITK) SHALL produce the same container as the top-priority selection when all signals strongly agree (all four signals point to the same container with values > 2 standard deviations above mean). This ensures the AITK model does not contradict obvious cases.

**Validates: Requirements 4.7**

### Property 17: MCP query response completeness

*For any* valid MCP query requesting current prioritization state, the response SHALL contain: the current decision (or null if no decision has been made), model info including mode and version, and safety state. All fields SHALL be non-nil and correctly typed.

**Validates: Requirements 9.1, 9.2**

### Property 18: MCP authentication enforcement

*For any* MCP request without a valid Splunk session token (when MCPAuthRequired is true), the MCP Integration SHALL reject the request with an authentication error and SHALL NOT expose any decision data.

**Validates: Requirements 9.6**

### Property 19: Model version tracking consistency

*For any* sequence of model reloads, the ModelInfo.Version reported by the AI Decision Engine SHALL match the version of the model that produced the most recent Decision. The version SHALL change only when a new model is successfully loaded.

**Validates: Requirements 8.4, 8.5**

## Error Handling

### Splunk HEC Unavailable
- Metrics Collector buffers events in a ring buffer (1000 capacity)
- Retry with exponential backoff (initial: 1s, max: 30s)
- Log warning on each failed attempt
- Drop oldest events if buffer overflows (log count of dropped events)

### Splunk Query Failure
- Decision engine skips the cycle and logs the error
- If queries fail for > 2 minutes, triggers safe mode (Property 13)
- No priority changes during query failures

### Invalid Cgroup ID
- Priority Updater validates cgroup existence before write
- Invalid cgroups are filtered from the decision (logged as warning)
- If all cgroups in a decision are invalid, treat as empty selection (clear map)

### BPF Map Write Failure
- Retry after 5 seconds (max 3 retries per decision)
- Log each failure with the cgroup ID and error
- After max retries, mark decision as Applied=false and continue to next cycle

### AITK Model Unavailable
- If AITK endpoint is unreachable, fall back to Mode A (local scoring model)
- Log warning indicating fallback with the AITK endpoint URL and error
- Include "AITK fallback" in Decision Reasoning field
- Retry AITK connection on next decision cycle

### AITK Model Reload Failure
- If hot-reload of a new model version fails, continue using the previous model version
- Log error with the failed model version identifier
- Retry reload on next ModelReloadInterval tick

### MCP Server Failure
- If MCP listener fails to start, log error and continue without MCP (non-critical component)
- If individual MCP query fails, return error response to caller without affecting decision engine
- MCP failures do not trigger safe mode or affect scheduling decisions

### Kubernetes API Failure
- Pod metrics collection skips the failed interval
- Stale pod data is still forwarded to Splunk (marked with last-known timestamp)
- If Kubernetes API is unreachable for > 2 minutes, safe mode triggers via stale data detection

### Panic Recovery
- Each goroutine (collector, decision engine, updater, MCP server) has a recover() wrapper
- Panics are logged and the goroutine is restarted after a 5-second delay
- Main process only exits on context cancellation (SIGTERM/SIGINT)

## Testing Strategy

### Property-Based Tests (using `pgregory.net/rapid`)

Each correctness property maps to a property-based test with minimum 100 iterations:

| Property | Test Focus | Generator Strategy |
|----------|-----------|-------------------|
| 1 | Serialization round-trip | Random SchedulerSnapshot and PodMetricsSnapshot with varied field values |
| 2 | Buffer behavior | Random event sequences with random success/failure patterns |
| 3 | Decision validity | Random MetricsWindow with 1-20 pods, varied metric values |
| 4 | Low confidence handling | MetricsWindow tuned to produce low-confidence (ambiguous signals) |
| 5 | Signal sensitivity | MetricsWindow with one signal varied, others held constant |
| 6 | Cgroup validation | Decisions with mix of valid/invalid cgroup IDs |
| 7 | Empty selection | Decisions with empty SelectedPods |
| 8 | Decision log fields | Random MetricsWindow sequences with changing selections |
| 9 | Cache bounding | Random decision sequences of length 1-100 |
| 10 | Cooldown | Decision sequences with varied timestamps |
| 11 | Manual override | Random decisions with override enabled |
| 12 | Rate limit | Decision sequences within 1-hour windows |
| 13 | Stale data | MetricsWindow with varied staleness |
| 14 | AITK feature vector completeness | Random MetricsWindow, verify all ContainerFeatures fields are finite |
| 15 | Scoring mode fallback | Random MetricsWindow with mock AITK client returning errors |
| 16 | Dual-mode scoring equivalence | MetricsWindow with one container having all signals > 2σ above mean |
| 17 | MCP query response completeness | Random PrioritizationState, verify all fields present and typed |
| 18 | MCP authentication enforcement | Random MCP requests with invalid/missing tokens |
| 19 | Model version tracking | Random sequences of model reloads and decision cycles |

**Test tag format:** `// Feature: ai-splunk-scheduler-priority, Property N: <property text>`

**Configuration:** Each property test runs with `rapid.MakeCheck(rapid.Settings{Checks: 100})`

### Unit Tests (example-based)

- Splunk HEC client: verify correct HTTP request format (headers, body)
- Kubernetes metrics parsing: verify correct extraction from metrics-server response
- REST endpoint: verify JSON response format for GET /decisions
- Configuration loading: verify defaults and environment variable overrides
- BPF map write retry: verify retry timing and max attempts
- AITK model client: verify correct REST API request format for model invocation
- AITK feature extraction: verify ContainerFeatures are correctly computed from MetricsWindow
- MCP resource listing: verify correct MCP resource URIs and descriptions
- MCP authentication: verify token validation against mock Splunk endpoint
- Mode fallback: verify local scoring activates when AITK returns error

### Integration Tests

- End-to-end with mock Splunk: full decision cycle from metrics collection to map update
- Kubernetes informer: verify pod discovery with a fake clientset
- HEC delivery with network interruption simulation
- Decision logging to Splunk and query-back verification
- AITK model invocation: end-to-end with mock AITK endpoint returning predictions
- MCP query flow: natural language query → MCP handler → decision engine → response
- Mode B decision cycle: metrics → AITK model → decision → BPF map update
- Model hot-reload: verify new model version is picked up without restart

### Test Dependencies

- `pgregory.net/rapid` v0.7+ for property-based testing
- `github.com/stretchr/testify` for assertions in unit tests
- `k8s.io/client-go/kubernetes/fake` for Kubernetes API mocking
- `net/http/httptest` for Splunk HEC, REST API, AITK endpoint, and MCP mocking
