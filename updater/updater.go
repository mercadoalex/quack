package updater

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// PriorityUpdater applies AI decisions to the BPF priority map.
type PriorityUpdater interface {
	// ApplyDecision writes the decision to the BPF map.
	ApplyDecision(ctx context.Context, decision *models.Decision) error

	// ClearPriority resets all containers to NORMAL_PRIORITY.
	ClearPriority(ctx context.Context) error

	// SetManualOverride enables/disables manual override mode.
	SetManualOverride(enabled bool)

	// IsManualOverride returns current override state.
	IsManualOverride() bool
}

// priorityUpdater implements PriorityUpdater by writing to the BPF priority map.
type priorityUpdater struct {
	validator      CgroupValidator
	bpfMapPath     string
	manualOverride bool
	mu             sync.Mutex
}

// NewPriorityUpdater creates a new PriorityUpdater instance.
func NewPriorityUpdater(validator CgroupValidator, bpfMapPath string) PriorityUpdater {
	return &priorityUpdater{
		validator:  validator,
		bpfMapPath: bpfMapPath,
	}
}

// ApplyDecision validates cgroups and writes the decision to the BPF priority map.
//
// Behavior:
//  1. If manual override is active, returns an error.
//  2. If decision.Applied is false, returns nil (nothing to do).
//  3. If SelectedPods is empty, clears the priority map.
//  4. Validates each pod's cgroup ID via the CgroupValidator.
//  5. Filters out invalid cgroups (logs a warning for each).
//  6. If no valid cgroups remain after filtering, clears the priority map.
//  7. Writes valid cgroup IDs to the BPF map (with retry logic).
func (u *priorityUpdater) ApplyDecision(ctx context.Context, decision *models.Decision) error {
	u.mu.Lock()
	override := u.manualOverride
	u.mu.Unlock()

	if override {
		return fmt.Errorf("manual override active")
	}

	if !decision.Applied {
		return nil
	}

	if len(decision.SelectedPods) == 0 {
		return u.ClearPriority(ctx)
	}

	// Validate cgroup IDs for each selected pod.
	var validPods []models.SelectedPod
	for _, pod := range decision.SelectedPods {
		if u.validator.Exists(pod.CgroupID) {
			validPods = append(validPods, pod)
		} else {
			log.Printf("[WARN] cgroup ID %d for pod %s does not exist, skipping", pod.CgroupID, pod.PodName)
		}
	}

	// If no valid cgroups remain, clear the priority map.
	if len(validPods) == 0 {
		log.Printf("[INFO] no valid cgroups in decision %s, clearing priority map", decision.CycleID)
		return u.ClearPriority(ctx)
	}

	// Write valid cgroup IDs to BPF map with retry logic.
	return u.writeToBPFMap(ctx, validPods, decision.CycleID)
}

// ClearPriority resets all containers to NORMAL_PRIORITY by writing empty/zero
// to the BPF priority map.
func (u *priorityUpdater) ClearPriority(ctx context.Context) error {
	// For hackathon: log the clear operation since we cannot actually write
	// to BPF maps without the kernel module and sched_ext infrastructure.
	log.Printf("[INFO] clearing BPF priority map at %s (all containers reset to NORMAL_PRIORITY)", u.bpfMapPath)
	return nil
}

// SetManualOverride enables or disables manual override mode.
// When enabled, all AI-driven priority changes are blocked.
func (u *priorityUpdater) SetManualOverride(enabled bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.manualOverride = enabled
	log.Printf("[INFO] manual override set to %v", enabled)
}

// IsManualOverride returns the current manual override state.
func (u *priorityUpdater) IsManualOverride() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.manualOverride
}

// writeToBPFMap writes the valid cgroup IDs to the BPF priority map.
// Retries up to 3 times with a 5-second delay between attempts.
func (u *priorityUpdater) writeToBPFMap(ctx context.Context, pods []models.SelectedPod, cycleID string) error {
	const maxRetries = 3
	const retryDelay = 5 * time.Second

	var lastErr error
	for attempt := 1; attempt <= maxRetries; attempt++ {
		err := u.doWrite(ctx, pods, cycleID)
		if err == nil {
			return nil
		}

		lastErr = err
		log.Printf("[WARN] BPF map write attempt %d/%d failed for cycle %s: %v", attempt, maxRetries, cycleID, err)

		if attempt < maxRetries {
			select {
			case <-ctx.Done():
				return fmt.Errorf("context cancelled during BPF map write retry: %w", ctx.Err())
			case <-time.After(retryDelay):
				// Continue to next retry.
			}
		}
	}

	return fmt.Errorf("BPF map write failed after %d retries for cycle %s: %w", maxRetries, cycleID, lastErr)
}

// doWrite performs the actual BPF map write operation.
// For hackathon: logs the write since we cannot actually write to BPF maps
// without the kernel module and sched_ext infrastructure.
func (u *priorityUpdater) doWrite(ctx context.Context, pods []models.SelectedPod, cycleID string) error {
	// For hackathon: log the write operation.
	// In production, this would use the bpf() syscall or the existing Go agent's
	// interface to write cgroup IDs with HIGH_PRIORITY to the BPF map at u.bpfMapPath.
	log.Printf("[INFO] writing %d cgroup IDs to BPF priority map at %s for cycle %s", len(pods), u.bpfMapPath, cycleID)
	for _, pod := range pods {
		log.Printf("[INFO]   -> cgroup %d (%s) score=%.4f -> HIGH_PRIORITY", pod.CgroupID, pod.PodName, pod.Score)
	}
	return nil
}
