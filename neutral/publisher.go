package neutral

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"

	events "github.com/mercadoalex/titanops/shared/titanops-events"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// Environment variables.
const (
	EnvMode      = "TITANOPS_EVENTS_MODE"
	EnvURL       = "TITANOPS_EVENTS_URL"
	EnvTokenFile = "TITANOPS_EVENTS_TOKEN_FILE"
	EnvFile      = "TITANOPS_EVENTS_FILE"
)

// Modes.
const (
	ModeDisabled = "disabled"
	ModeDryRun   = "dryrun"
	ModeHTTP     = "http"
)

// QueueSize is the number of events waiting for the emitter. A full queue drops the event.
const QueueSize = 64

// DrainTimeout bounds how long Close waits for queued events. After it, the in-flight send is
// cancelled and the remaining backlog is dropped and counted.
const DrainTimeout = 5 * time.Second

// NewEmitterFromEnv builds the emitter from the environment. An empty mode means disabled.
// An unknown mode, or an invalid setting for the chosen mode, is an error (fail closed): the
// caller should stop at startup. The returned closer releases the dry-run file or the grpc client, if any.
func NewEmitterFromEnv(getenv func(string) string) (Emitter, io.Closer, error) {
	mode := getenv(EnvMode)
	switch mode {
	case "", ModeDisabled:
		return Nop{}, nopCloser{}, nil
	case ModeDryRun:
		if path := getenv(EnvFile); path != "" {
			f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // operator-configured path
			if err != nil {
				return nil, nil, fmt.Errorf("neutral: cannot open %s: %w", EnvFile, errors.Unwrap(err))
			}
			return NewLog(f), f, nil
		}
		return NewLog(os.Stderr), nopCloser{}, nil
	case ModeHTTP:
		h, err := NewHTTP(getenv(EnvURL), getenv(EnvTokenFile))
		if err != nil {
			return nil, nil, err
		}
		return h, nopCloser{}, nil
	case ModeGRPC:
		g, err := NewGRPC(GRPCConfig{
			Address: getenv(EnvGRPCAddress), ServerName: getenv(EnvGRPCServerName),
			CertFile: getenv(EnvGRPCCertFile), KeyFile: getenv(EnvGRPCKeyFile), CAFile: getenv(EnvGRPCCAFile),
		})
		if err != nil {
			return nil, nil, err
		}
		return g, g, nil
	}
	return nil, nil, fmt.Errorf("neutral: %s must be disabled, dryrun, http or grpc", EnvMode)
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

// Publisher maps decisions to events and hands them to an emitter without ever blocking or
// failing the caller. Events go through a bounded queue and one worker goroutine. When the
// queue is full the event is dropped and counted. With the Nop emitter nothing is mapped and
// no goroutine runs.
type Publisher struct {
	mapper  *Mapper
	emitter Emitter
	queue   chan events.Event // nil for the Nop emitter
	wg      sync.WaitGroup
	closed  atomic.Bool
	base    context.Context // parent of every send; cancelled when the drain deadline passes
	cancel  context.CancelFunc
	drain   time.Duration
	mu      sync.RWMutex // guards queue sends against Close

	sent, dropped, failed atomic.Uint64
}

// NewPublisher returns a Publisher. A nil emitter means Nop.
func NewPublisher(m *Mapper, em Emitter) *Publisher {
	if em == nil {
		em = Nop{}
	}
	p := &Publisher{mapper: m, emitter: em, drain: DrainTimeout}
	if _, nop := em.(Nop); nop {
		return p
	}
	p.base, p.cancel = context.WithCancel(context.Background())
	p.queue = make(chan events.Event, QueueSize)
	p.wg.Add(1)
	go p.run()
	return p
}

func (p *Publisher) run() {
	defer p.wg.Done()
	for e := range p.queue {
		if p.base.Err() != nil {
			p.dropped.Add(1)
			continue
		}
		ctx, cancel := context.WithTimeout(p.base, RequestTimeout)
		err := p.emitter.Emit(ctx, e)
		cancel()
		if err != nil {
			p.failed.Add(1)
			logViolations("emit failed", err)
			continue
		}
		p.sent.Add(1)
	}
}

// PublishDecision maps and queues one decision. It never blocks and never returns an error.
func (p *Publisher) PublishDecision(kind Kind, d models.Decision) {
	if p == nil || p.queue == nil {
		return
	}
	e, err := p.mapper.FromDecision(kind, d)
	if err != nil {
		p.dropped.Add(1)
		logViolations("event dropped", err)
		return
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed.Load() {
		p.dropped.Add(1)
		return
	}
	select {
	case p.queue <- e:
	default:
		p.dropped.Add(1)
		log.Printf("[WARN] neutral event dropped: queue full")
	}
}

// Stats returns the counters: events sent, dropped (invalid, screened or queue full) and failed.
func (p *Publisher) Stats() (sent, dropped, failed uint64) {
	return p.sent.Load(), p.dropped.Load(), p.failed.Load()
}

// Close stops accepting events and waits up to DrainTimeout for the queued ones to be handled.
// Past the deadline the in-flight send is cancelled and the rest of the backlog is dropped.
func (p *Publisher) Close() {
	if p == nil || p.queue == nil {
		return
	}
	p.mu.Lock()
	if p.closed.CompareAndSwap(false, true) {
		close(p.queue)
	}
	p.mu.Unlock()
	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()
	t := time.NewTimer(p.drain)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
		p.cancel()
		<-done
	}
	p.cancel()
}

// logViolations logs only the field and code of each violation, never a value.
func logViolations(msg string, err error) {
	var ve *events.ValidationError
	if errors.As(err, &ve) {
		for _, v := range ve.Violations {
			log.Printf("[WARN] neutral %s: field=%s code=%s", msg, v.Field, v.Code)
		}
		return
	}
	log.Printf("[WARN] neutral %s: %v", msg, err)
}
