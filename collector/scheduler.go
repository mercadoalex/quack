package collector

import (
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// SchedulerMetricsReader defines the interface for reading scheduler metrics from BPF maps.
type SchedulerMetricsReader interface {
	Read() (*models.SchedulerSnapshot, error)
}

// bpfSchedulerReader is a stub implementation that reads from BPF maps.
// For the hackathon, this returns empty/zero metrics since we can't read
// actual BPF maps without the kernel module running.
type bpfSchedulerReader struct {
	mapPath string
}

// NewBPFSchedulerReader creates a new SchedulerMetricsReader that reads from the given BPF map path.
// Currently returns a stub implementation that produces empty metrics.
func NewBPFSchedulerReader(mapPath string) SchedulerMetricsReader {
	return &bpfSchedulerReader{
		mapPath: mapPath,
	}
}

// Read returns a SchedulerSnapshot with current timestamp and empty metrics.
// This stub will be replaced with real BPF map reading when deployed on a node
// with the SCX_MUS scheduler.
func (r *bpfSchedulerReader) Read() (*models.SchedulerSnapshot, error) {
	return &models.SchedulerSnapshot{
		Timestamp:       time.Now(),
		DispatchLatency: make(map[uint64]float64),
		VruntimeDist:    make(map[uint64]uint64),
		QueueDepth:      0,
	}, nil
}
