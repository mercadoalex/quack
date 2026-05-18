package models

import "time"

// ContainerFeatures represents the feature vector sent to the AITK model.
type ContainerFeatures struct {
	CgroupID                    uint64  `json:"cgroup_id"`
	PodName                     string  `json:"pod_name"`
	DispatchLatencyTrend        float64 `json:"dispatch_latency_trend"`
	CPUUsageRatio               float64 `json:"cpu_usage_ratio"`
	NetworkTrafficAnomaly       float64 `json:"network_traffic_anomaly"`
	RequestLatencyDegradation   float64 `json:"request_latency_degradation"`
}

// ModelPrediction represents the AITK model's output for one container.
type ModelPrediction struct {
	CgroupID        uint64  `json:"cgroup_id"`
	PodName         string  `json:"pod_name"`
	PriorityScore   float64 `json:"priority_score"`
	ConfidenceScore float64 `json:"confidence_score"`
}

// ModelInfo describes the currently active AITK model.
type ModelInfo struct {
	ModelName    string    `json:"model_name"`
	Version      string    `json:"version"`
	TrainedAt    time.Time `json:"trained_at"`
	Algorithm    string    `json:"algorithm"`
	FeatureCount int       `json:"feature_count"`
	Mode         string    `json:"mode"`
}

// PrioritizationState represents the current state exposed via MCP.
type PrioritizationState struct {
	CurrentDecision *Decision   `json:"current_decision"`
	ModelInfo       ModelInfo   `json:"model_info"`
	SafetyState     SafetyState `json:"safety_state"`
	UptimeSeconds   float64     `json:"uptime_seconds"`
}

// DecisionExplanation provides a detailed explanation for MCP queries.
type DecisionExplanation struct {
	CycleID         string                        `json:"cycle_id"`
	Decision        *Decision                     `json:"decision"`
	FeatureValues   []ContainerFeatures           `json:"feature_values"`
	ModelOutput     []ModelPrediction             `json:"model_output,omitempty"`
	SignalBreakdown map[string]map[string]float64 `json:"signal_breakdown"`
}
