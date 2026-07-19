// Package ports defines the interfaces that form the boundaries between
// QUACK's three architectural layers: Sources, Engine, and Actuators.
//
// Rules:
//   - The engine layer depends ONLY on this package and models/.
//   - Sources implement MetricsSource (and optionally MetricsSink).
//   - Actuators implement PriorityActuator and DecisionSink.
//   - main.go (the composition root) wires concrete implementations together.
//
// This package must never import any other internal package except models/.
package ports

import (
	"context"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// --- Sources Layer Interfaces ---

// MetricsSource provides metrics to the decision engine.
// Implementations: LocalMetricsQuerier (in-memory), SplunkQuerier (REST API), MockMetricsSource (synthetic).
type MetricsSource interface {
	// QueryMetrics returns collected metrics within the given time window.
	QueryMetrics(ctx context.Context, window time.Duration) (*models.MetricsWindow, error)
}

// MetricsCollector gathers metrics from external systems and feeds them to a MetricsSource.
// This is the active collection side (polls K8s, reads BPF maps).
type MetricsCollector interface {
	// Start begins periodic collection. Blocks until ctx is cancelled.
	Start(ctx context.Context) error
}

// SchedulerMetricsReader reads scheduler state from BPF maps or a mock.
type SchedulerMetricsReader interface {
	Read() (*models.SchedulerSnapshot, error)
}

// PodMetricsReader reads pod metrics from Kubernetes or a mock.
type PodMetricsReader interface {
	Read(namespace string) ([]models.PodMetricsSnapshot, error)
}

// --- Engine Layer Interfaces ---

// Scorer evaluates containers and produces ranked scores.
// Implementations: LocalScorer (weighted formula), AITKScorer (ML model), MockScorer.
type Scorer interface {
	Score(metrics *models.MetricsWindow) []models.ScoredContainer
}

// DecisionEngine runs the AI decision loop.
type DecisionEngine interface {
	Start(ctx context.Context) error
	RunCycle(ctx context.Context) (*models.Decision, error)
	GetRecentDecisions(n int) []models.Decision
	GetCurrentState() *models.PrioritizationState
	ExplainDecision(cycleID string) (*models.DecisionExplanation, error)
}

// --- Actuators Layer Interfaces ---

// PriorityActuator applies scheduling decisions to the kernel.
// Implementations: BPFPriorityUpdater (real), DryRunActuator (logs only).
type PriorityActuator interface {
	// ApplyDecision writes the decision to the scheduling subsystem.
	ApplyDecision(ctx context.Context, decision *models.Decision) error

	// ClearPriority resets all containers to normal priority.
	ClearPriority(ctx context.Context) error
}

// MetricsSink forwards collected metrics to an external system for storage/dashboarding.
// Implementations: SplunkHECSink (real), NoOpSink (mock mode).
type MetricsSink interface {
	// SendBatch sends a batch of metric events to the external system.
	SendBatch(ctx context.Context, events []models.MetricEvent) error

	// IsHealthy returns true if the sink is reachable.
	IsHealthy(ctx context.Context) bool
}

// DecisionSink logs decisions to an external system.
// Implementations: SplunkDecisionLogger (real), StdoutDecisionLogger (mock/dev).
type DecisionSink interface {
	// LogDecision sends a decision record to the external system.
	LogDecision(ctx context.Context, decision *models.Decision) error
}
