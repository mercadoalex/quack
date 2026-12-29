package main

import (
	"context"
	"errors"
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
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/neutral"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/splunk"
	"github.com/patos-ufscar/ai-splunk-scheduler-priority/updater"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.Println("[INFO] 🦆 QUACK — Quick Unified AI Container Kernel scheduler starting...")
	log.Println("[INFO] Built by Alex 🦆 for the Splunk AI Hackathon 2025")

	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("[FATAL] failed to load config: %v", err)
	}
	log.Println("[INFO] configuration loaded successfully")

	// Initialize components
	hecClient := splunk.NewHECClient(cfg.SplunkHECURL, cfg.SplunkHECToken)
	buffer := collector.NewEventBuffer(1000)
	schedulerReader := collector.NewBPFSchedulerReader(cfg.BPFMapPath)

	// Pod reader: try in-cluster config, fallback to no-op reader
	podReader := newPodReader()

	metricsCollector := collector.NewMetricsCollector(schedulerReader, podReader, hecClient, buffer, cfg)

	// Use local metrics querier — feeds decision engine directly from collector data.
	// This eliminates the need for Splunk Search REST API (port 8089).
	// The collector still sends data to Splunk HEC for the dashboard, but the
	// decision engine reads from the local in-memory store.
	localQuerier := splunk.NewLocalMetricsQuerier(500)
	metricsCollector.SetLocalQuerier(localQuerier)

	localScorer := engine.NewLocalScorer()

	// AITK scorer: only initialize if configured
	var aitkScorer engine.Scorer
	if cfg.ScoringMode == "aitk" && cfg.AITKModelEndpoint != "" {
		aitkClient := splunk.NewAITKModelClient(cfg.AITKModelEndpoint, cfg.SplunkHECToken, cfg.AITKModelName)
		aitkScorer = engine.NewAITKScorer(aitkClient)
		log.Println("[INFO] AITK scorer enabled")
	}

	safety := engine.NewSafetyController(cfg.CooldownPeriod, cfg.MaxChangesPerHour, cfg.StaleDataTimeout)

	// Neutral titanops events. Off by default (TITANOPS_EVENTS_MODE unset = disabled, no network call).
	// An invalid setting stops startup rather than silently sending or silently dropping.
	eventEmitter, eventCloser, err := neutral.NewEmitterFromEnv(os.Getenv)
	if err != nil {
		log.Fatalf("[FATAL] neutral events: %v", err)
	}
	defer func() { _ = eventCloser.Close() }()
	eventPublisher := neutral.NewPublisher(neutral.NewMapper(cfg.TargetNamespace), eventEmitter)
	defer eventPublisher.Close()
	if os.Getenv(neutral.EnvMode) != "" && os.Getenv(neutral.EnvMode) != neutral.ModeDisabled {
		if os.Getenv(neutral.EnvMode) == neutral.ModeGRPC {
			log.Printf("[INFO] neutral events mode %q (authenticated mTLS agent channel)", neutral.ModeGRPC)
		} else {
			log.Printf("[INFO] neutral events mode %q (events are unauthenticated)", os.Getenv(neutral.EnvMode))
		}
	}

	decisionEngine := engine.NewDecisionEngine(localQuerier, localScorer, aitkScorer, safety, cfg, engine.WithEventPublisher(eventPublisher))

	validator := updater.NewFSCgroupValidator()
	priorityUpdater := updater.NewPriorityUpdater(validator, cfg.BPFMapPath)

	decisionLogger := engine.NewDecisionLogger(hecClient, cfg.SplunkIndex)
	// The REST API serves scheduling decisions, so it needs credentials. If none are configured the
	// scheduler keeps running and /decisions answers 503. Disabling authentication is accepted only on
	// a loopback address.
	apiAuth, err := api.AuthenticatorFromEnv(os.Getenv, os.ReadFile)
	switch {
	case err == nil && apiAuth.IsDisabled() && !config.IsLoopbackAddr(cfg.APIListenAddr):
		log.Fatalf("[FATAL] API_AUTH=disabled is only allowed on a loopback address such as 127.0.0.1:8080; API_LISTEN_ADDR is %q", cfg.APIListenAddr)
	case err == nil && apiAuth.IsDisabled():
		log.Println("[WARN] API authentication is DISABLED (loopback only)")
	case err == nil:
		log.Printf("[INFO] API authentication enabled: %d credentials", apiAuth.Count())
	case errors.Is(err, api.ErrNotConfigured):
		log.Printf("[WARN] %v. /decisions will answer 503 until it is.", err)
		apiAuth = nil
	default:
		log.Fatalf("[FATAL] API authentication: %v", err)
	}
	apiServer := api.NewAPIServer(cfg.APIListenAddr, decisionEngine, api.WithAuth(apiAuth))

	var mcpServer *mcp.MCPServer
	if cfg.MCPEnabled {
		if !cfg.MCPAuthRequired && !config.IsLoopbackAddr(cfg.MCPListenAddr) {
			log.Fatalf("[FATAL] MCP_AUTH_REQUIRED=false is only allowed on a loopback address such as 127.0.0.1:8081; MCP_LISTEN_ADDR is %q", cfg.MCPListenAddr)
		}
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

	// Start metrics collector
	wg.Add(1)
	go func() {
		defer wg.Done()
		runWithRecovery("metricsCollector", func() {
			if err := metricsCollector.Start(ctx); err != nil && err != context.Canceled {
				log.Printf("[ERROR] metrics collector exited: %v", err)
			}
		})
	}()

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
			runDecisionApplier(ctx, decisionEngine, priorityUpdater, decisionLogger, cfg)
		})
	}()

	log.Println("[INFO] 🦆 all ducks in a row — QUACK is live, waiting for shutdown signal...")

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

// runDecisionApplier periodically fetches the latest decision and applies it
// via the priority updater, then logs it to Splunk.
func runDecisionApplier(
	ctx context.Context,
	de engine.DecisionEngine,
	pu updater.PriorityUpdater,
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

			// Apply the decision to BPF map
			if err := pu.ApplyDecision(ctx, decision); err != nil {
				log.Printf("[ERROR] failed to apply decision %s: %v", decision.CycleID, err)
				continue
			}

			// Log the decision to Splunk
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
		return &noopPodReader{}
	}

	clientset, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		log.Printf("[WARN] failed to create kubernetes client, using no-op pod reader: %v", err)
		return &noopPodReader{}
	}

	log.Println("[INFO] in-cluster config detected, using Kubernetes pod metrics reader")
	return collector.NewK8sPodMetricsReader(clientset)
}

// noopPodReader is a no-op implementation of PodMetricsReader for environments
// where Kubernetes is not available.
type noopPodReader struct{}

func (r *noopPodReader) Read(namespace string) ([]models.PodMetricsSnapshot, error) {
	return nil, nil
}
