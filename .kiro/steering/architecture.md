---
inclusion: auto
---

# Architecture Rules

QUACK follows a strict three-layer architecture. Respect these boundaries in all code changes.

## Layers

1. **Sources** (`collector/`, future `sources/`) — External I/O only. Kubernetes API, metrics backends, BPF map reads. Returns plain Go structs. No business logic, no scoring, no decision-making.

2. **Engine** (`engine/`) — Pure decision logic. Takes metrics structs in, produces decision structs out. MUST be compilable and testable without Kubernetes, Splunk, BPF, or network dependencies. No imports from sources or actuators — communicate through interfaces only.

3. **Actuators** (`updater/`, `api/`, future `actuators/`) — Consumes engine output. Writes BPF maps, serves REST API, logs decisions. Never makes scoring decisions.

## Rules

- The engine layer MUST NOT import any package that requires external infrastructure (K8s client, HTTP clients for backends, BPF libraries).
- All layer boundaries are defined by Go interfaces: `MetricsSource`, `Scorer`, `PriorityActuator`.
- New metrics backends (Prometheus, Datadog, OTel) go in sources only — engine and actuators stay untouched.
- New output targets (new APIs, alerting, dashboards) go in actuators only.
- When adding a new dependency, ask: "Does the engine still compile alone?" If not, the dependency belongs in a different layer.

## Mock Mode

- `--mode mock` or `QUACK_MODE=mock` runs the full loop with synthetic metrics and a dry-run actuator.
- Mock implementations live in a `mock/` package (or `_test.go` files) and implement the same interfaces as real sources/actuators.
- The engine produces identical output regardless of whether sources are real or mock — this is a testable invariant.
- CI runs in mock mode. No test should require a live cluster, Splunk credentials, or root privileges.

## Evaluation

- Scoring changes MUST include an eval run showing before/after on baseline scenarios.
- Scenarios live in `evaluation/scenarios/*.yaml`.
- Reports are generated in JSON (machine) and Markdown (human-readable).
- A scenario failure (regression beyond threshold) blocks the change.
