package models

import "time"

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
	ScoringMode     string             `json:"scoring_mode"`
	ModelVersion    string             `json:"model_version,omitempty"`
}

// SelectedPod identifies a container chosen for prioritization.
type SelectedPod struct {
	PodName  string  `json:"pod_name"`
	CgroupID uint64  `json:"cgroup_id"`
	Score    float64 `json:"score"`
}

// ScoredContainer is the output of the scoring model for one container.
type ScoredContainer struct {
	PodName         string  `json:"pod_name"`
	CgroupID        uint64  `json:"cgroup_id"`
	LatencyScore    float64 `json:"latency_score"`
	CPUScore        float64 `json:"cpu_score"`
	NetworkScore    float64 `json:"network_score"`
	RequestLatScore float64 `json:"request_lat_score"`
	TotalScore      float64 `json:"total_score"`
}

// SafetyState tracks rate limiting and cooldown state.
type SafetyState struct {
	LastChangeTime  time.Time `json:"last_change_time"`
	ChangesThisHour int       `json:"changes_this_hour"`
	HourWindowStart time.Time `json:"hour_window_start"`
	LastMetricsTime time.Time `json:"last_metrics_time"`
	InSafeMode      bool      `json:"in_safe_mode"`
}
