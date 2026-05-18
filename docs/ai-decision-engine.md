# 🦆 How QUACK Makes Decisions

## The Decision Cycle

Every 30 seconds, QUACK runs a decision cycle:

```
Every 30s:
  1. Query Splunk → get last 10 minutes of metrics
  2. Score each container → weighted signals
  3. Safety checks → cooldown, rate limit, stale data
  4. Confidence check → is the AI sure enough?
  5. Act → write winner's cgroup ID to BPF map
```

The whole thing takes < 1 second from "metrics arrive" to "kernel priority changed."

## How Scoring Works (Mode A — Local Weighted Model)

For each container, QUACK computes 4 signals and combines them:

| Signal | Weight | What it measures | Logic |
|---|---|---|---|
| **Dispatch Latency Trend** | 30% | Is this container waiting longer to get CPU? | Slope of latency over the 10-min window. Rising = needs help. |
| **CPU Usage Ratio** | 25% | Is it near its CPU limit? | `CPUUsagePct / 100`. Higher = more starved. |
| **Network Traffic Anomaly** | 20% | Is it getting unusual traffic? | Z-score of network bytes. Spike = likely serving more requests. |
| **Request Latency Degradation** | 25% | Are its response times getting worse? | P95 latency normalized against all pods. Higher = degrading. |

**Final score** = `0.30 × latency + 0.25 × cpu + 0.20 × network + 0.25 × request_lat`

The container with the highest score wins.

## How Confidence is Calculated

Confidence answers: "How sure are we that this is the right container?"

Two factors:

- **Signal agreement** — If 4/4 signals point to the same container → high confidence. If only 1/4 → low.
- **Separation** — If the top container scores 0.85 and the second scores 0.40, that's a clear winner. If they're 0.60 vs 0.58, it's ambiguous.

**Formula:** `confidence = (signals_agreeing / 4) × 0.7 + separation_bonus + 0.1`

If confidence < 0.5 → QUACK does nothing (keeps current state). This prevents the AI from making changes when it's not sure.

## Safety Guards

Even with high confidence, QUACK won't act if:

| Guard | Default | Purpose |
|---|---|---|
| **Cooldown** | 60 seconds | Prevents thrashing between containers |
| **Rate limit** | 10 changes/hour | Caps total priority changes |
| **Stale data** | 2 minutes | Enters safe mode if no fresh metrics |
| **Manual override** | Off | Operator can disable AI decisions |

When any guard triggers, the decision is logged with `Applied=false` and the reasoning explains why.

## Mode B — Splunk AITK Trained Model

Same 4 input features, but instead of the weighted formula, QUACK sends them to a RandomForest model trained in Splunk:

```
Features → Splunk REST API → | apply scx_mus_prioritizer | → prediction
```

**Why Mode B is more powerful:**

The AITK model can learn non-linear patterns that the weighted formula misses:
- "High CPU + low network = batch job, don't prioritize"
- "High CPU + high network = serving traffic, prioritize"
- "Latency spike + normal CPU = network issue, not a scheduling problem"

**Fallback:** If the AITK model is unavailable (Splunk down, model not trained yet), QUACK automatically falls back to Mode A. The decision log notes "AITK fallback" in the reasoning.

**Model training:** The Splunk saved search `SCX_MUS Train Prioritization Model` runs every 6 hours, retraining the model on the latest 24 hours of data. The model improves over time as it sees more scheduling decisions and their outcomes.

## Decision Flow Diagram

```mermaid
flowchart TD
    START[Decision Cycle Starts] --> QUERY[Query Splunk for 10-min metrics]
    QUERY --> STALE{Metrics fresh?}
    STALE -->|No| SAFE[Safe Mode - do nothing]
    STALE -->|Yes| MODE{Scoring Mode?}
    MODE -->|local| SCORE_A[Weighted scoring model]
    MODE -->|aitk| SCORE_B[Call AITK model via REST]
    SCORE_B -->|Error| SCORE_A
    SCORE_A --> CONF{Confidence ≥ 0.5?}
    SCORE_B --> CONF
    CONF -->|No| SKIP[Keep current state]
    CONF -->|Yes| SAFETY{Safety checks pass?}
    SAFETY -->|No| BLOCK[Log reason, don't apply]
    SAFETY -->|Yes| APPLY["🦆 QUACK! Update BPF map"]
    APPLY --> LOG[Log decision to Splunk]
```

## Example Decision Output

```
🦆 QUACK! Prioritizing pod redis-master (confidence: 0.87)
  Signals: latency=0.92, cpu=0.78, network=0.85, request_lat=0.91
  Reasoning: pod redis-master scored highest (0.872) — all 4 signals agree
  Previous: nginx-frontend (now back to NORMAL_PRIORITY)
  Mode: local
  Cycle: a3f2b1c4-5d6e-7f8a-9b0c-1d2e3f4a5b6c
```

## What Happens After a Decision

1. **BPF map updated** — The kernel scheduler immediately starts giving 4x more CPU to the prioritized container
2. **Decision logged to Splunk** — Full audit trail with reasoning, signals, confidence
3. **REST API updated** — `GET /decisions` returns the latest 10 decisions
4. **MCP queryable** — Operators can ask "Why was redis-master prioritized?" via Splunk AI Assistant

## How the AI Improves Over Time

```
Week 1: Mode A (weighted formula) — works but can't learn patterns
Week 2: Enough data in Splunk → AITK trains first model
Week 3: Switch to Mode B → model learns from historical decisions
Week 4+: Model retrains every 6h → adapts to workload changes
```

The system bootstraps itself: Mode A collects data that trains Mode B, which then makes better decisions that generate better training data.
