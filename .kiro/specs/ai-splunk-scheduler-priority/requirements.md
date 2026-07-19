# Requirements Document

## Introduction

This project builds an innovative AI-powered observability solution enhancing how teams monitor Kubernetes systems, leveraging Splunk's latest AI capabilities — specifically the Splunk AI Toolkit (AITK), Data Science and Deep Learning (DSDL), Splunk MCP Server, and OpenTelemetry eBPF Instrumentation (OBI).

The project extends the SCX_MUS (Mostly Unfair Scheduler) system with automated, AI-driven container prioritization. Currently, a human operator manually selects which Kubernetes pod to prioritize via a TUI. This feature integrates Splunk for metrics collection and an AI/ML component — trained and refined using Splunk AITK/DSDL — that analyzes scheduler and Kubernetes metrics to automatically decide which container(s) should receive HIGH_PRIORITY scheduling weight (4096 vs 1024).

The system extends Splunk's traditional observe→alert paradigm into a full **observe→decide→act** loop: Splunk OBI and custom eBPF instrumentation collect kernel-level metrics, Splunk AITK/DSDL trains and hosts the prioritization model, the AI Decision Engine (queryable via Splunk MCP Server) produces scheduling decisions, and those decisions are applied directly to the Linux kernel scheduler via sched_ext/eBPF — all without pod restarts or Kubernetes control plane involvement.

## Glossary

- **Metrics_Collector**: The component responsible for gathering scheduler and Kubernetes metrics and forwarding them to Splunk
- **Splunk_Ingestor**: The Splunk HTTP Event Collector (HEC) endpoint that receives metrics from the Metrics_Collector
- **AI_Decision_Engine**: The component that queries Splunk for historical and real-time metrics, runs analysis, and produces prioritization decisions
- **Priority_Updater**: The component that receives decisions from the AI_Decision_Engine and updates the BPF priority map via the existing Go agent interface
- **BPF_Priority_Map**: The eBPF map that stores the cgroup ID of the container(s) to receive HIGH_PRIORITY scheduling weight
- **Decision_Log**: A structured log/record of each AI prioritization decision including reasoning, metrics snapshot, and timestamp
- **Splunk_AITK**: The Splunk AI Toolkit providing ML assistants, SPL commands (fit, apply, predict), and guided workflows for training models on Splunk data
- **Splunk_DSDL**: The Splunk Data Science and Deep Learning extension providing Docker containers for TensorFlow/PyTorch, Jupyter notebooks, and GPU support for custom model training
- **Splunk_MCP_Server**: The Splunk Model Context Protocol server enabling AI applications and LLMs to communicate bidirectionally with Splunk data and the AI Decision Engine
- **Splunk_OBI**: Splunk's OpenTelemetry eBPF Instrumentation for zero-code observability collection of traces and metrics
- **Scheduler_Metrics**: Metrics emitted by the eBPF scheduler including dispatch latency, vruntime distribution, and queue depth
- **Pod_Metrics**: Kubernetes-level metrics including pod CPU usage, network traffic, and request latency
- **Decision_Cycle**: A single iteration of the AI_Decision_Engine where metrics are fetched, analyzed, and a prioritization decision is produced
- **Confidence_Score**: A numeric value (0.0 to 1.0) representing the AI_Decision_Engine's confidence in a prioritization decision

## Requirements

### Requirement 1: Scheduler Metrics Collection

**User Story:** As a cluster operator, I want scheduler metrics collected automatically, so that the AI system has data to base prioritization decisions on.

#### Acceptance Criteria

1. WHEN the eBPF scheduler dispatches a task, THE Metrics_Collector SHALL record the dispatch latency in microseconds
2. WHEN a Decision_Cycle begins, THE Metrics_Collector SHALL provide the current vruntime distribution across all tracked cgroups
3. WHEN a Decision_Cycle begins, THE Metrics_Collector SHALL provide the current scheduler queue depth
4. THE Metrics_Collector SHALL forward all collected Scheduler_Metrics to the Splunk_Ingestor via HTTP Event Collector (HEC) protocol
5. IF the Splunk_Ingestor is unreachable, THEN THE Metrics_Collector SHALL buffer metrics locally and retry delivery within 30 seconds

### Requirement 2: Kubernetes Pod Metrics Collection

**User Story:** As a cluster operator, I want Kubernetes pod metrics collected, so that the AI system can correlate application-level behavior with scheduling decisions.

#### Acceptance Criteria

1. THE Metrics_Collector SHALL collect CPU usage percentage for each pod in the target namespace at intervals no greater than 15 seconds
2. THE Metrics_Collector SHALL collect network traffic (bytes in/out) for each pod in the target namespace at intervals no greater than 15 seconds
3. THE Metrics_Collector SHALL collect request latency (p50, p95, p99) for each pod exposing HTTP metrics in the target namespace
4. THE Metrics_Collector SHALL forward all collected Pod_Metrics to the Splunk_Ingestor via HTTP Event Collector (HEC) protocol
5. WHEN a new pod is created in the target namespace, THE Metrics_Collector SHALL begin collecting metrics for that pod within 30 seconds

### Requirement 3: Splunk Data Indexing and Query

**User Story:** As a cluster operator, I want metrics stored in Splunk with proper indexing and ML-ready formatting, so that the AI system can efficiently query historical and real-time data and the data is compatible with Splunk AITK for model training.

#### Acceptance Criteria

1. THE Splunk_Ingestor SHALL index Scheduler_Metrics and Pod_Metrics into a dedicated index with source type differentiation
2. THE Splunk_Ingestor SHALL retain metrics data for a minimum of 24 hours
3. WHEN the AI_Decision_Engine requests metrics for a Decision_Cycle, THE Splunk_Ingestor SHALL return query results within 5 seconds for the most recent 10-minute window
4. THE Splunk_Ingestor SHALL store metrics in a format compatible with Splunk_AITK SPL commands (fit, apply, predict) so that the data can be used directly for model training without transformation
5. THE Splunk_Ingestor SHALL include field extractions and lookup definitions that enable Splunk_AITK to reference metrics fields as ML features

### Requirement 4: AI-Driven Prioritization Decision

**User Story:** As a cluster operator, I want an AI system to automatically decide which container to prioritize, so that I do not need to manually monitor and intervene.

#### Acceptance Criteria

1. THE AI_Decision_Engine SHALL execute a Decision_Cycle at a configurable interval (default: 30 seconds)
2. WHEN a Decision_Cycle executes, THE AI_Decision_Engine SHALL query Splunk for Scheduler_Metrics and Pod_Metrics from the most recent 10-minute window
3. WHEN a Decision_Cycle completes analysis, THE AI_Decision_Engine SHALL produce a prioritization decision identifying zero or more containers for HIGH_PRIORITY scheduling
4. THE AI_Decision_Engine SHALL assign a Confidence_Score to each prioritization decision
5. WHEN the Confidence_Score is below 0.5, THE AI_Decision_Engine SHALL retain the current prioritization state and log the low-confidence event
6. THE AI_Decision_Engine SHALL consider the following signals for prioritization: dispatch latency trends, CPU usage relative to requests, network traffic anomalies, and request latency degradation
7. THE AI_Decision_Engine SHALL support two scoring modes: a local weighted scoring model (Mode A) and a Splunk-native model trained via Splunk_AITK or Splunk_DSDL that is invoked via Splunk REST API (Mode B)
8. WHEN operating in Mode B, THE AI_Decision_Engine SHALL call the Splunk REST API to invoke the trained AITK model and use its output as the prioritization score
9. THE AI_Decision_Engine SHALL be queryable via Splunk_MCP_Server, allowing external AI applications to request decision explanations and current prioritization state

### Requirement 5: BPF Priority Map Update

**User Story:** As a cluster operator, I want AI decisions automatically applied to the scheduler, so that prioritization happens without manual intervention.

#### Acceptance Criteria

1. WHEN the AI_Decision_Engine produces a decision with Confidence_Score at or above 0.5, THE Priority_Updater SHALL update the BPF_Priority_Map with the cgroup ID(s) of the selected container(s)
2. WHEN the AI_Decision_Engine decides no container requires prioritization, THE Priority_Updater SHALL clear the BPF_Priority_Map to reset all containers to NORMAL_PRIORITY
3. IF the BPF_Priority_Map update fails, THEN THE Priority_Updater SHALL log the failure and retry within 5 seconds
4. THE Priority_Updater SHALL validate that the target cgroup ID exists before writing to the BPF_Priority_Map

### Requirement 6: Decision Observability and Logging

**User Story:** As a cluster operator, I want to understand why the AI made each prioritization decision, so that I can trust and audit the system.

#### Acceptance Criteria

1. WHEN a Decision_Cycle completes, THE AI_Decision_Engine SHALL write a Decision_Log entry containing: timestamp, selected container(s), Confidence_Score, and a human-readable reasoning summary
2. THE Decision_Log SHALL be queryable via Splunk search
3. THE AI_Decision_Engine SHALL expose a summary of the last 10 decisions via a REST endpoint (GET /decisions)
4. WHEN a prioritization change occurs (different container selected), THE AI_Decision_Engine SHALL include in the Decision_Log the metrics that triggered the change

### Requirement 7: Configuration and Safety

**User Story:** As a cluster operator, I want safety controls on the AI system, so that it cannot cause runaway priority changes.

#### Acceptance Criteria

1. THE AI_Decision_Engine SHALL support a configurable cooldown period (default: 60 seconds) between priority changes to prevent thrashing
2. WHERE an operator enables manual override mode, THE Priority_Updater SHALL ignore AI_Decision_Engine outputs and accept only manual inputs
3. THE AI_Decision_Engine SHALL limit priority changes to a maximum of 10 per hour
4. IF the AI_Decision_Engine has not received fresh metrics for more than 2 minutes, THEN THE AI_Decision_Engine SHALL enter a safe mode where no priority changes are made and the condition is logged

### Requirement 8: Splunk AI Model Training

**User Story:** As a data scientist, I want the prioritization model to be trainable and refinable using Splunk AITK or DSDL, so that the AI logic lives within the Splunk ecosystem and can be improved iteratively using collected metrics data.

#### Acceptance Criteria

1. THE AI_Decision_Engine SHALL support loading a trained model exported from Splunk_AITK using the SPL `fit` command
2. WHEN sufficient historical data (minimum 1 hour of metrics) is available in Splunk, THE Splunk_AITK SHALL be able to train a prioritization model using the `fit` command with the indexed Scheduler_Metrics and Pod_Metrics as features
3. WHERE Splunk_DSDL is available, THE AI_Decision_Engine SHALL support loading a deep learning model trained in a DSDL Jupyter notebook container
4. THE AI_Decision_Engine SHALL expose a model version identifier so operators can verify which trained model is active
5. WHEN a new model is trained in Splunk_AITK, THE AI_Decision_Engine SHALL support hot-reloading the updated model without service restart
6. THE Splunk_AITK model SHALL use the same feature set as the local scoring model: dispatch latency trends, CPU usage relative to requests, network traffic anomalies, and request latency degradation

### Requirement 9: Splunk MCP Server Integration

**User Story:** As a cluster operator, I want to query the AI's scheduling decisions using natural language through Splunk AI Assistant, so that I can understand and interact with the system's reasoning without writing SPL queries.

#### Acceptance Criteria

1. THE Splunk_MCP_Server SHALL expose the AI_Decision_Engine's current prioritization state as a queryable resource
2. WHEN an operator queries via Splunk AI Assistant asking about scheduling decisions, THE Splunk_MCP_Server SHALL return the current prioritization decision including selected containers, Confidence_Score, and reasoning
3. THE Splunk_MCP_Server SHALL support natural language queries about historical decisions (e.g., "Why was pod X prioritized 10 minutes ago?")
4. THE Splunk_MCP_Server SHALL expose a tool that allows external AI applications to request a prioritization recommendation for a specific set of containers
5. WHEN the Splunk_MCP_Server receives a query, THE AI_Decision_Engine SHALL respond within 2 seconds with the requested information
6. THE Splunk_MCP_Server SHALL authenticate requests using Splunk session tokens to prevent unauthorized access to scheduling decisions


### Requirement 10: Architecture Layer Separation

**User Story:** As a developer, I want the codebase organized into strict decoupled layers (sources, engine, actuators), so that I can test the decision logic without infrastructure dependencies and swap observability backends without rewriting the core algorithm.

#### Acceptance Criteria

1. THE system SHALL be organized into three layers: Sources (external I/O), Engine (decision logic), and Actuators (output/enforcement)
2. THE Sources layer SHALL encapsulate all external dependencies (Kubernetes API, metrics backends, BPF map reads) behind Go interfaces and return plain Go structs with no business logic
3. THE Engine layer SHALL contain all scoring and decision logic and SHALL be compilable and unit-testable without Kubernetes, Splunk, BPF, or network dependencies
4. THE Actuators layer SHALL consume Engine output via a defined `PriorityActuator` interface, with implementations for BPF map writing, REST API exposure, and logging
5. EACH layer boundary SHALL be defined by a Go interface (`MetricsSource`, `Scorer`, `PriorityActuator`) so that implementations are swappable at initialization time
6. THE Engine layer SHALL NOT import any package from the Sources or Actuators layers directly — all communication flows through the defined interfaces
7. WHEN a new metrics backend is added (e.g., Prometheus, Datadog, OpenTelemetry Collector), ONLY the Sources layer SHALL require modification; the Engine and Actuators layers SHALL remain unchanged

### Requirement 11: Mock and Offline Operating Mode

**User Story:** As a developer, I want to run the full QUACK decision loop locally without a live Kubernetes cluster, Splunk instance, or Linux kernel with sched_ext, so that I can develop, test, and debug the scoring logic on any machine.

#### Acceptance Criteria

1. THE system SHALL support a `--mode mock` CLI flag (or `QUACK_MODE=mock` environment variable) that runs the complete decision loop with synthetic data and no external dependencies
2. WHEN running in mock mode, THE Sources layer SHALL use a `MockMetricsSource` implementation that generates configurable synthetic metrics (CPU contention patterns, latency spikes, network anomalies)
3. WHEN running in mock mode, THE Actuators layer SHALL use a `DryRunActuator` that logs prioritization decisions to stdout or a file without requiring root privileges or a BPF filesystem
4. THE mock mode SHALL support replaying recorded metric streams from CSV or JSON files captured from real clusters, so that real-world scenarios can be reproduced offline
5. THE mock mode SHALL produce identical decision outputs given identical input metrics, ensuring deterministic and reproducible behavior for regression testing
6. THE system SHALL support a `--mode dry-run` variant that connects to real metrics sources but does NOT write to the BPF map, logging what it would do instead
7. THE mock mode SHALL be usable in CI pipelines (GitHub Actions or equivalent) without privileged containers, special kernel versions, or external service credentials

### Requirement 12: Structured Evaluation Framework

**User Story:** As a developer, I want an automated evaluation framework that measures QUACK's decision quality against defined scenarios, so that every change to the scoring algorithm has a measurable regression report.

#### Acceptance Criteria

1. THE project SHALL include an `evaluation/scenarios/` directory containing YAML-defined test scenarios, each specifying: workload configuration, contention pattern, expected prioritization target, acceptable time-to-correct-decision, and expected latency improvement range
2. EACH scenario SHALL define success criteria including: which pod should be prioritized, maximum time from contention onset to correct decision (e.g., ≤30 seconds), and minimum latency improvement threshold
3. THE evaluation framework SHALL replay scenarios in mock mode using the `MockMetricsSource` and produce a structured report containing: time-to-correct-decision, false positive count, false negative count, and decision confidence distribution
4. THE evaluation framework SHALL be executable via `go test ./evaluation/...` or a standalone command `quack-eval --scenario <name>` and SHALL exit with a non-zero code if any scenario fails its success criteria
5. WHEN a scoring algorithm change is proposed, THE evaluation framework SHALL produce a before/after comparison showing which scenarios improved, regressed, or remained unchanged
6. THE evaluation framework SHALL include at minimum these baseline scenarios: single-pod contention (Redis vs stress-ng), multi-pod contention (three latency-sensitive services competing), no-contention baseline (verify no false positives), and rapid workload switching (verify adaptation speed)
7. THE evaluation reports SHALL be machine-parseable (JSON) and human-readable (Markdown), suitable for inclusion in pull request reviews
