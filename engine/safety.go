package engine

import (
	"sync"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// SafetyController enforces safety constraints on priority changes.
type SafetyController struct {
	state            models.SafetyState
	cooldownPeriod   time.Duration
	maxChangesPerHour int
	staleDataTimeout time.Duration
	mu               sync.Mutex
}

// NewSafetyController creates a new SafetyController with the given parameters.
func NewSafetyController(cooldown time.Duration, maxChanges int, staleTimeout time.Duration) *SafetyController {
	return &SafetyController{
		cooldownPeriod:   cooldown,
		maxChangesPerHour: maxChanges,
		staleDataTimeout: staleTimeout,
		state: models.SafetyState{
			HourWindowStart: time.Now(),
		},
	}
}

// CanApplyChange checks whether a priority change is allowed at the given time.
// Returns false with a reason string if the change is blocked.
func (sc *SafetyController) CanApplyChange(now time.Time) (bool, string) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	// Check cooldown period
	if !sc.state.LastChangeTime.IsZero() {
		elapsed := now.Sub(sc.state.LastChangeTime)
		if elapsed < sc.cooldownPeriod {
			return false, "cooldown period not elapsed"
		}
	}

	// Check rate limit - reset window if hour has passed
	if now.Sub(sc.state.HourWindowStart) >= time.Hour {
		sc.state.ChangesThisHour = 0
		sc.state.HourWindowStart = now
	}

	if sc.state.ChangesThisHour >= sc.maxChangesPerHour {
		return false, "rate limit exceeded: max changes per hour reached"
	}

	return true, ""
}

// RecordChange records that a priority change was applied at the given time.
func (sc *SafetyController) RecordChange(now time.Time) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	sc.state.LastChangeTime = now

	// Reset window if hour has passed
	if now.Sub(sc.state.HourWindowStart) >= time.Hour {
		sc.state.ChangesThisHour = 0
		sc.state.HourWindowStart = now
	}

	sc.state.ChangesThisHour++
}

// UpdateMetricsTime updates the timestamp of the last received metrics.
func (sc *SafetyController) UpdateMetricsTime(t time.Time) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	sc.state.LastMetricsTime = t
	sc.state.InSafeMode = false
}

// IsStale returns true if the last metrics time is older than the stale data timeout.
func (sc *SafetyController) IsStale(now time.Time) bool {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	if sc.state.LastMetricsTime.IsZero() {
		// No metrics received yet - consider stale
		sc.state.InSafeMode = true
		return true
	}

	stale := now.Sub(sc.state.LastMetricsTime) > sc.staleDataTimeout
	sc.state.InSafeMode = stale
	return stale
}

// GetState returns a copy of the current safety state.
func (sc *SafetyController) GetState() models.SafetyState {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	return sc.state
}
