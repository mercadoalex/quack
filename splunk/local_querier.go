package splunk

import (
	"context"
	"sync"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// LocalMetricsQuerier implements MetricsQuerier using an in-memory ring buffer
// of metrics collected by the local collector. This eliminates the need for
// the Splunk Search REST API (port 8089) — the decision engine reads directly
// from what the collector gathered.
type LocalMetricsQuerier struct {
	mu              sync.RWMutex
	podSnapshots    []models.PodMetricsSnapshot
	schedSnapshots  []models.SchedulerSnapshot
	maxSnapshots    int
}

// NewLocalMetricsQuerier creates a querier that stores metrics locally.
func NewLocalMetricsQuerier(maxSnapshots int) *LocalMetricsQuerier {
	return &LocalMetricsQuerier{
		podSnapshots:   make([]models.PodMetricsSnapshot, 0, maxSnapshots),
		schedSnapshots: make([]models.SchedulerSnapshot, 0, maxSnapshots),
		maxSnapshots:   maxSnapshots,
	}
}

// AddPodSnapshot adds a pod metrics snapshot to the local store.
func (q *LocalMetricsQuerier) AddPodSnapshot(snap models.PodMetricsSnapshot) {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.podSnapshots = append(q.podSnapshots, snap)
	if len(q.podSnapshots) > q.maxSnapshots {
		q.podSnapshots = q.podSnapshots[len(q.podSnapshots)-q.maxSnapshots:]
	}
}

// AddSchedulerSnapshot adds a scheduler snapshot to the local store.
func (q *LocalMetricsQuerier) AddSchedulerSnapshot(snap models.SchedulerSnapshot) {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.schedSnapshots = append(q.schedSnapshots, snap)
	if len(q.schedSnapshots) > q.maxSnapshots {
		q.schedSnapshots = q.schedSnapshots[len(q.schedSnapshots)-q.maxSnapshots:]
	}
}

// QueryMetrics returns metrics from the local store within the given time window.
func (q *LocalMetricsQuerier) QueryMetrics(ctx context.Context, window time.Duration) (*models.MetricsWindow, error) {
	q.mu.RLock()
	defer q.mu.RUnlock()

	cutoff := time.Now().Add(-window)

	metricsWindow := &models.MetricsWindow{
		Start: cutoff,
		End:   time.Now(),
	}

	for _, snap := range q.podSnapshots {
		if snap.Timestamp.After(cutoff) {
			metricsWindow.PodSnapshots = append(metricsWindow.PodSnapshots, snap)
		}
	}

	for _, snap := range q.schedSnapshots {
		if snap.Timestamp.After(cutoff) {
			metricsWindow.SchedulerSnapshots = append(metricsWindow.SchedulerSnapshots, snap)
		}
	}

	return metricsWindow, nil
}
