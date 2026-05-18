package engine

import (
	"context"
	"os"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/splunk"
)

// DecisionLogger sends decision log entries to Splunk via HEC.
type DecisionLogger struct {
	hecClient splunk.HECClient
	index     string
}

// NewDecisionLogger creates a new DecisionLogger with the given HEC client and index.
func NewDecisionLogger(hecClient splunk.HECClient, index string) *DecisionLogger {
	return &DecisionLogger{
		hecClient: hecClient,
		index:     index,
	}
}

// LogDecision sends a decision log entry to Splunk via HEC.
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

	return l.hecClient.SendBatch(ctx, []models.MetricEvent{event})
}
