package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/api"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/collector"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/config"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/engine"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/mcp"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/mock"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/ports"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/splunk"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/updater"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.Println("[INFO] QUACK — Quick Unified AI Container Kernel scheduler starting...")

	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("[FATAL] failed to load config: %v", err)
	}
	log.Printf("[INFO] configuration loaded (mode=%s)", cfg.Mode)

	// Wire components based on operating mode
	var (
		metricsSource    ports.MetricsSource
		metricsSink      ports.MetricsSink
		priorityActuator ports.PriorityActuator
		metricsCollector ports.MetricsCollector
	)

	switch cfg.Mode {
	case "mock":
		log.Println("[INFO] running in MOCK mode — synthetic metrics, dry-run actuator, no external deps")
		metricsSource = mock.NewMockMetricsSource()
		metricsSink = mock.NewNoOpSink()
		priorityActuator = mock.NewDryRunActuator()
		metricsCollector = nil // no collection needed in mock mode — source generates on query

	case "dry-run":
		log.Println("[INFO] running in DRY-RUN mode — real metrics, no BPF writes")
		localQuerier, coll := buildRealCollector(cfg)
		metricsSource = localQuerier
		metricsSink = splunk.NewHECClient(cfg.SplunkHECURL, cfg.SplunkHECToken)
		priorityActuator = mock.NewDryRunActuator()
		metricsCollector = coll

	default: // "live"
		log.Println("[INFO] running in LIVE mode — real metrics, real BPF writes")
		localQuerier, coll := buildRealCollector(cfg)
		metricsSource = localQuerier
		metricsSink = splunk.NewHECClient(cfg.SplunkHECURL, cfg.SplunkHECToken)
		validator := updater.NewFSCgroupValidator()
		priorityActuator = updater.NewPriorityUpdater(validator, cfg.BPFMapPath)
		metricsCollector = coll
	}

	// Build engine (mode-agnostic — depends only on interfaces)
	localScorer := engine.NewLocalScorer()
	var aitkScorer engine.Scorer
	if cfg.ScoringMode == "aitk" && cfg.AITKModelEndpoint != "" {
		aitkClient := splunk.NewAITKModelClient(cfg.AITKModelEndpoint, cfg.SplunkHECToken, cfg.AITKModelName)
		aitkScorer = engine.NewAITKScorer(aitkClient)
		log.Println("[INFO] AITK scorer enabled")
	}

	safety := engine.NewSafetyController(cfg.CooldownPeriod, cfg.MaxChangesPerHour, cfg.StaleDataTimeout)
	decisionEngine := engine.NewDecisionEngine(metricsSource, localScorer, aitkScorer, safety, cfg)

	decisionLogger := engine.NewDecisionLogger(metricsSink, cfg.SplunkIndex)
	apiServer := api.NewAPIServer(":8080", decisionEngine)

	var mcpServer *mcp.MCPServer
	if cfg.MCPEnabled {
		mcpServer = mcp.NewMCPServer(cfg.MCPListenAddr, decisionEngine, cfg.MCPAuthRequired, cfg.SplunkSearchURL)
		log.Printf("[INFO] MCP server enabled on %s", cfg.MCPListenAddr)
	}

	// Setup context with cancellation for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Listen for shutdown signals
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)

	var wg sync.WaitGroup

	// Start metrics collector (only in live/dry-run modes)
	if metricsCollector != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runWithRecovery("metricsCollector", func() {
				if err := metricsCollector.Start(ctx); err != nil && err != context.Canceled {
					log.Printf("[ERROR] metrics collector exited: %v", err)
				}
			})
		}()
	}

	// Start decision engine
	wg.Add(1)
	go func() {
		defer wg.Done()
		runWithRecovery("decisionEngine", func() {
			if err := decisionEngine.Start(ctx); err != nil && err != context.Canceled {
				log.Printf("[ERROR] decision engine exited: %v", err)
			}
		})
	}()

	// Start API server
	wg.Add(1)
	go func() {
		defer wg.Done()
		runWithRecovery("apiServer", func() {
			if err := apiServer.Start(ctx); err != nil && err != context.Canceled {
				log.Printf("[ERROR] API server exited: %v", err)
			}
		})
	}()

	// Start MCP server if enabled
	if mcpServer != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runWithRecovery("mcpServer", func() {
				if err := mcpServer.Start(ctx); err != nil && err != context.Canceled {
					log.Printf("[ERROR] MCP server exited: %v", err)
				}
			})
		}()
	}

	// Start decision application loop
	wg.Add(1)
	go func() {
		defer wg.Done()
		runWithRecovery("decisionApplier", func() {
			runDecisionApplier(ctx, decisionEngine, priorityActuator, decisionLogger, cfg)
		})
	}()

	log.Println("[INFO] all ducks in a row — QUACK is live, waiting for shutdown signal...")

	// Wait for shutdown signal
	sig := <-sigCh
	log.Printf("[INFO] received signal %v, initiating graceful shutdown...", sig)
	cancel()

	// Wait for all goroutines to finish with a timeout
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		log.Println("[INFO] graceful shutdown complete")
	case <-time.After(10 * time.Second):
		log.Println("[WARN] shutdown timed out after 10s, exiting")
	}
}

// buildRealCollector creates the real metrics collector and local querier
// for live and dry-run modes.
func buildRealCollector(cfg *config.Config) (*splunk.LocalMetricsQuerier, ports.MetricsCollector) {
	hecClient := splunk.NewHECClient(cfg.SplunkHECURL, cfg.SplunkHECToken)
	buffer := collector.NewEventBuffer(1000)
	schedulerReader := collector.NewBPFSchedulerReader(cfg.BPFMapPath)
	podReader := newPodReader()

	localQuerier := splunk.NewLocalMetricsQuerier(500)
	mc := collector.NewMetricsCollector(schedulerReader, podReader, hecClient, buffer, cfg)
	mc.SetLocalQuerier(localQuerier)

	return localQuerier, mc
}

// runDecisionApplier periodically fetches the latest decision and applies it
// via the priority actuator, then logs it.
func runDecisionApplier(
	ctx context.Context,
	de ports.DecisionEngine,
	actuator ports.PriorityActuator,
	logger *engine.DecisionLogger,
	cfg *config.Config,
) {
	ticker := time.NewTicker(cfg.DecisionInterval + 5*time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			decisions := de.GetRecentDecisions(1)
			if len(decisions) == 0 {
				continue
			}

			decision := &decisions[0]
			if !decision.Applied {
				continue
			}

			// Apply the decision via the actuator
			if err := actuator.ApplyDecision(ctx, decision); err != nil {
				log.Printf("[ERROR] failed to apply decision %s: %v", decision.CycleID, err)
				continue
			}

			// Log the decision
			if err := logger.LogDecision(ctx, decision); err != nil {
				log.Printf("[ERROR] failed to log decision %s: %v", decision.CycleID, err)
			}
		}
	}
}

// runWithRecovery wraps a function with panic recovery.
func runWithRecovery(name string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[PANIC] %s: %v", name, r)
		}
	}()
	fn()
}

// newPodReader attempts to create a Kubernetes pod reader using in-cluster config.
// Falls back to a no-op reader if not running inside a cluster.
func newPodReader() collector.PodMetricsReader {
	cfg, err := rest.InClusterConfig()
	if err != nil {
		log.Printf("[INFO] not running in-cluster, using no-op pod reader: %v", err)
		return &noOpPodReader{}
	}

	clientset, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		log.Printf("[WARN] failed to create k8s client, using no-op pod reader: %v", err)
		return &noOpPodReader{}
	}

	log.Println("[INFO] kubernetes pod metrics reader initialized")
	return collector.NewK8sPodMetricsReader(clientset)
}

// noOpPodReader returns empty metrics (used when not in a K8s cluster).
type noOpPodReader struct{}

func (r *noOpPodReader) Read(namespace string) ([]models.PodMetricsSnapshot, error) {
	return []models.PodMetricsSnapshot{}, nil
}
