# 🦆 QUACK — Splunk OBI Setup Guide

## What is Splunk OBI?

Splunk OpenTelemetry eBPF Instrumentation (OBI) provides zero-code, kernel-level observability for Linux workloads. It uses eBPF probes to capture system-level telemetry — network calls, file I/O, scheduling events — without modifying application code.

OBI produces OpenTelemetry-compatible traces and metrics that flow directly into Splunk Observability Cloud or a local Splunk Enterprise instance via HEC.

## Deploying OBI alongside the AI Priority Service

### Prerequisites

- Kubernetes cluster with Linux nodes (kernel 5.8+)
- Splunk Enterprise or Splunk Cloud with HEC enabled
- Helm 3.x

### Deploy OBI as a DaemonSet

```bash
helm repo add splunk-otel-collector https://signalfx.github.io/splunk-otel-collector-chart
helm install splunk-obi splunk-otel-collector/splunk-otel-collector \
  --set="splunkObservability.accessToken=<YOUR_TOKEN>" \
  --set="splunkObservability.realm=<YOUR_REALM>" \
  --set="agent.ebpf.enabled=true" \
  --set="clusterName=<YOUR_CLUSTER>"
```

OBI runs on every node as a DaemonSet, capturing eBPF-level data from the same nodes where the AI Priority Service operates.

### Co-location with QUACK

Deploy QUACK as a DaemonSet on the same nodes:

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: quack
spec:
  selector:
    matchLabels:
      app: quack
  template:
    spec:
      hostPID: true
      containers:
        - name: quack
          image: ghcr.io/patos-ufscar/quack:latest
          securityContext:
            privileged: true
          volumeMounts:
            - name: bpf-maps
              mountPath: /sys/fs/bpf
      volumes:
        - name: bpf-maps
          hostPath:
            path: /sys/fs/bpf
```

Both OBI and QUACK access the same kernel-level data paths, giving you correlated visibility.

## How OBI Traces Complement Custom Scheduler Metrics

| Data Source | What It Captures | Use Case |
|---|---|---|
| OBI traces | Network latency, syscall durations, TCP retransmits | Baseline application behavior |
| QUACK metrics | BPF scheduler dispatch latency, vruntime distribution, queue depth | Scheduler-specific decisions |
| Combined | Full picture from application request to kernel scheduling | Root cause analysis across layers |

OBI traces show *why* a container is slow (network issues, disk I/O). QUACK metrics show *how* the scheduler responds (dispatch latency changes, priority adjustments). Together they close the observability gap between application and kernel.

## Splunk Index Configuration for AITK Compatibility

For the AITK/DSDL ML models to work with both OBI and scheduler data, configure a shared index:

```ini
# indexes.conf
[scx_mus_metrics]
homePath = $SPLUNK_DB/scx_mus_metrics/db
coldPath = $SPLUNK_DB/scx_mus_metrics/colddb
thawedPath = $SPLUNK_DB/scx_mus_metrics/thaweddb
maxDataSize = auto_high_volume
frozenTimePeriodInSecs = 604800
```

Set the `SPLUNK_INDEX` environment variable to `scx_mus_metrics` for both OBI and QUACK so all telemetry lands in the same index. This allows AITK models to correlate OBI traces with scheduler metrics in a single SPL query:

```spl
index=scx_mus_metrics (sourcetype="scx_mus:scheduler" OR sourcetype="otel:traces")
| eval layer=case(sourcetype=="scx_mus:scheduler", "kernel", 1==1, "application")
| timechart span=10s avg(dispatch_latency_us) as sched_lat, avg(duration_ms) as app_lat by layer
```

This unified view is what powers the AITK model's ability to predict which containers need priority boosts before latency degrades.
