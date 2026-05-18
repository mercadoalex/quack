package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// DecisionProvider defines the interface for retrieving recent decisions.
type DecisionProvider interface {
	GetRecentDecisions(n int) []models.Decision
}

// APIServer serves the REST API for the AI Priority Service.
type APIServer struct {
	listenAddr string
	provider   DecisionProvider
}

// NewAPIServer creates a new APIServer with the given listen address and decision provider.
func NewAPIServer(listenAddr string, provider DecisionProvider) *APIServer {
	return &APIServer{
		listenAddr: listenAddr,
		provider:   provider,
	}
}

// Start starts the HTTP server and shuts it down when the context is cancelled.
func (s *APIServer) Start(ctx context.Context) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/decisions", s.handleDecisions)

	server := &http.Server{
		Addr:    s.listenAddr,
		Handler: mux,
		BaseContext: func(_ net.Listener) context.Context {
			return ctx
		},
	}

	go func() {
		<-ctx.Done()
		server.Shutdown(context.Background())
	}()

	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// handleDecisions handles GET /decisions and returns the last 10 decisions as JSON.
func (s *APIServer) handleDecisions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	decisions := s.provider.GetRecentDecisions(10)
	if decisions == nil {
		decisions = []models.Decision{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(decisions)
}
