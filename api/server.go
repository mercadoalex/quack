package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"time"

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
	auth       *Authenticator
}

// Option customizes an APIServer.
type Option func(*APIServer)

// WithAuth sets the authenticator for /decisions. Without it, /decisions answers 503: the data is
// never served unauthenticated by accident. /health stays open.
func WithAuth(a *Authenticator) Option { return func(s *APIServer) { s.auth = a } }

// NewAPIServer creates a new APIServer with the given listen address and decision provider.
func NewAPIServer(listenAddr string, provider DecisionProvider, opts ...Option) *APIServer {
	s := &APIServer{
		listenAddr: listenAddr,
		provider:   provider,
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Handler returns the routes. /health is open and reveals nothing. /decisions needs a valid token.
func (s *APIServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.Handle("/decisions", s.auth.Require(http.HandlerFunc(s.handleDecisions)))
	return mux
}

// Start starts the HTTP server and shuts it down when the context is cancelled.
func (s *APIServer) Start(ctx context.Context) error {
	server := &http.Server{
		Addr:              s.listenAddr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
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

// handleHealth answers the liveness and readiness probes. It checks nothing external, so a Splunk
// outage never makes Kubernetes restart the agent.
func (s *APIServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte("ok"))
	}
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
