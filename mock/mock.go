// Package mock provides synthetic/offline implementations of all port interfaces.
// Used for development, testing, and CI — no external dependencies required.
package mock

import (
	"context"
	"fmt"
	"log"
	"math"
	"math/rand"
	"sync"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// --- MockMetricsSource ---

// MockMetricsSource generates synthetic metrics simulating pod contention scenarios.
// It implements ports.MetricsSource.
type MockMetricsSource struct {
	mu        sync.RWMutex
	pods      []mockPod
	startTime time.Time
	rng       *rand.Rand
}

type mockPod struct {
	name     string
	cgroupID uint64
	// Base characteristics
	baseCPU      float64 // base CPU usage %
	baseLatency  float64 // base P95 latency ms
	baseNetwork  float64 // base network bytes
	isContending bool    // whether this pod is currently under contention
}

// NewMockMetricsSource creates a synthetic metrics source simulating a typical scenario:
// a latency-sensitive Redis pod competing with a CPU-hungry stress-ng pod.
func NewMockMetricsSource() *MockMetricsSource {
	return &MockMetricsSource{
		pods: []mockPod{
			{name: "redis-target-7f8b9c6d4-x2k9m", cgroupID: 1001, baseCPU: 15.0, baseLatency: 0.5, baseNetwork: 50000, isContending: true},
			{name: "stress-noise-5d4c3b2a1-m7n8p", cgroupID: 1002, baseCPU: 85.0, baseLatency: 0.0, baseNetwork: 1000, isContending: false},
			{name: "payment-api-9e8d7c6b5-q4r3s", cgroupID: 1003, baseCPU: 30.0, baseLatency: 5.0, baseNetwork: 120000, isContending: false},
		},
		startTime: time.Now(),
		rng:       rand.New(rand.NewSource(42)),
	}
}

// QueryMetrics returns synthetic metrics for the configured pods.
func (m *MockMetricsSource) QueryMetrics(ctx context.Context, window time.Duration) (*models.MetricsWindow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	now := time.Now()
	elapsed := now.Sub(m.startTime).Seconds()

	metricsWindow := &models.MetricsWindow{
		Start: now.Add(-window),
		End:   now,
	}

	// Generate multiple snapshots across the window to simulate history
	numSnapshots := 6
	interval := window / time.Duration(numSnapshots)

	for i := 0; i < numSnapshots; i++ {
		snapTime := now.Add(-window).Add(time.Duration(i) * interval)

		// Generate scheduler snapshot
		dispatchLatency := make(map[uint64]float64)
		vruntimeDist := make(map[uint64]uint64)
		for _, pod := range m.pods {
			// Simulate dispatch latency increasing under contention
			latency := 50.0 + m.rng.Float64()*20.0
			if pod.isContending {
				// Contending pod sees increasing dispatch latency over time
				latency += math.Sin(elapsed/30.0) * 100.0
			}
			dispatchLatency[pod.cgroupID] = latency
			vruntimeDist[pod.cgroupID] = uint64(1000 + m.rng.Intn(500))
		}
		metricsWindow.SchedulerSnapshots = append(metricsWindow.SchedulerSnapshots, models.SchedulerSnapshot{
			Timestamp:       snapTime,
			DispatchLatency: dispatchLatency,
			VruntimeDist:    vruntimeDist,
			QueueDepth:      4 + m.rng.Intn(3),
		})

		// Generate pod snapshots
		for _, pod := range m.pods {
			cpuJitter := (m.rng.Float64() - 0.5) * 5.0
			latencyJitter := m.rng.Float64() * 0.2
			networkJitter := m.rng.Float64() * 5000.0

			cpu := pod.baseCPU + cpuJitter
			p95 := pod.baseLatency + latencyJitter
			netBytes := pod.baseNetwork + networkJitter

			// Contending pod sees latency spikes
			if pod.isContending {
				p95 += math.Sin(elapsed/20.0) * 3.0
				cpu += 10.0
			}

			metricsWindow.PodSnapshots = append(metricsWindow.PodSnapshots, models.PodMetricsSnapshot{
				Timestamp:    snapTime,
				PodName:      pod.name,
				Namespace:    "default",
				CgroupID:     pod.cgroupID,
				CPUUsagePct:  math.Max(0, math.Min(100, cpu)),
				NetBytesIn:   uint64(math.Max(0, netBytes*0.6)),
				NetBytesOut:  uint64(math.Max(0, netBytes*0.4)),
				LatencyP50ms: math.Max(0, p95*0.6),
				LatencyP95ms: math.Max(0, p95),
				LatencyP99ms: math.Max(0, p95*1.3),
			})
		}
	}

	return metricsWindow, nil
}

// --- DryRunActuator ---

// DryRunActuator logs what it would do without writing to any BPF map.
// It implements ports.PriorityActuator.
type DryRunActuator struct {
	mu        sync.Mutex
	decisions []models.Decision
}

// NewDryRunActuator creates a new DryRunActuator.
func NewDryRunActuator() *DryRunActuator {
	return &DryRunActuator{
		decisions: make([]models.Decision, 0),
	}
}

// ApplyDecision logs the decision without actually writing to a BPF map.
func (a *DryRunActuator) ApplyDecision(ctx context.Context, decision *models.Decision) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !decision.Applied {
		return nil
	}

	log.Printf("[DRY-RUN] Would write %d cgroup IDs to BPF priority map:", len(decision.SelectedPods))
	for _, pod := range decision.SelectedPods {
		log.Printf("[DRY-RUN]   -> cgroup %d (%s) score=%.4f -> HIGH_PRIORITY", pod.CgroupID, pod.PodName, pod.Score)
	}

	a.decisions = append(a.decisions, *decision)
	return nil
}

// ClearPriority logs that it would clear priority.
func (a *DryRunActuator) ClearPriority(ctx context.Context) error {
	log.Println("[DRY-RUN] Would clear BPF priority map (all containers back to normal)")
	return nil
}

// GetAppliedDecisions returns all decisions that were "applied" in dry-run mode.
func (a *DryRunActuator) GetAppliedDecisions() []models.Decision {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]models.Decision, len(a.decisions))
	copy(out, a.decisions)
	return out
}

// --- NoOpSink ---

// NoOpSink discards all events. Implements ports.MetricsSink.
type NoOpSink struct{}

// NewNoOpSink creates a sink that discards events.
func NewNoOpSink() *NoOpSink {
	return &NoOpSink{}
}

// SendBatch discards events and returns nil.
func (s *NoOpSink) SendBatch(ctx context.Context, events []models.MetricEvent) error {
	return nil
}

// IsHealthy always returns true.
func (s *NoOpSink) IsHealthy(ctx context.Context) bool {
	return true
}

// --- StdoutDecisionSink ---

// StdoutDecisionSink prints decisions to stdout. Implements ports.DecisionSink.
type StdoutDecisionSink struct{}

// NewStdoutDecisionSink creates a decision sink that prints to stdout.
func NewStdoutDecisionSink() *StdoutDecisionSink {
	return &StdoutDecisionSink{}
}

// LogDecision prints the decision summary to stdout.
func (s *StdoutDecisionSink) LogDecision(ctx context.Context, decision *models.Decision) error {
	if !decision.Applied {
		return nil
	}
	for _, pod := range decision.SelectedPods {
		fmt.Printf("[DECISION] %s | pod=%s cgroup=%d score=%.4f confidence=%.2f mode=%s\n",
			decision.Timestamp.Format(time.RFC3339),
			pod.PodName, pod.CgroupID, pod.Score,
			decision.ConfidenceScore, decision.ScoringMode)
	}
	return nil
}
