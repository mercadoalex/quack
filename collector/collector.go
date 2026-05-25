package collector

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/config"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/splunk"
)

// MetricsCollector defines the interface for collecting and forwarding metrics.
type MetricsCollector interface {
	// Start begins periodic collection. Blocks until ctx is cancelled.
	Start(ctx context.Context) error

	// CollectSchedulerMetrics reads current scheduler state from BPF maps.
	CollectSchedulerMetrics() (*models.SchedulerSnapshot, error)

	// CollectPodMetrics reads current pod metrics from Kubernetes.
	CollectPodMetrics(namespace string) ([]models.PodMetricsSnapshot, error)

	// SetLocalQuerier sets the local metrics querier for the decision engine.
	SetLocalQuerier(q *splunk.LocalMetricsQuerier)
}

// metricsCollector is the concrete implementation of MetricsCollector.
type metricsCollector struct {
	schedulerReader SchedulerMetricsReader
	podReader       PodMetricsReader
	hecClient       splunk.HECClient
	buffer          *EventBuffer
	config          *config.Config
	localQuerier    *splunk.LocalMetricsQuerier
}

// NewMetricsCollector creates a new MetricsCollector with the given dependencies.
func NewMetricsCollector(
	schedulerReader SchedulerMetricsReader,
	podReader PodMetricsReader,
	hecClient splunk.HECClient,
	buffer *EventBuffer,
	cfg *config.Config,
) MetricsCollector {
	return &metricsCollector{
		schedulerReader: schedulerReader,
		podReader:       podReader,
		hecClient:       hecClient,
		buffer:          buffer,
		config:          cfg,
	}
}

// SetLocalQuerier sets the local metrics querier that the decision engine reads from.
func (mc *metricsCollector) SetLocalQuerier(q *splunk.LocalMetricsQuerier) {
	mc.localQuerier = q
}

// Start begins the periodic metrics collection loop. It blocks until ctx is cancelled.
func (mc *metricsCollector) Start(ctx context.Context) error {
	ticker := time.NewTicker(mc.config.MetricsInterval)
	defer ticker.Stop()

	log.Printf("metrics collector started, interval=%s, namespace=%s",
		mc.config.MetricsInterval, mc.config.TargetNamespace)

	for {
		select {
		case <-ctx.Done():
			log.Println("metrics collector stopped")
			return ctx.Err()
		case <-ticker.C:
			mc.collectAndForward(ctx)
		}
	}
}

// CollectSchedulerMetrics delegates to the scheduler reader.
func (mc *metricsCollector) CollectSchedulerMetrics() (*models.SchedulerSnapshot, error) {
	return mc.schedulerReader.Read()
}

// CollectPodMetrics delegates to the pod reader.
func (mc *metricsCollector) CollectPodMetrics(namespace string) ([]models.PodMetricsSnapshot, error) {
	return mc.podReader.Read(namespace)
}

// collectAndForward performs a single collection cycle: collects metrics, converts to events,
// and attempts to send them to Splunk HEC. On failure, events are buffered.
func (mc *metricsCollector) collectAndForward(ctx context.Context) {
	var events []models.MetricEvent
	hostname := getHostname()

	// Collect scheduler metrics
	schedulerSnapshot, err := mc.CollectSchedulerMetrics()
	if err != nil {
		log.Printf("failed to collect scheduler metrics: %v", err)
	} else {
		// Feed local querier for decision engine
		if mc.localQuerier != nil {
			mc.localQuerier.AddSchedulerSnapshot(*schedulerSnapshot)
		}
		event := models.MetricEvent{
			Time:       float64(schedulerSnapshot.Timestamp.Unix()),
			Host:       hostname,
			Source:     "scheduler",
			SourceType: "scx_mus:scheduler",
			Index:      mc.config.SplunkIndex,
			Event:      schedulerSnapshot,
		}
		events = append(events, event)
	}

	// Collect pod metrics
	podSnapshots, err := mc.CollectPodMetrics(mc.config.TargetNamespace)
	if err != nil {
		log.Printf("failed to collect pod metrics: %v", err)
	} else {
		for i := range podSnapshots {
			// Feed local querier for decision engine
			if mc.localQuerier != nil {
				mc.localQuerier.AddPodSnapshot(podSnapshots[i])
			}
			event := models.MetricEvent{
				Time:       float64(podSnapshots[i].Timestamp.Unix()),
				Host:       hostname,
				Source:     "kubernetes",
				SourceType: "scx_mus:pod",
				Index:      mc.config.SplunkIndex,
				Event:      &podSnapshots[i],
			}
			events = append(events, event)
		}
	}

	if len(events) == 0 {
		return
	}

	// Try to send events to HEC
	if err := mc.hecClient.SendBatch(ctx, events); err != nil {
		log.Printf("failed to send metrics batch to HEC, buffering %d events: %v", len(events), err)
		mc.buffer.AddBatch(events)
	}

	// If buffer has events and HEC is healthy, try to drain and send buffer
	if mc.buffer.Len() > 0 && mc.hecClient.IsHealthy(ctx) {
		buffered := mc.buffer.Drain()
		if len(buffered) > 0 {
			if err := mc.hecClient.SendBatch(ctx, buffered); err != nil {
				log.Printf("failed to send buffered events to HEC, re-buffering %d events: %v", len(buffered), err)
				mc.buffer.AddBatch(buffered)
			} else {
				log.Printf("successfully drained and sent %d buffered events", len(buffered))
			}
		}
	}
}

// getHostname returns the system hostname, or "unknown" if it cannot be determined.
func getHostname() string {
	hostname, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	return hostname
}
