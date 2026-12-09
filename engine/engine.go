package engine

import (
	"context"
	"fmt"
	"log"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/config"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/neutral"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/splunk"
)

// DecisionEngine defines the interface for the AI decision loop.
type DecisionEngine interface {
	Start(ctx context.Context) error
	RunCycle(ctx context.Context) (*models.Decision, error)
	GetRecentDecisions(n int) []models.Decision
	GetCurrentState() *models.PrioritizationState
	ExplainDecision(cycleID string) (*models.DecisionExplanation, error)
}

// decisionEngine is the concrete implementation of DecisionEngine.
type decisionEngine struct {
	querier         splunk.MetricsQuerier
	scorer          Scorer
	aitkScorer      Scorer
	safety          *SafetyController
	config          *config.Config
	decisions       []models.Decision
	currentDecision *models.Decision
	startTime       time.Time
	publisher       EventPublisher
	mu              sync.RWMutex
}

// EventPublisher receives each decision as a neutral event candidate. It must not block and
// must not fail the decision loop. *neutral.Publisher implements it.
type EventPublisher interface {
	PublishDecision(kind neutral.Kind, d models.Decision)
}

// Option customizes a decision engine.
type Option func(*decisionEngine)

// WithEventPublisher sets the neutral event publisher. Without it no event is produced.
func WithEventPublisher(p EventPublisher) Option {
	return func(e *decisionEngine) { e.publisher = p }
}

// NewDecisionEngine creates a new DecisionEngine with the given dependencies.
// aitkScorer may be nil if AITK mode is not configured.
func NewDecisionEngine(querier splunk.MetricsQuerier, localScorer Scorer, aitkScorer Scorer, safety *SafetyController, cfg *config.Config, opts ...Option) DecisionEngine {
	e := &decisionEngine{
		querier:    querier,
		scorer:     localScorer,
		aitkScorer: aitkScorer,
		safety:     safety,
		config:     cfg,
		decisions:  make([]models.Decision, 0, 10),
		startTime:  time.Now(),
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

// publish hands a recorded decision to the neutral event publisher, if one is set.
func (e *decisionEngine) publish(kind neutral.Kind, d *models.Decision) {
	if e.publisher != nil {
		e.publisher.PublishDecision(kind, *d)
	}
}

// Start begins the decision loop, running a cycle at each DecisionInterval tick.
// Blocks until ctx is cancelled.
func (e *decisionEngine) Start(ctx context.Context) error {
	ticker := time.NewTicker(e.config.DecisionInterval)
	defer ticker.Stop()

	// Run an initial cycle immediately
	if _, err := e.RunCycle(ctx); err != nil {
		// Log but don't fail on first cycle error
		_ = err
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if _, err := e.RunCycle(ctx); err != nil {
				// Log error but continue running
				_ = err
			}
		}
	}
}

// RunCycle executes a single decision cycle.
func (e *decisionEngine) RunCycle(ctx context.Context) (*models.Decision, error) {
	now := time.Now()
	cycleID := uuid.New().String()

	// 1. Query metrics
	metrics, err := e.querier.QueryMetrics(ctx, e.config.MetricsWindow)
	if err != nil {
		decision := &models.Decision{
			Timestamp:       now,
			CycleID:         cycleID,
			ConfidenceScore: 0,
			Reasoning:       fmt.Sprintf("failed to query metrics: %v", err),
			Applied:         false,
			ScoringMode:     e.config.ScoringMode,
			Signals:         make(map[string]float64),
		}
		e.addDecision(decision)
		e.publish(neutral.KindQueryFailed, decision)
		return decision, err
	}

	// 2. Update safety metrics time
	e.safety.UpdateMetricsTime(now)

	// 3. Check for stale data
	if e.safety.IsStale(now) {
		log.Println("🦆 quack... (safe mode: no fresh metrics, staying quiet)")
		decision := &models.Decision{
			Timestamp:       now,
			CycleID:         cycleID,
			ConfidenceScore: 0,
			Reasoning:       "safe mode: stale data",
			Applied:         false,
			ScoringMode:     e.config.ScoringMode,
			Signals:         make(map[string]float64),
		}
		e.addDecision(decision)
		e.publish(neutral.KindSafeMode, decision)
		return decision, nil
	}

	// 4. Score containers with mode selection and fallback
	var scored []models.ScoredContainer
	scoringMode := e.config.ScoringMode
	fallbackOccurred := false

	if scoringMode == "aitk" && e.aitkScorer != nil {
		scored = e.aitkScorer.Score(metrics)
		if len(scored) == 0 {
			// Fallback to local scorer
			scored = e.scorer.Score(metrics)
			scoringMode = "local"
			fallbackOccurred = true
		}
	} else {
		scored = e.scorer.Score(metrics)
		scoringMode = "local"
	}

	// 5. Build decision
	decision := e.buildDecision(now, cycleID, scored, scoringMode, fallbackOccurred)

	// 6. Check safety controls
	if canApply, reason := e.safety.CanApplyChange(now); !canApply {
		decision.Applied = false
		decision.Reasoning = fmt.Sprintf("safety check failed: %s; %s", reason, decision.Reasoning)
		e.addDecision(decision)
		e.publish(neutral.KindPriorityDecided, decision)
		return decision, nil
	}

	// 7. Check confidence threshold
	if decision.ConfidenceScore < e.config.ConfidenceThreshold {
		decision.Applied = false
		decision.Reasoning = fmt.Sprintf("confidence %.2f below threshold %.2f; %s",
			decision.ConfidenceScore, e.config.ConfidenceThreshold, decision.Reasoning)
		e.addDecision(decision)
		e.publish(neutral.KindPriorityDecided, decision)
		return decision, nil
	}

	// 8. Apply the decision
	decision.Applied = true
	e.safety.RecordChange(now)

	log.Printf("🦆 QUACK! Prioritizing pod %s (confidence: %.2f)", decision.SelectedPods[0].PodName, decision.ConfidenceScore)

	e.addDecision(decision)
	e.publish(neutral.KindPriorityDecided, decision)
	return decision, nil
}

// buildDecision constructs a Decision from scored containers.
func (e *decisionEngine) buildDecision(now time.Time, cycleID string, scored []models.ScoredContainer, scoringMode string, fallbackOccurred bool) *models.Decision {
	decision := &models.Decision{
		Timestamp:   now,
		CycleID:     cycleID,
		ScoringMode: scoringMode,
		Signals:     make(map[string]float64),
	}

	if len(scored) == 0 {
		decision.ConfidenceScore = 0
		decision.Reasoning = "no containers to score"
		return decision
	}

	// Select top scorer(s) - take the top container
	topContainer := scored[0]
	decision.SelectedPods = []models.SelectedPod{
		{
			PodName:  topContainer.PodName,
			CgroupID: topContainer.CgroupID,
			Score:    topContainer.TotalScore,
		},
	}

	// Record signals from top container
	decision.Signals["latency_score"] = topContainer.LatencyScore
	decision.Signals["cpu_score"] = topContainer.CPUScore
	decision.Signals["network_score"] = topContainer.NetworkScore
	decision.Signals["request_lat_score"] = topContainer.RequestLatScore

	// Compute confidence from signal agreement
	decision.ConfidenceScore = computeConfidence(scored)

	// Build reasoning
	decision.Reasoning = fmt.Sprintf("pod %s scored highest (%.3f) with signals: latency=%.2f, cpu=%.2f, network=%.2f, request_lat=%.2f",
		topContainer.PodName, topContainer.TotalScore,
		topContainer.LatencyScore, topContainer.CPUScore,
		topContainer.NetworkScore, topContainer.RequestLatScore)

	// Set previous pods if the selection changed
	e.mu.RLock()
	if e.currentDecision != nil && len(e.currentDecision.SelectedPods) > 0 {
		if !samePods(e.currentDecision.SelectedPods, decision.SelectedPods) {
			decision.PreviousPods = e.currentDecision.SelectedPods
		}
	}
	e.mu.RUnlock()

	// Note fallback in reasoning if it occurred
	if fallbackOccurred {
		decision.Reasoning = fmt.Sprintf("AITK fallback to local scorer; %s", decision.Reasoning)
	}

	return decision
}

// computeConfidence derives confidence from signal agreement.
// If multiple signals point to the same container being the top scorer, confidence is higher.
func computeConfidence(scored []models.ScoredContainer) float64 {
	if len(scored) == 0 {
		return 0
	}

	if len(scored) == 1 {
		// Single container - confidence based on absolute score
		return math.Min(scored[0].TotalScore, 1.0)
	}

	top := scored[0]

	// Count how many individual signals agree that this container is the top
	signalAgreement := 0
	totalSignals := 4

	// Check each signal independently
	maxLatency := top.LatencyScore
	maxCPU := top.CPUScore
	maxNetwork := top.NetworkScore
	maxReqLat := top.RequestLatScore

	for _, s := range scored[1:] {
		if s.LatencyScore > maxLatency {
			maxLatency = s.LatencyScore
		}
		if s.CPUScore > maxCPU {
			maxCPU = s.CPUScore
		}
		if s.NetworkScore > maxNetwork {
			maxNetwork = s.NetworkScore
		}
		if s.RequestLatScore > maxReqLat {
			maxReqLat = s.RequestLatScore
		}
	}

	if top.LatencyScore >= maxLatency {
		signalAgreement++
	}
	if top.CPUScore >= maxCPU {
		signalAgreement++
	}
	if top.NetworkScore >= maxNetwork {
		signalAgreement++
	}
	if top.RequestLatScore >= maxReqLat {
		signalAgreement++
	}

	// Confidence = proportion of signals that agree + separation from second place
	agreementRatio := float64(signalAgreement) / float64(totalSignals)

	// Add separation bonus: how far ahead is the top scorer
	separation := top.TotalScore - scored[1].TotalScore
	separationBonus := math.Min(separation*2.0, 0.3) // cap at 0.3 bonus

	confidence := agreementRatio*0.7 + separationBonus + 0.1 // base 0.1
	return math.Min(confidence, 1.0)
}

// samePods checks if two pod selections are the same.
func samePods(a, b []models.SelectedPod) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].PodName != b[i].PodName || a[i].CgroupID != b[i].CgroupID {
			return false
		}
	}
	return true
}

// addDecision adds a decision to the cache, keeping at most 10 entries.
func (e *decisionEngine) addDecision(decision *models.Decision) {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.currentDecision = decision
	e.decisions = append(e.decisions, *decision)

	// Keep only the last 10 decisions
	if len(e.decisions) > 10 {
		e.decisions = e.decisions[len(e.decisions)-10:]
	}
}

// GetRecentDecisions returns the last n decisions from the cache.
func (e *decisionEngine) GetRecentDecisions(n int) []models.Decision {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if n <= 0 || len(e.decisions) == 0 {
		return nil
	}

	if n > len(e.decisions) {
		n = len(e.decisions)
	}

	// Return the most recent n decisions (newest first)
	result := make([]models.Decision, n)
	for i := 0; i < n; i++ {
		result[i] = e.decisions[len(e.decisions)-1-i]
	}
	return result
}

// GetCurrentState returns the current prioritization state for MCP queries.
func (e *decisionEngine) GetCurrentState() *models.PrioritizationState {
	e.mu.RLock()
	defer e.mu.RUnlock()

	modelName := "local_weighted_scorer"
	mode := e.config.ScoringMode
	version := ""

	// If current decision used AITK, reflect that
	if e.currentDecision != nil {
		mode = e.currentDecision.ScoringMode
		version = e.currentDecision.ModelVersion
		if e.currentDecision.ScoringMode == "aitk" {
			modelName = "aitk_ml_model"
		}
	}

	state := &models.PrioritizationState{
		CurrentDecision: e.currentDecision,
		ModelInfo: models.ModelInfo{
			ModelName: modelName,
			Mode:      mode,
			Version:   version,
		},
		SafetyState:   e.safety.GetState(),
		UptimeSeconds: time.Since(e.startTime).Seconds(),
	}

	return state
}

// ExplainDecision returns a detailed explanation for a specific decision by cycle ID.
func (e *decisionEngine) ExplainDecision(cycleID string) (*models.DecisionExplanation, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	for i := range e.decisions {
		if e.decisions[i].CycleID == cycleID {
			d := e.decisions[i]
			podName := "unknown"
			if len(d.SelectedPods) > 0 {
				podName = d.SelectedPods[0].PodName
			}
			explanation := &models.DecisionExplanation{
				CycleID:  cycleID,
				Decision: &d,
				SignalBreakdown: map[string]map[string]float64{
					podName: d.Signals,
				},
			}
			return explanation, nil
		}
	}

	return nil, fmt.Errorf("decision with cycle ID %s not found", cycleID)
}

