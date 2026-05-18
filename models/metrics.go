package models

import "time"

// SchedulerSnapshot represents a point-in-time view of scheduler state.
type SchedulerSnapshot struct {
	Timestamp       time.Time          `json:"timestamp"`
	DispatchLatency map[uint64]float64 `json:"dispatch_latency_us"`
	VruntimeDist    map[uint64]uint64  `json:"vruntime_dist"`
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
	Time       float64     `json:"time"`
	Host       string      `json:"host"`
	Source     string      `json:"source"`
	SourceType string      `json:"sourcetype"`
	Index      string      `json:"index"`
	Event      interface{} `json:"event"`
}

// MetricsWindow holds aggregated metrics for the decision engine.
type MetricsWindow struct {
	Start              time.Time            `json:"start"`
	End                time.Time            `json:"end"`
	SchedulerSnapshots []SchedulerSnapshot  `json:"scheduler_snapshots"`
	PodSnapshots       []PodMetricsSnapshot `json:"pod_snapshots"`
}
