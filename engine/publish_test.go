package engine

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/config"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/neutral"
)

type fakeQuerier struct{ err error }

func (f fakeQuerier) QueryMetrics(context.Context, time.Duration) (*models.MetricsWindow, error) {
	return &models.MetricsWindow{}, f.err
}

type fakeScorer struct{ out []models.ScoredContainer }

func (f fakeScorer) Score(*models.MetricsWindow) []models.ScoredContainer { return f.out }

type recorder struct {
	mu    sync.Mutex
	kinds []neutral.Kind
	got   []models.Decision
}

func (r *recorder) PublishDecision(k neutral.Kind, d models.Decision) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kinds = append(r.kinds, k)
	r.got = append(r.got, d)
}

func testCfg() *config.Config {
	return &config.Config{ScoringMode: "local", ConfidenceThreshold: 0.5, MetricsWindow: time.Minute, DecisionInterval: time.Minute, TargetNamespace: "prod"}
}

func TestEnginePublishesEachOutcome(t *testing.T) {
	scored := []models.ScoredContainer{{PodName: "web-1", CgroupID: 1, LatencyScore: 1, CPUScore: 1, NetworkScore: 1, RequestLatScore: 1, TotalScore: 1}}

	t.Run("applied", func(t *testing.T) {
		rec := &recorder{}
		e := NewDecisionEngine(fakeQuerier{}, fakeScorer{scored}, nil, NewSafetyController(time.Second, 10, time.Hour), testCfg(), WithEventPublisher(rec))
		d, err := e.RunCycle(context.Background())
		if err != nil || !d.Applied || len(rec.kinds) != 1 || rec.kinds[0] != neutral.KindPriorityDecided || !rec.got[0].Applied {
			t.Fatalf("err=%v kinds=%v", err, rec.kinds)
		}
	})
	t.Run("below confidence", func(t *testing.T) {
		rec := &recorder{}
		cfg := testCfg()
		cfg.ConfidenceThreshold = 2
		e := NewDecisionEngine(fakeQuerier{}, fakeScorer{scored}, nil, NewSafetyController(time.Second, 10, time.Hour), cfg, WithEventPublisher(rec))
		if _, err := e.RunCycle(context.Background()); err != nil || len(rec.kinds) != 1 || rec.got[0].Applied {
			t.Fatalf("err=%v kinds=%v", err, rec.kinds)
		}
	})
	t.Run("query failed", func(t *testing.T) {
		rec := &recorder{}
		e := NewDecisionEngine(fakeQuerier{err: errors.New("boom")}, fakeScorer{scored}, nil, NewSafetyController(time.Second, 10, time.Hour), testCfg(), WithEventPublisher(rec))
		if _, err := e.RunCycle(context.Background()); err == nil || len(rec.kinds) != 1 || rec.kinds[0] != neutral.KindQueryFailed {
			t.Fatalf("err=%v kinds=%v", err, rec.kinds)
		}
	})
	t.Run("safe mode", func(t *testing.T) {
		rec := &recorder{}
		e := NewDecisionEngine(fakeQuerier{}, fakeScorer{scored}, nil, NewSafetyController(time.Second, 10, -time.Hour), testCfg(), WithEventPublisher(rec))
		if d, err := e.RunCycle(context.Background()); err != nil || d.Applied || len(rec.kinds) != 1 || rec.kinds[0] != neutral.KindSafeMode {
			t.Fatalf("err=%v kinds=%v", err, rec.kinds)
		}
	})
	t.Run("no publisher behaves as before", func(t *testing.T) {
		e := NewDecisionEngine(fakeQuerier{}, fakeScorer{scored}, nil, NewSafetyController(time.Second, 10, time.Hour), testCfg())
		if d, err := e.RunCycle(context.Background()); err != nil || !d.Applied {
			t.Fatalf("err=%v", err)
		}
	})
}
