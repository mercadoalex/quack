package engine

import (
	"math"
	"sort"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// Scorer defines the interface for scoring containers based on metrics.
type Scorer interface {
	Score(metrics *models.MetricsWindow) []models.ScoredContainer
}

// localScorer implements Mode A: a local weighted scoring model.
type localScorer struct{}

// NewLocalScorer creates a new local weighted scorer.
func NewLocalScorer() Scorer {
	return &localScorer{}
}

// Scoring weights
const (
	weightLatency    = 0.30
	weightCPU        = 0.25
	weightNetwork    = 0.20
	weightRequestLat = 0.25
)

// Score evaluates all containers and returns scored results sorted by TotalScore descending.
func (s *localScorer) Score(metrics *models.MetricsWindow) []models.ScoredContainer {
	if metrics == nil || len(metrics.PodSnapshots) == 0 {
		return nil
	}

	// Group pod snapshots by pod name to get the latest snapshot per pod
	podLatest := make(map[string]models.PodMetricsSnapshot)
	for _, snap := range metrics.PodSnapshots {
		existing, ok := podLatest[snap.PodName]
		if !ok || snap.Timestamp.After(existing.Timestamp) {
			podLatest[snap.PodName] = snap
		}
	}

	// Compute dispatch latency scores from scheduler snapshots
	latencyScores := s.computeLatencyScores(metrics.SchedulerSnapshots, podLatest)

	// Compute network scores (z-score based if multiple snapshots, else normalized)
	networkScores := s.computeNetworkScores(metrics.PodSnapshots, podLatest)

	// Build scored containers
	scored := make([]models.ScoredContainer, 0, len(podLatest))
	for podName, snap := range podLatest {
		latScore := latencyScores[snap.CgroupID]
		cpuScore := snap.CPUUsagePct / 100.0
		netScore := networkScores[podName]
		reqLatScore := s.normalizeRequestLatency(snap.LatencyP95ms, podLatest)

		totalScore := weightLatency*latScore +
			weightCPU*cpuScore +
			weightNetwork*netScore +
			weightRequestLat*reqLatScore

		scored = append(scored, models.ScoredContainer{
			PodName:         podName,
			CgroupID:        snap.CgroupID,
			LatencyScore:    latScore,
			CPUScore:        cpuScore,
			NetworkScore:    netScore,
			RequestLatScore: reqLatScore,
			TotalScore:      totalScore,
		})
	}

	// Sort by TotalScore descending
	sort.Slice(scored, func(i, j int) bool {
		return scored[i].TotalScore > scored[j].TotalScore
	})

	return scored
}

// computeLatencyScores computes a latency trend score for each cgroup based on
// dispatch latency changes across scheduler snapshots.
func (s *localScorer) computeLatencyScores(snapshots []models.SchedulerSnapshot, podLatest map[string]models.PodMetricsSnapshot) map[uint64]float64 {
	scores := make(map[uint64]float64)

	if len(snapshots) == 0 {
		return scores
	}

	// Collect all cgroup IDs from pods
	cgroupIDs := make(map[uint64]bool)
	for _, pod := range podLatest {
		cgroupIDs[pod.CgroupID] = true
	}

	if len(snapshots) < 2 {
		// With a single snapshot, use raw latency normalized by max
		var maxLat float64
		for cgID := range cgroupIDs {
			if lat, ok := snapshots[0].DispatchLatency[cgID]; ok && lat > maxLat {
				maxLat = lat
			}
		}
		if maxLat > 0 {
			for cgID := range cgroupIDs {
				if lat, ok := snapshots[0].DispatchLatency[cgID]; ok {
					scores[cgID] = lat / maxLat
				}
			}
		}
		return scores
	}

	// With multiple snapshots, compute trend (slope) for each cgroup
	// Use first and last snapshot to determine trend direction
	first := snapshots[0]
	last := snapshots[len(snapshots)-1]

	var maxTrend float64
	trends := make(map[uint64]float64)

	for cgID := range cgroupIDs {
		firstLat := first.DispatchLatency[cgID]
		lastLat := last.DispatchLatency[cgID]
		trend := lastLat - firstLat // positive = increasing latency
		trends[cgID] = trend
		if math.Abs(trend) > maxTrend {
			maxTrend = math.Abs(trend)
		}
	}

	// Normalize trends to [0, 1] where higher = more increasing latency
	if maxTrend > 0 {
		for cgID, trend := range trends {
			// Map from [-maxTrend, maxTrend] to [0, 1]
			scores[cgID] = (trend/maxTrend + 1.0) / 2.0
		}
	}

	return scores
}

// computeNetworkScores computes network anomaly scores using z-score if multiple
// snapshots are available, otherwise uses raw bytes normalized by max.
func (s *localScorer) computeNetworkScores(allSnapshots []models.PodMetricsSnapshot, podLatest map[string]models.PodMetricsSnapshot) map[string]float64 {
	scores := make(map[string]float64)

	// Collect all network bytes per pod across all snapshots
	podNetHistory := make(map[string][]float64)
	for _, snap := range allSnapshots {
		totalBytes := float64(snap.NetBytesIn + snap.NetBytesOut)
		podNetHistory[snap.PodName] = append(podNetHistory[snap.PodName], totalBytes)
	}

	for podName := range podLatest {
		history := podNetHistory[podName]
		if len(history) == 0 {
			scores[podName] = 0
			continue
		}

		if len(history) < 3 {
			// Not enough data for z-score, use normalized raw bytes
			latest := history[len(history)-1]
			var maxBytes float64
			for _, h := range podNetHistory {
				for _, b := range h {
					if b > maxBytes {
						maxBytes = b
					}
				}
			}
			if maxBytes > 0 {
				scores[podName] = latest / maxBytes
			}
			continue
		}

		// Compute z-score of latest value relative to history
		mean, stddev := meanStddev(history)
		latest := history[len(history)-1]
		if stddev > 0 {
			zScore := (latest - mean) / stddev
			// Normalize z-score to [0, 1] using sigmoid-like mapping
			scores[podName] = 1.0 / (1.0 + math.Exp(-zScore))
		} else {
			scores[podName] = 0.5 // no variance
		}
	}

	return scores
}

// normalizeRequestLatency normalizes a pod's P95 latency relative to all pods.
func (s *localScorer) normalizeRequestLatency(p95ms float64, podLatest map[string]models.PodMetricsSnapshot) float64 {
	var maxP95 float64
	for _, pod := range podLatest {
		if pod.LatencyP95ms > maxP95 {
			maxP95 = pod.LatencyP95ms
		}
	}
	if maxP95 <= 0 {
		return 0
	}
	return p95ms / maxP95
}

// meanStddev computes the mean and standard deviation of a slice of float64.
func meanStddev(values []float64) (float64, float64) {
	if len(values) == 0 {
		return 0, 0
	}

	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(len(values))

	var variance float64
	for _, v := range values {
		diff := v - mean
		variance += diff * diff
	}
	variance /= float64(len(values))

	return mean, math.Sqrt(variance)
}
