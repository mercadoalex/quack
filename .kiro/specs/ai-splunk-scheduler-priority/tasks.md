# Implementation Plan: AI Splunk Scheduler Priority

## Overview

This plan implements the AI-powered scheduler priority system as a single Go binary that runs alongside the existing SCX_MUS scheduler agent. The implementation proceeds incrementally: data models and configuration first, then metrics collection, AI decision engine (dual-mode), priority updater, REST API, MCP integration, and finally wiring everything together. Each step builds on the previous and ends with integration.

## Tasks

- [x] 1. Set up project structure, dependencies, and core data models
  - [x] 1.1 Create Go module and directory structure
    - Initialize Go module for the AI priority service
    - Create package directories: `config/`, `collector/`, `engine/`, `updater/`, `api/`, `mcp/`, `models/`, `splunk/`
    - Add dependencies: `fuyufjh/splunk-hec-go`, `pgregory.net/rapid`, `github.com/stretchr/testify`, `k8s.io/client-go`
    - _Requirements: All_

  - [x] 1.2 Implement configuration loading
    - Create `config/config.go` with the `Config` struct and environment variable parsing
    - Implement defaults for all fields (DecisionInterval=30s, ConfidenceThreshold=0.5, ScoringMode="local", MCPEnabled=true, etc.)
    - Validate required fields (SplunkHECURL, SplunkHECToken, SplunkSearchURL)
    - _Requirements: 4.1, 7.1, 7.3, 7.4, 8.4_

  - [x] 1.3 Define core data model types
    - Create `models/metrics.go` with SchedulerSnapshot, PodMetricsSnapshot, MetricEvent, MetricsWindow
    - Create `models/decision.go` with Decision, SelectedPod, ScoredContainer, SafetyState
    - Create `models/aitk.go` with ContainerFeatures, ModelPrediction, ModelInfo, PrioritizationState, DecisionExplanation
    - Create `models/mcp.go` with MCPResource, MCPTool, MCPResponse
    - _Requirements: 1.1, 1.2, 1.3, 2.1, 2.2, 2.3, 4.3, 4.4, 6.1, 8.6, 9.1_

  - [ ]* 1.4 Write property test for metric serialization round-trip
    - **Property 1: Metric serialization round-trip**
    - Generate random SchedulerSnapshot and PodMetricsSnapshot, serialize to MetricEvent JSON, deserialize back, assert equivalence
    - **Validates: Requirements 1.4, 2.4**

  - [ ]* 1.5 Write unit tests for configuration loading
    - Test default values are applied correctly
    - Test environment variable overrides
    - Test validation of required fields
    - _Requirements: 4.1, 7.1_

- [x] 2. Implement Splunk HEC client and metrics buffering
  - [x] 2.1 Implement HEC client
    - Create `splunk/hec.go` implementing the HECClient interface
    - Implement SendBatch with correct HTTP request format (headers, JSON body, HEC token auth)
    - Implement IsHealthy endpoint check
    - _Requirements: 1.4, 2.4_

  - [x] 2.2 Implement ring buffer for metric events
    - Create `collector/buffer.go` with in-memory ring buffer (capacity: 1000 events)
    - Implement Add, Drain, and IsFull methods
    - Implement background retry goroutine (every 10 seconds)
    - Drop oldest events when buffer is full
    - _Requirements: 1.5_

  - [ ]* 2.3 Write property test for buffer preservation
    - **Property 2: Buffer preserves events on delivery failure**
    - Generate random event sequences with random HEC success/failure patterns, verify all events eventually delivered without duplication when buffer not full
    - **Validates: Requirements 1.5**

  - [ ]* 2.4 Write unit tests for HEC client
    - Test correct HTTP request format (headers, body structure)
    - Test error handling on network failure
    - Test IsHealthy with mock server
    - _Requirements: 1.4, 2.4_

- [x] 3. Implement Metrics Collector
  - [x] 3.1 Implement scheduler metrics collection
    - Create `collector/scheduler.go` implementing scheduler metrics reading from BPF maps
    - Read dispatch latency, vruntime distribution, and queue depth
    - Return SchedulerSnapshot with current timestamp
    - _Requirements: 1.1, 1.2, 1.3_

  - [x] 3.2 Implement Kubernetes pod metrics collection
    - Create `collector/kubernetes.go` implementing pod metrics reading from metrics-server API
    - Collect CPU usage, network bytes in/out, and request latency (p50, p95, p99)
    - Support namespace filtering via configuration
    - Handle new pod discovery within 30 seconds
    - _Requirements: 2.1, 2.2, 2.3, 2.5_

  - [x] 3.3 Implement MetricsCollector with periodic collection loop
    - Create `collector/collector.go` implementing the MetricsCollector interface
    - Start periodic collection at configured MetricsInterval (default 10s)
    - Format metrics as MetricEvent with proper source types ("scx_mus:scheduler", "scx_mus:pod")
    - Send batches to HEC client, fall back to buffer on failure
    - _Requirements: 1.4, 2.4, 3.1, 3.4_

  - [ ]* 3.4 Write unit tests for Metrics Collector
    - Test scheduler metrics parsing
    - Test Kubernetes metrics extraction from metrics-server response
    - Test MetricEvent formatting with correct source types
    - Test buffering behavior when HEC is unavailable
    - _Requirements: 1.1, 1.2, 1.3, 2.1, 2.2, 2.3_

- [x] 4. Checkpoint - Ensure all tests pass
  - Ensure all tests pass, ask the user if questions arise.

- [x] 5. Implement Splunk query client and AI Decision Engine (Mode A - Local Scoring)
  - [x] 5.1 Implement Splunk search/query client
    - Create `splunk/query.go` implementing the MetricsQuerier interface
    - Query Splunk REST API (`/services/search/jobs/export`) for metrics within a time window
    - Parse search results into MetricsWindow
    - _Requirements: 3.3, 4.2_

  - [x] 5.2 Implement local weighted scoring model (Mode A)
    - Create `engine/scorer_local.go` implementing the Scorer interface
    - Implement weighted scoring: dispatch latency trend (0.3), CPU usage ratio (0.25), network anomaly (0.2), request latency degradation (0.25)
    - Compute confidence from signal agreement
    - Return ScoredContainer list sorted by TotalScore descending
    - _Requirements: 4.6, 4.7_

  - [x] 5.3 Implement safety controls
    - Create `engine/safety.go` with SafetyState management
    - Implement cooldown period enforcement (default 60s between changes)
    - Implement rate limiting (max 10 changes per hour)
    - Implement stale data detection (no fresh metrics for > 2 minutes triggers safe mode)
    - _Requirements: 7.1, 7.3, 7.4_

  - [x] 5.4 Implement Decision Engine core loop
    - Create `engine/engine.go` implementing the DecisionEngine interface
    - Implement RunCycle: query metrics → score → apply safety checks → produce Decision
    - Implement Start with configurable DecisionInterval (default 30s)
    - Implement GetRecentDecisions with bounded cache (last 10)
    - Implement GetCurrentState and ExplainDecision for MCP integration
    - Mark Decision.Applied=false when confidence < 0.5 or safety checks fail
    - _Requirements: 4.1, 4.2, 4.3, 4.4, 4.5, 6.1, 6.3, 6.4_

  - [ ]* 5.5 Write property test for decision engine validity
    - **Property 3: Decision engine produces valid decisions**
    - Generate random MetricsWindow with 1-20 pods, verify Decision has valid ConfidenceScore in [0,1], non-empty Reasoning, and set Timestamp
    - **Validates: Requirements 4.3, 4.4**

  - [ ]* 5.6 Write property test for low confidence preservation
    - **Property 4: Low confidence preserves current state**
    - Generate MetricsWindow producing low-confidence decisions, verify Applied=false and no BPF map modification
    - **Validates: Requirements 4.5**

  - [ ]* 5.7 Write property test for signal sensitivity
    - **Property 5: All scoring signals contribute to decisions**
    - Generate MetricsWindow, independently increase one signal for one container, verify TotalScore changes
    - **Validates: Requirements 4.6**

  - [ ]* 5.8 Write property test for cooldown enforcement
    - **Property 10: Cooldown period enforcement**
    - Generate decision sequences, verify no two applied changes have timestamps closer than cooldown period
    - **Validates: Requirements 7.1**

  - [ ]* 5.9 Write property test for rate limit enforcement
    - **Property 12: Rate limit enforcement**
    - Generate decision sequences within 1-hour windows, verify at most 10 applied changes
    - **Validates: Requirements 7.3**

  - [ ]* 5.10 Write property test for stale data safe mode
    - **Property 13: Stale data triggers safe mode**
    - Generate MetricsWindow with stale timestamps, verify safe mode activation and Applied=false
    - **Validates: Requirements 7.4**

  - [ ]* 5.11 Write property test for decision cache bounding
    - **Property 9: Decision cache is bounded and ordered**
    - Generate N>10 decisions, verify cache contains exactly 10 most recent ordered by timestamp descending
    - **Validates: Requirements 6.3**

  - [ ]* 5.12 Write property test for decision log completeness
    - **Property 8: Decision log completeness**
    - Generate decision sequences with changing selections, verify all required fields present and PreviousPods populated on change
    - **Validates: Requirements 6.1, 6.4**

- [x] 6. Implement AITK Model Client and Mode B Scoring
  - [x] 6.1 Implement AITK model client
    - Create `splunk/aitk.go` implementing the AITKModelClient interface
    - Implement Predict: send ContainerFeatures to Splunk REST API, parse ModelPrediction response
    - Implement GetModelVersion and IsAvailable health check
    - Support model hot-reload at configured ModelReloadInterval
    - _Requirements: 4.8, 8.1, 8.4, 8.5_

  - [x] 6.2 Implement AITK scoring mode (Mode B)
    - Create `engine/scorer_aitk.go` implementing the Scorer interface using AITKModelClient
    - Extract ContainerFeatures from MetricsWindow (dispatch_latency_trend, cpu_usage_ratio, network_traffic_anomaly, request_latency_degradation)
    - Convert ModelPrediction results to ScoredContainer format
    - _Requirements: 4.7, 4.8, 8.6_

  - [x] 6.3 Implement scoring mode selection and fallback
    - Update Decision Engine to select scorer based on ScoringMode config ("local" or "aitk")
    - Implement fallback from Mode B to Mode A when AITK is unavailable
    - Record ScoringMode and ModelVersion in Decision
    - Note fallback in Decision.Reasoning field
    - _Requirements: 4.7, 4.8_

  - [ ]* 6.4 Write property test for AITK feature vector completeness
    - **Property 14: AITK feature vector completeness**
    - Generate random MetricsWindow, verify ContainerFeatures has all four required features with finite numeric values
    - **Validates: Requirements 8.6**

  - [ ]* 6.5 Write property test for scoring mode fallback
    - **Property 15: Scoring mode fallback**
    - Generate random MetricsWindow with mock AITK client returning errors, verify fallback to Mode A produces valid Decision
    - **Validates: Requirements 4.7, 4.8**

  - [ ]* 6.6 Write property test for dual-mode scoring equivalence
    - **Property 16: Dual-mode scoring equivalence on ranking**
    - Generate MetricsWindow with one container having all signals > 2σ above mean, verify both modes select same top container
    - **Validates: Requirements 4.7**

  - [ ]* 6.7 Write property test for model version tracking
    - **Property 19: Model version tracking consistency**
    - Generate sequences of model reloads and decision cycles, verify ModelInfo.Version matches the model that produced the most recent Decision
    - **Validates: Requirements 8.4, 8.5**

  - [ ]* 6.8 Write unit tests for AITK client
    - Test correct REST API request format for model invocation
    - Test feature extraction from MetricsWindow
    - Test model hot-reload behavior
    - Test error handling when AITK endpoint is unreachable
    - _Requirements: 4.8, 8.1, 8.5_

- [x] 7. Checkpoint - Ensure all tests pass
  - Ensure all tests pass, ask the user if questions arise.

- [x] 8. Implement Priority Updater
  - [x] 8.1 Implement cgroup validator
    - Create `updater/cgroup.go` implementing the CgroupValidator interface
    - Check cgroup existence via filesystem path
    - _Requirements: 5.4_

  - [x] 8.2 Implement Priority Updater
    - Create `updater/updater.go` implementing the PriorityUpdater interface
    - Implement ApplyDecision: validate cgroups, write to BPF map via agent interface
    - Implement ClearPriority: reset all containers to NORMAL_PRIORITY
    - Implement manual override mode (SetManualOverride/IsManualOverride)
    - Implement retry logic (max 3 retries, 5-second delay)
    - _Requirements: 5.1, 5.2, 5.3, 5.4, 7.2_

  - [ ]* 8.3 Write property test for valid cgroup enforcement
    - **Property 6: High-confidence decisions applied only for valid cgroups**
    - Generate decisions with mix of valid/invalid cgroup IDs, verify only valid cgroups are written to BPF map
    - **Validates: Requirements 5.1, 5.4**

  - [ ]* 8.4 Write property test for empty selection clearing
    - **Property 7: Empty selection clears priority map**
    - Generate decisions with empty SelectedPods and confidence ≥ 0.5, verify BPF map is cleared
    - **Validates: Requirements 5.2**

  - [ ]* 8.5 Write property test for manual override blocking
    - **Property 11: Manual override blocks all AI changes**
    - Generate random decisions with override enabled, verify no BPF map modifications regardless of confidence
    - **Validates: Requirements 7.2**

  - [ ]* 8.6 Write unit tests for Priority Updater
    - Test BPF map write retry timing and max attempts
    - Test manual override toggle behavior
    - Test cgroup validation filtering
    - _Requirements: 5.1, 5.3, 5.4, 7.2_

- [x] 9. Implement REST API and Decision Logging
  - [x] 9.1 Implement REST API server
    - Create `api/server.go` with HTTP server exposing GET /decisions endpoint
    - Return JSON array of last 10 Decision objects from the engine's cache
    - _Requirements: 6.3_

  - [x] 9.2 Implement decision logging to Splunk
    - Create `engine/logger.go` that sends Decision_Log entries to Splunk via HEC
    - Include timestamp, selected containers, ConfidenceScore, reasoning, and triggering metrics on change
    - _Requirements: 6.1, 6.2, 6.4_

  - [ ]* 9.3 Write unit tests for REST API
    - Test JSON response format for GET /decisions
    - Test empty decision list response
    - Test response with multiple decisions
    - _Requirements: 6.3_

- [x] 10. Implement Splunk MCP Integration
  - [x] 10.1 Implement MCP server and resource handlers
    - Create `mcp/server.go` implementing the MCPIntegration interface
    - Implement Start with configurable listen address (default :8081)
    - Expose MCP resources: `splunk://scheduler/current-state`, `splunk://scheduler/decisions/{cycleID}`, `splunk://scheduler/history`
    - _Requirements: 9.1, 9.2, 9.3_

  - [x] 10.2 Implement MCP tools and query handling
    - Implement `get_scheduling_recommendation` tool
    - Implement `explain_decision` tool
    - Implement `get_model_info` tool
    - Handle natural language queries by delegating to DecisionEngine.GetCurrentState and ExplainDecision
    - Ensure responses within 2 seconds
    - _Requirements: 9.2, 9.3, 9.4, 9.5_

  - [x] 10.3 Implement MCP authentication
    - Validate Splunk session tokens against Splunk REST API
    - Reject unauthenticated requests when MCPAuthRequired is true
    - Return authentication error without exposing decision data
    - _Requirements: 9.6_

  - [ ]* 10.4 Write property test for MCP query response completeness
    - **Property 17: MCP query response completeness**
    - Generate random PrioritizationState, verify response contains current decision, model info, and safety state with correct types
    - **Validates: Requirements 9.1, 9.2**

  - [ ]* 10.5 Write property test for MCP authentication enforcement
    - **Property 18: MCP authentication enforcement**
    - Generate random MCP requests with invalid/missing tokens, verify rejection without data exposure
    - **Validates: Requirements 9.6**

  - [ ]* 10.6 Write unit tests for MCP integration
    - Test MCP resource listing returns correct URIs and descriptions
    - Test token validation against mock Splunk endpoint
    - Test query handling with mock decision engine
    - _Requirements: 9.1, 9.4, 9.6_

- [x] 11. Checkpoint - Ensure all tests pass
  - Ensure all tests pass, ask the user if questions arise.

- [x] 12. Create Splunk Dashboard and App package
  - [x] 12.1 Create Splunk dashboard definition
    - Create `splunk-app/default/data/ui/views/scx_mus_dashboard.xml` with dashboard panels:
    - Panel 1: Current Priority Status — single value showing which pod is currently prioritized with confidence score
    - Panel 2: Priority Change Timeline — timechart of priority changes over last 24 hours
    - Panel 3: Decision Confidence Trend — line chart of confidence scores over time
    - Panel 4: Signal Breakdown — multi-series chart showing dispatch latency, CPU, network, and request latency signals per container
    - Panel 5: AI Reasoning Log — event table showing recent Decision_Log entries with reasoning text
    - Panel 6: Safety Status — single values for safe mode state, changes this hour, and cooldown remaining
    - All panels use SPL queries against the `scx_mus_metrics` index
    - _Requirements: 6.1, 6.2, 6.3_

  - [x] 12.2 Create Splunk App package structure
    - Create `splunk-app/default/app.conf` with app metadata (name: SCX_MUS AI Scheduler, version: 1.0.0)
    - Create `splunk-app/default/indexes.conf` defining the `scx_mus_metrics` index
    - Create `splunk-app/default/props.conf` with source type definitions for `scx_mus:scheduler` and `scx_mus:pod`
    - Create `splunk-app/default/transforms.conf` with field extractions for AITK compatibility
    - Create `splunk-app/default/savedsearches.conf` with AITK model training search (using `fit` command)
    - Create `splunk-app/metadata/default.meta` with permissions
    - _Requirements: 3.1, 3.4, 3.5, 8.2_

  - [x] 12.3 Create AITK model training saved search
    - Define SPL search that trains the prioritization model using `| fit RandomForestClassifier` on historical metrics
    - Features: dispatch_latency_trend, cpu_usage_ratio, network_traffic_anomaly, request_latency_degradation
    - Target: priority_needed (binary classification)
    - Schedule training to run daily or on-demand
    - Save model as `scx_mus_prioritizer` for use by Mode B scoring
    - _Requirements: 8.1, 8.2, 8.6_

- [x] 13. Wire components together and implement main entry point
  - [x] 13.1 Implement main.go with component initialization and lifecycle
    - Create `main.go` that loads config, initializes all components, and starts goroutines
    - Wire MetricsCollector → HECClient → Splunk
    - Wire MetricsQuerier → DecisionEngine → PriorityUpdater
    - Wire DecisionEngine → REST API
    - Wire DecisionEngine → MCP Integration
    - Implement graceful shutdown on SIGTERM/SIGINT
    - Implement panic recovery wrappers for each goroutine
    - _Requirements: All_

  - [x] 13.2 Implement Splunk OBI configuration documentation
    - Create `docs/obi-setup.md` with instructions for deploying Splunk OBI alongside the service
    - Document how OBI traces complement custom scheduler metrics
    - Document Splunk index configuration for AITK compatibility (field extractions, lookup definitions)
    - _Requirements: 3.4, 3.5_

  - [ ]* 13.3 Write integration tests for end-to-end decision cycle
    - Test full cycle: mock BPF metrics → collector → mock Splunk HEC → mock Splunk query → engine → updater → mock BPF map
    - Test Mode B cycle: metrics → mock AITK endpoint → decision → BPF map update
    - Test MCP query flow: query → MCP handler → decision engine → response
    - Test model hot-reload: verify new model version picked up without restart
    - _Requirements: 4.1, 4.2, 4.3, 5.1, 4.8, 9.2, 8.5_

- [x] 14. Final checkpoint - Ensure all tests pass
  - Ensure all tests pass, ask the user if questions arise.

## Notes

- Tasks marked with `*` are optional and can be skipped for faster MVP
- Each task references specific requirements for traceability
- Checkpoints ensure incremental validation
- Property tests validate universal correctness properties from the design document (19 properties total)
- Unit tests validate specific examples and edge cases
- The implementation uses Go as specified in the design document
- All property-based tests use `pgregory.net/rapid` with minimum 100 iterations
- The system is a single Go binary for hackathon deployment simplicity
