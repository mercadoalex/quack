// Package neutral converts quack decisions into the neutral titanops event
// (github.com/mercadoalex/titanops/shared/titanops-events v0.2.0) and sends them
// through an emitter that is off by default.
//
// Status: built and tested, not run end to end. Nothing receives these events until
// the titanops gateway ingest endpoint and channel authentication (F3) exist. Every
// event is marked trust_level=unauthenticated.
//
// Event types and severity mapping (an unknown kind fails the conversion):
//
//	quack.priority.decided      applied=true  -> informational
//	quack.priority.decided      applied=false -> low (blocked by safety or confidence)
//	quack.safe_mode.entered     stale metrics -> medium
//	quack.metrics.query_failed  query error   -> medium
package neutral

import (
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	events "github.com/mercadoalex/titanops/shared/titanops-events"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// Module is the Source.Module value, a member of events.DefaultModules.
const Module = "quack"

// Kind selects the event type for a decision.
type Kind string

// Event kinds. The value is the dotted event type.
const (
	KindPriorityDecided Kind = "quack.priority.decided"
	KindSafeMode        Kind = "quack.safe_mode.entered"
	KindQueryFailed     Kind = "quack.metrics.query_failed"
)

var (
	reDNSLabel = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	reDNSName  = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
)

// droppedKey names the evidence attribute that records which subject fields were dropped.
// Its value is a fixed word list, never the rejected identifier.
const droppedKey = "dropped_subject_fields"

// signalKeys is the allow list of Decision.Signals keys copied into the signals evidence.
var signalKeys = []string{"latency_score", "cpu_score", "network_score", "request_lat_score"}

// Mapper converts decisions to events. It holds no state besides its configuration.
type Mapper struct {
	// Namespace is the target namespace (config TargetNamespace).
	Namespace string
	// Instance is the pod or host name. It is used only if it is a valid DNS name.
	Instance string
	// NewID returns a UUID. Tests replace it for byte-stable output.
	NewID func() string
	// Now is the clock used for the freshness check. Nil means time.Now. Tests fix it.
	Now func() time.Time
}

func (m *Mapper) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// NewMapper returns a Mapper with the production ID source. The instance is the host name.
func NewMapper(namespace string) *Mapper {
	host, _ := os.Hostname()
	return &Mapper{Namespace: namespace, Instance: host, NewID: events.NewUUIDv7}
}

// FromDecision builds the event for a decision. It returns an error, and no event, if the
// kind is unknown, no subject field survives validation, or the result fails events.Check
// (including the secret screen). The caller must not emit on error.
func (m *Mapper) FromDecision(kind Kind, d models.Decision) (events.Event, error) {
	sev, err := severityFor(kind, d)
	if err != nil {
		return events.Event{}, err
	}
	id := ""
	if m.NewID != nil {
		id = m.NewID()
	}
	if id == "" {
		return events.Event{}, errors.New("neutral: could not generate an event id")
	}

	subject, dropped := m.subject(d)
	e := events.Event{
		SchemaVersion: events.SchemaVersion,
		ID:            id,
		Time:          d.Timestamp.UTC(),
		Type:          string(kind),
		Severity:      sev,
		Source:        events.Source{Module: Module},
		TrustLevel:    events.TrustUnauthenticated,
		Subject:       subject,
	}
	if in := sanitizeText(m.Instance, events.MaxNameLen); in != "" && reDNSName.MatchString(in) && in == m.Instance {
		e.Source.Instance = in
	}

	decision := events.Evidence{
		Kind:    "decision",
		Summary: sanitizeText(d.Reasoning, events.MaxSummaryLen),
		Attributes: attrs(
			"cycle_id", d.CycleID,
			"confidence_score", formatFloat(d.ConfidenceScore),
			"applied", strconv.FormatBool(d.Applied),
			"scoring_mode", d.ScoringMode,
			"model_version", d.ModelVersion,
			droppedKey, strings.Join(dropped, ","),
		),
	}
	e.Evidence = append(e.Evidence, decision)

	var sig []string
	for _, k := range signalKeys {
		if v, ok := d.Signals[k]; ok {
			sig = append(sig, k, formatFloat(v))
		}
	}
	if len(sig) > 0 {
		e.Evidence = append(e.Evidence, events.Evidence{Kind: "signals", Attributes: attrs(sig...)})
	}

	if len(d.SelectedPods) > 0 {
		p := d.SelectedPods[0]
		e.Evidence = append(e.Evidence, events.Evidence{Kind: "selected_pod", Attributes: attrs(
			"score", formatFloat(p.Score),
			"cgroup_id", strconv.FormatUint(p.CgroupID, 10),
		)})
	}
	return finalize(e, m.now())
}

// severityFor maps a kind (and for priority decisions the applied flag) to a severity.
func severityFor(kind Kind, d models.Decision) (events.Severity, error) {
	switch kind {
	case KindPriorityDecided:
		if d.Applied {
			return events.SeverityInformational, nil
		}
		return events.SeverityLow, nil
	case KindSafeMode, KindQueryFailed:
		return events.SeverityMedium, nil
	}
	return "", fmt.Errorf("neutral: unknown event kind %q", sanitizeText(string(kind), 64))
}

// subject validates each identifier and drops the invalid ones. The returned slice names the
// dropped fields. The pod is dropped when the namespace is, because a pod needs a namespace.
func (m *Mapper) subject(d models.Decision) (events.Subject, []string) {
	var s events.Subject
	var dropped []string
	ns := m.Namespace
	switch {
	case ns == "":
	case len(ns) <= events.MaxLabelValueLen && reDNSLabel.MatchString(ns):
		s.Namespace = ns
	default:
		dropped = append(dropped, "namespace")
	}
	if len(d.SelectedPods) > 0 {
		pod := d.SelectedPods[0].PodName
		switch {
		case pod == "":
		case s.Namespace != "" && len(pod) <= events.MaxNameLen && reDNSName.MatchString(pod):
			s.Pod = pod
		default:
			dropped = append(dropped, "pod")
		}
	}
	return s, dropped
}

// finalize enforces the limits and the guards every event must pass before it leaves the
// package: the trust level is never above unauthenticated and events.Check (which includes
// the secret screen on summaries, attribute values and attribute keys) must accept it.
func finalize(e events.Event, now time.Time) (events.Event, error) {
	if e.TrustLevel != events.TrustUnauthenticated {
		return events.Event{}, errors.New("neutral: only trust_level=unauthenticated may be produced")
	}
	e.Evidence = clampEvidence(e.Evidence)
	if err := events.Check(e, events.Options{Now: now}); err != nil {
		return events.Event{}, err
	}
	return e, nil
}

// clampEvidence enforces the evidence limits by truncation and cleans free text.
func clampEvidence(in []events.Evidence) []events.Evidence {
	if len(in) > events.MaxEvidence {
		in = in[:events.MaxEvidence]
	}
	out := make([]events.Evidence, len(in))
	for i, ev := range in {
		ev.Summary = sanitizeText(ev.Summary, events.MaxSummaryLen)
		if len(ev.Attributes) > 0 {
			clean := make(map[string]string, len(ev.Attributes))
			for _, k := range sortedKeys(ev.Attributes) {
				if len(clean) >= events.MaxAttributes {
					break
				}
				clean[k] = sanitizeText(ev.Attributes[k], events.MaxAttributeValueLen)
			}
			ev.Attributes = clean
		}
		out[i] = ev
	}
	return out
}

// attrs builds an attribute map from key, value pairs and omits empty values.
func attrs(kv ...string) map[string]string {
	m := make(map[string]string, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			m[kv[i]] = kv[i+1]
		}
	}
	return m
}

// formatFloat renders a measurement as a string. A NaN or infinite value yields "" (omitted).
func formatFloat(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return ""
	}
	return strconv.FormatFloat(f, 'f', 4, 64)
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// sanitizeText makes untrusted text safe for an event: invalid UTF-8 is removed, line breaks
// and tabs become a space, other control and format characters are removed, and the result
// is cut to max bytes at a UTF-8 boundary. It does not remove secrets: events.Check does the
// screening and the event is dropped when it fails.
func sanitizeText(s string, max int) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), r == '\u2028', r == '\u2029':
			return -1
		}
		return r
	}, s)
	return truncateUTF8(s, max)
}

// truncateUTF8 cuts s to at most max bytes without splitting a rune.
func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
