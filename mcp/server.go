package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// MCPEngine defines the interface for the decision engine dependency.
type MCPEngine interface {
	GetCurrentState() *models.PrioritizationState
	GetRecentDecisions(n int) []models.Decision
	ExplainDecision(cycleID string) (*models.DecisionExplanation, error)
}

// MCPServer implements the MCP integration server.
type MCPServer struct {
	listenAddr  string
	engine      MCPEngine
	authRequired bool
	splunkURL   string
	httpClient  *http.Client
}

// NewMCPServer creates a new MCPServer with the given configuration.
func NewMCPServer(listenAddr string, engine MCPEngine, authRequired bool, splunkURL string) *MCPServer {
	return &MCPServer{
		listenAddr:  listenAddr,
		engine:      engine,
		authRequired: authRequired,
		splunkURL:   splunkURL,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

// Start starts the MCP HTTP server and blocks until ctx is cancelled.
func (s *MCPServer) Start(ctx context.Context) error {
	mux := http.NewServeMux()

	// Resource listing
	mux.Handle("GET /mcp/resources", s.authWrap(http.HandlerFunc(s.handleListResources)))
	// Tool listing
	mux.Handle("GET /mcp/tools", s.authWrap(http.HandlerFunc(s.handleListTools)))
	// Tool execution
	mux.Handle("POST /mcp/tools/{toolName}", s.authWrap(http.HandlerFunc(s.handleExecuteTool)))
	// Resource endpoints
	mux.Handle("GET /mcp/resources/current-state", s.authWrap(http.HandlerFunc(s.handleCurrentState)))
	mux.Handle("GET /mcp/resources/history", s.authWrap(http.HandlerFunc(s.handleHistory)))
	mux.Handle("GET /mcp/resources/decisions/{cycleID}", s.authWrap(http.HandlerFunc(s.handleDecision)))

	server := &http.Server{
		Addr:    s.listenAddr,
		Handler: mux,
		BaseContext: func(_ net.Listener) context.Context {
			return ctx
		},
	}

	// Shutdown gracefully when context is cancelled
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("mcp server error: %w", err)
	}
	return nil
}

// authWrap wraps a handler with authentication middleware.
func (s *MCPServer) authWrap(next http.Handler) http.Handler {
	return authMiddleware(next, s.splunkURL, s.httpClient, s.authRequired)
}

// handleListResources returns the list of available MCP resources.
func (s *MCPServer) handleListResources(w http.ResponseWriter, r *http.Request) {
	resources := []models.MCPResource{
		{
			URI:         "splunk://scheduler/current-state",
			Name:        "current-state",
			Description: "Current prioritization state including active decision, model info, and safety state",
			MimeType:    "application/json",
		},
		{
			URI:         "splunk://scheduler/history",
			Name:        "history",
			Description: "Last 10 prioritization decisions",
			MimeType:    "application/json",
		},
		{
			URI:         "splunk://scheduler/decisions/{cycleID}",
			Name:        "decision",
			Description: "Detailed explanation of a specific decision by cycle ID",
			MimeType:    "application/json",
		},
	}

	writeJSON(w, http.StatusOK, resources)
}

// handleCurrentState returns the current prioritization state.
func (s *MCPServer) handleCurrentState(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	done := make(chan *models.PrioritizationState, 1)
	go func() {
		done <- s.engine.GetCurrentState()
	}()

	select {
	case state := <-done:
		writeJSON(w, http.StatusOK, state)
	case <-ctx.Done():
		http.Error(w, `{"error":"request timeout"}`, http.StatusGatewayTimeout)
	}
}

// handleHistory returns the last 10 decisions.
func (s *MCPServer) handleHistory(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	done := make(chan []models.Decision, 1)
	go func() {
		done <- s.engine.GetRecentDecisions(10)
	}()

	select {
	case decisions := <-done:
		if decisions == nil {
			decisions = []models.Decision{}
		}
		writeJSON(w, http.StatusOK, decisions)
	case <-ctx.Done():
		http.Error(w, `{"error":"request timeout"}`, http.StatusGatewayTimeout)
	}
}

// handleDecision returns a specific decision explanation by cycle ID.
func (s *MCPServer) handleDecision(w http.ResponseWriter, r *http.Request) {
	cycleID := r.PathValue("cycleID")
	if cycleID == "" {
		http.Error(w, `{"error":"cycleID is required"}`, http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	type explainResult struct {
		explanation *models.DecisionExplanation
		err         error
	}

	done := make(chan explainResult, 1)
	go func() {
		exp, err := s.engine.ExplainDecision(cycleID)
		done <- explainResult{exp, err}
	}()

	select {
	case result := <-done:
		if result.err != nil {
			if strings.Contains(result.err.Error(), "not found") {
				http.Error(w, `{"error":"decision not found"}`, http.StatusNotFound)
			} else {
				http.Error(w, `{"error":"internal error"}`, http.StatusInternalServerError)
			}
			return
		}
		writeJSON(w, http.StatusOK, result.explanation)
	case <-ctx.Done():
		http.Error(w, `{"error":"request timeout"}`, http.StatusGatewayTimeout)
	}
}

// writeJSON writes a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
