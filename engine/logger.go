package engine

import (
	"context"
	"os"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/ports"
)

// DecisionLogger sends decision log entries to an external sink.
type DecisionLogger struct {
	sink  ports.MetricsSink
	index string
}

// NewDecisionLogger creates a new DecisionLogger with the given sink and index.
func NewDecisionLogger(sink ports.MetricsSink, index string) *DecisionLogger {
	return &DecisionLogger{
		sink:  sink,
		index: index,
	}
}

// LogDecision sends a decision log entry to the configured sink.
func (l *DecisionLogger) LogDecision(ctx context.Context, decision *models.Decision) error {
	hostname, _ := os.Hostname()

	event := models.MetricEvent{
		Time:       float64(decision.Timestamp.Unix()),
		Host:       hostname,
		Source:     "ai_decision_engine",
		SourceType: "scx_mus:decision",
		Index:      l.index,
		Event:      decision,
	}

	return l.sink.SendBatch(ctx, []models.MetricEvent{event})
}
