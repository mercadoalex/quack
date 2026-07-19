package engine

import (
	"context"
	"math"
	"sort"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// AITKModelClient defines the interface for interacting with an AITK/DSDL model.
// This interface is defined here so the engine layer has no dependency on the
// splunk/ package. The splunk.aitkClient implements this interface.
type AITKModelClient interface {
	Predict(ctx context.Context, features []models.ContainerFeatures) ([]models.ModelPrediction, error)
	GetModelVersion(ctx context.Context) (string, error)
	IsAvailable(ctx context.Context) bool
}

// aitkScorer implements Mode B: scoring via the Splunk AITK/DSDL model.
type aitkScorer struct {
	client AITKModelClient
}

// NewAITKScorer creates a new AITK-based scorer.
func NewAITKScorer(client AITKModelClient) Scorer {
	return &aitkScorer{client: client}
}

// Score extracts features from the MetricsWindow, sends them to the AITK model,
// and returns scored containers sorted by TotalScore descending.
// Returns nil on error (caller handles fallback).
func (s *aitkScorer) Score(metrics *models.MetricsWindow) []models.ScoredContainer {
	if metrics == nil || len(metrics.PodSnapshots) == 0 {
		return nil
	}

	features := s.extractFeatures(metrics)
	if len(features) == 0 {
		return nil
	}

	predictions, err := s.client.Predict(context.Background(), features)
	if err != nil {
		return nil
	}

	scored := make([]models.ScoredContainer, 0, len(predictions))
	for _, pred := range predictions {
		scored = append(scored, models.ScoredContainer{
			PodName:    pred.PodName,
			CgroupID:   pred.CgroupID,
			TotalScore: pred.PriorityScore,
		})
	}

	sort.Slice(scored, func(i, j int) bool {
		return scored[i].TotalScore > scored[j].TotalScore
	})

	return scored
}

// extractFeatures builds ContainerFeatures for each unique pod in the MetricsWindow.
func (s *aitkScorer) extractFeatures(metrics *models.MetricsWindow) []models.ContainerFeatures {
	// Group pod snapshots by pod name to get the latest snapshot per pod
	podLatest := make(map[string]models.PodMetricsSnapshot)
	for _, snap := range metrics.PodSnapshots {
		existing, ok := podLatest[snap.PodName]
		if !ok || snap.Timestamp.After(existing.Timestamp) {
			podLatest[snap.PodName] = snap
		}
	}

	// Compute dispatch latency trends from scheduler snapshots
	latencyTrends := s.computeLatencyTrends(metrics.SchedulerSnapshots, podLatest)

	// Compute network traffic anomaly (z-score)
	networkAnomalies := s.computeNetworkAnomalies(metrics.PodSnapshots, podLatest)

	// Compute request latency degradation (P95 increase ratio)
	reqLatDegradation := s.computeRequestLatencyDegradation(metrics.PodSnapshots, podLatest)

	features := make([]models.ContainerFeatures, 0, len(podLatest))
	for podName, snap := range podLatest {
		features = append(features, models.ContainerFeatures{
			CgroupID:                  snap.CgroupID,
			PodName:                   podName,
			DispatchLatencyTrend:      latencyTrends[snap.CgroupID],
			CPUUsageRatio:             snap.CPUUsagePct / 100.0,
			NetworkTrafficAnomaly:     networkAnomalies[podName],
			RequestLatencyDegradation: reqLatDegradation[podName],
		})
	}

	return features
}

// computeLatencyTrends computes the dispatch latency slope for each cgroup.
func (s *aitkScorer) computeLatencyTrends(snapshots []models.SchedulerSnapshot, podLatest map[string]models.PodMetricsSnapshot) map[uint64]float64 {
	trends := make(map[uint64]float64)

	if len(snapshots) < 2 {
		return trends
	}

	first := snapshots[0]
	last := snapshots[len(snapshots)-1]

	for _, pod := range podLatest {
		cgID := pod.CgroupID
		firstLat := first.DispatchLatency[cgID]
		lastLat := last.DispatchLatency[cgID]
		trends[cgID] = lastLat - firstLat
	}

	return trends
}

// computeNetworkAnomalies computes z-score of network traffic for each pod.
func (s *aitkScorer) computeNetworkAnomalies(allSnapshots []models.PodMetricsSnapshot, podLatest map[string]models.PodMetricsSnapshot) map[string]float64 {
	anomalies := make(map[string]float64)

	// Collect network bytes history per pod
	podNetHistory := make(map[string][]float64)
	for _, snap := range allSnapshots {
		totalBytes := float64(snap.NetBytesIn + snap.NetBytesOut)
		podNetHistory[snap.PodName] = append(podNetHistory[snap.PodName], totalBytes)
	}

	for podName := range podLatest {
		history := podNetHistory[podName]
		if len(history) < 2 {
			anomalies[podName] = 0
			continue
		}

		mean, stddev := meanStddev(history)
		latest := history[len(history)-1]
		if stddev > 0 {
			anomalies[podName] = (latest - mean) / stddev
		} else {
			anomalies[podName] = 0
		}
	}

	return anomalies
}

// computeRequestLatencyDegradation computes P95 increase ratio (latest / average).
func (s *aitkScorer) computeRequestLatencyDegradation(allSnapshots []models.PodMetricsSnapshot, podLatest map[string]models.PodMetricsSnapshot) map[string]float64 {
	degradation := make(map[string]float64)

	// Collect P95 history per pod
	podP95History := make(map[string][]float64)
	for _, snap := range allSnapshots {
		if snap.LatencyP95ms > 0 {
			podP95History[snap.PodName] = append(podP95History[snap.PodName], snap.LatencyP95ms)
		}
	}

	for podName, snap := range podLatest {
		history := podP95History[podName]
		if len(history) < 2 || snap.LatencyP95ms <= 0 {
			degradation[podName] = 0
			continue
		}

		// Compute average of all historical P95 values
		var sum float64
		for _, v := range history {
			sum += v
		}
		avg := sum / float64(len(history))

		if avg > 0 {
			degradation[podName] = snap.LatencyP95ms / avg
		} else {
			degradation[podName] = 0
		}
	}

	return degradation
}

// clampFinite ensures a float64 is finite, returning 0 if NaN or Inf.
func clampFinite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}
