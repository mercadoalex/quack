package collector

import (
	"sync"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

const defaultBufferCapacity = 1000

// EventBuffer is an in-memory ring buffer for metric events.
// It is thread-safe and drops the oldest events when full.
type EventBuffer struct {
	events   []models.MetricEvent
	capacity int
	mu       sync.Mutex
}

// NewEventBuffer creates a new EventBuffer with the given capacity.
// If capacity is <= 0, the default capacity of 1000 is used.
func NewEventBuffer(capacity int) *EventBuffer {
	if capacity <= 0 {
		capacity = defaultBufferCapacity
	}
	return &EventBuffer{
		events:   make([]models.MetricEvent, 0, capacity),
		capacity: capacity,
	}
}

// Add adds a single event to the buffer. If the buffer is full, the oldest event is dropped.
func (b *EventBuffer) Add(event models.MetricEvent) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.events) >= b.capacity {
		// Drop the oldest event
		b.events = b.events[1:]
	}
	b.events = append(b.events, event)
}

// AddBatch adds multiple events to the buffer. For each event, if the buffer is full,
// the oldest event is dropped.
func (b *EventBuffer) AddBatch(events []models.MetricEvent) {
	b.mu.Lock()
	defer b.mu.Unlock()

	for _, event := range events {
		if len(b.events) >= b.capacity {
			b.events = b.events[1:]
		}
		b.events = append(b.events, event)
	}
}

// Drain returns all buffered events and clears the buffer.
func (b *EventBuffer) Drain() []models.MetricEvent {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.events) == 0 {
		return nil
	}

	drained := b.events
	b.events = make([]models.MetricEvent, 0, b.capacity)
	return drained
}

// Len returns the current number of events in the buffer.
func (b *EventBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()

	return len(b.events)
}

// IsFull returns true if the buffer is at capacity.
func (b *EventBuffer) IsFull() bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	return len(b.events) >= b.capacity
}
