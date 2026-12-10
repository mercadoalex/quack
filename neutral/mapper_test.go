package neutral

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	events "github.com/mercadoalex/titanops/shared/titanops-events"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

var fixedTime = time.Date(2025, 6, 1, 12, 0, 0, 123000000, time.UTC)

const fixedID = "0197a1b2-c3d4-7e5f-8a6b-7c8d9e0f1a2b"

func testMapper() *Mapper {
	return &Mapper{
		Namespace: "prod",
		Instance:  "quack-7d9f8b6c5-abcde",
		NewID:     func() string { return fixedID },
		Now:       func() time.Time { return fixedTime.Add(time.Second) },
	}
}

func baseDecision() models.Decision {
	return models.Decision{
		Timestamp:       fixedTime,
		CycleID:         "5f0c3a52-2f5e-4d57-9a43-0d8c1e4c9b11",
		SelectedPods:    []models.SelectedPod{{PodName: "web-5d8f7c9b6-xk2lp", CgroupID: 4242, Score: 0.8125}},
		ConfidenceScore: 0.77,
		Reasoning:       "pod web-5d8f7c9b6-xk2lp scored highest (0.812)",
		Signals:         map[string]float64{"latency_score": 0.9, "cpu_score": 0.5, "network_score": 0.25, "request_lat_score": 0.75, "extra_unlisted": 1},
		Applied:         true,
		ScoringMode:     "local",
		ModelVersion:    "v3",
	}
}

func TestGolden(t *testing.T) {
	notApplied := baseDecision()
	notApplied.Applied = false
	notApplied.Reasoning = "confidence 0.30 below threshold 0.50; pod web scored highest"
	notApplied.ConfidenceScore = 0.3

	safe := models.Decision{Timestamp: fixedTime, CycleID: "c1", Reasoning: "safe mode: stale data", ScoringMode: "local", Signals: map[string]float64{}}
	failed := models.Decision{Timestamp: fixedTime, CycleID: "c2", Reasoning: "failed to query metrics: connection refused", ScoringMode: "aitk", Signals: map[string]float64{}}

	cases := []struct {
		name string
		kind Kind
		d    models.Decision
		sev  events.Severity
	}{
		{"priority_decided_applied", KindPriorityDecided, baseDecision(), events.SeverityInformational},
		{"priority_decided_blocked", KindPriorityDecided, notApplied, events.SeverityLow},
		{"safe_mode_entered", KindSafeMode, safe, events.SeverityMedium},
		{"metrics_query_failed", KindQueryFailed, failed, events.SeverityMedium},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, err := testMapper().FromDecision(tc.kind, tc.d)
			if err != nil {
				t.Fatal(err)
			}
			if e.Severity != tc.sev || e.Type != string(tc.kind) {
				t.Fatalf("got %s %s", e.Type, e.Severity)
			}
			if e.TrustLevel != events.TrustUnauthenticated || e.Source.Module != Module {
				t.Fatalf("trust/module: %s %s", e.TrustLevel, e.Source.Module)
			}
			if err := events.Check(e, events.Options{Now: fixedTime}); err != nil {
				t.Fatal(err)
			}
			got, err := events.MarshalCloudEvent(e)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("testdata", tc.name+".cloudevent.json")
			if *update {
				if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimRight(string(want), "\n") != string(got) {
				t.Fatalf("golden mismatch for %s:\n got: %s\nwant: %s", tc.name, got, want)
			}
		})
	}
}

func TestSeverityMappingExhaustive(t *testing.T) {
	cases := []struct {
		kind    Kind
		applied bool
		want    events.Severity
		wantErr bool
	}{
		{KindPriorityDecided, true, events.SeverityInformational, false},
		{KindPriorityDecided, false, events.SeverityLow, false},
		{KindSafeMode, false, events.SeverityMedium, false},
		{KindQueryFailed, false, events.SeverityMedium, false},
		{Kind("quack.unknown.kind"), true, "", true},
		{Kind(""), false, "", true},
	}
	for _, tc := range cases {
		d := baseDecision()
		d.Applied = tc.applied
		e, err := testMapper().FromDecision(tc.kind, d)
		if tc.wantErr {
			if err == nil {
				t.Errorf("kind %q: expected an error, got severity %s", tc.kind, e.Severity)
			}
			continue
		}
		if err != nil || e.Severity != tc.want {
			t.Errorf("kind %q applied=%v: got %s, %v; want %s", tc.kind, tc.applied, e.Severity, err, tc.want)
		}
	}
}

func TestSubjectSanitation(t *testing.T) {
	cases := []struct {
		name      string
		ns, pod   string
		wantNS    string
		wantPod   string
		wantDrop  string
		wantError bool
	}{
		{"valid", "prod", "web-1", "prod", "web-1", "", false},
		{"invalid pod dropped", "prod", "Web_1; rm -rf /", "prod", "", "pod", false},
		{"empty pod", "prod", "", "prod", "", "", false},
		{"invalid namespace drops pod, no subject", "Prod!", "web-1", "", "", "", true},
		{"empty namespace and pod", "", "", "", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := testMapper()
			m.Namespace = tc.ns
			d := baseDecision()
			d.SelectedPods[0].PodName = tc.pod
			e, err := m.FromDecision(KindPriorityDecided, d)
			if tc.wantError {
				if err == nil {
					t.Fatalf("expected the event to be refused, got subject %+v", e.Subject)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if e.Subject.Namespace != tc.wantNS || e.Subject.Pod != tc.wantPod {
				t.Fatalf("subject %+v", e.Subject)
			}
			if got := e.Evidence[0].Attributes[droppedKey]; got != tc.wantDrop {
				t.Fatalf("dropped = %q, want %q", got, tc.wantDrop)
			}
			raw, _ := events.MarshalCloudEvent(e)
			if tc.pod != "" && tc.wantPod == "" && strings.Contains(string(raw), tc.pod) {
				t.Fatal("the invalid identifier was echoed into the event")
			}
		})
	}
}

func TestInstanceOnlyIfDNSName(t *testing.T) {
	m := testMapper()
	m.Instance = "Bad Host_Name"
	e, err := m.FromDecision(KindPriorityDecided, baseDecision())
	if err != nil {
		t.Fatal(err)
	}
	if e.Source.Instance != "" {
		t.Fatalf("instance %q should be omitted", e.Source.Instance)
	}
}

// Reasoning embeds error text from the metrics query. Control characters are removed.
func TestSanitizerStripsControlCharacters(t *testing.T) {
	d := baseDecision()
	d.Reasoning = "line one\nline two\x00\u202e\u200b end"
	e, err := testMapper().FromDecision(KindPriorityDecided, d)
	if err != nil {
		t.Fatalf("a sanitized summary must be accepted: %v", err)
	}
	if got := e.Evidence[0].Summary; got != "line one line two end" {
		t.Fatalf("summary %q", got)
	}
	d.ModelVersion = "v1\x1b[31m"
	e, err = testMapper().FromDecision(KindPriorityDecided, d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(e.Evidence[0].Attributes["model_version"], 0x1b) {
		t.Fatal("escape character kept")
	}
}

func TestTruncationAtUTF8Boundary(t *testing.T) {
	d := baseDecision()
	// 3-byte runes: 1024 is not a multiple of 3, so a naive cut splits a rune.
	d.Reasoning = strings.Repeat("\u20ac", 600)
	d.ModelVersion = strings.Repeat("\u00e9", 400)
	e, err := testMapper().FromDecision(KindPriorityDecided, d)
	if err != nil {
		t.Fatal(err)
	}
	sum := e.Evidence[0].Summary
	if len(sum) > events.MaxSummaryLen || !utf8.ValidString(sum) || len(sum) != 1023 {
		t.Fatalf("summary: %d bytes, valid=%v", len(sum), utf8.ValidString(sum))
	}
	mv := e.Evidence[0].Attributes["model_version"]
	if len(mv) > events.MaxAttributeValueLen || !utf8.ValidString(mv) || len(mv) != 512 {
		t.Fatalf("attribute: %d bytes, valid=%v", len(mv), utf8.ValidString(mv))
	}
	if got := truncateUTF8("ab\u20acd", 4); got != "ab" {
		t.Fatalf("truncateUTF8 = %q", got)
	}
}

// Free text from the outside can carry a credential. If the secret screen still rejects it
// after sanitation the event is dropped (fail closed) and the value is not in the error.
func TestSecretInFreeTextDropsEvent(t *testing.T) {
	secrets := []string{
		"failed to query metrics: Post https://svc/search?password=hunter2hunter2 refused",
		"failed to query metrics: Authorization: Bearer abcdefghijklmnopqrstuvwxyz012345",
		"dial https://admin:s3cr3tpass@splunk:8089 failed",
		"token=ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"pass\u200bword=hunter2hunter2",
	}
	for _, s := range secrets {
		d := baseDecision()
		d.Reasoning = s
		e, err := testMapper().FromDecision(KindQueryFailed, d)
		if err == nil {
			t.Errorf("secret %q was not refused, summary %q", s, e.Evidence[0].Summary)
			continue
		}
		var ve *events.ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("want a validation error, got %v", err)
			continue
		}
		for _, v := range ve.Violations {
			if v.Code != events.CodePossibleSecret {
				t.Errorf("unexpected code %s", v.Code)
			}
		}
		if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "ghp_") {
			t.Errorf("the error leaks the value: %v", err)
		}
	}
}

// Evidence keys the screen rejects must refuse the event.
func TestFinalizeRefusesSecretLikeKeys(t *testing.T) {
	for _, key := range []string{"api_token", "secret_name", "password", "authorization", "bearer"} {
		e, err := testMapper().FromDecision(KindPriorityDecided, baseDecision())
		if err != nil {
			t.Fatal(err)
		}
		e.Evidence[0].Attributes[key] = "x"
		if _, err := finalize(e, fixedTime); err == nil {
			t.Errorf("key %q was accepted", key)
		}
	}
	e, _ := testMapper().FromDecision(KindPriorityDecided, baseDecision())
	e.Evidence[0].Attributes["token_count"] = "3"
	if _, err := finalize(e, fixedTime); err != nil {
		t.Errorf("token_count must be accepted: %v", err)
	}
}

func TestFinalizeRefusesNonUnauthenticatedTrust(t *testing.T) {
	for _, tl := range []events.TrustLevel{events.TrustInternal, events.TrustChannelAuthenticated} {
		e, _ := testMapper().FromDecision(KindPriorityDecided, baseDecision())
		e.TrustLevel = tl
		if _, err := finalize(e, fixedTime); err == nil {
			t.Errorf("trust %s was accepted", tl)
		}
	}
}

func TestFinalizeClampsEvidenceLimits(t *testing.T) {
	e, _ := testMapper().FromDecision(KindPriorityDecided, baseDecision())
	for i := 0; i < 30; i++ {
		e.Evidence = append(e.Evidence, events.Evidence{Kind: "extra"})
	}
	big := map[string]string{}
	for i := 0; i < 30; i++ {
		big["k_"+string(rune('a'+i%26))+string(rune('a'+i/26))] = strings.Repeat("v", 600)
	}
	e.Evidence[1].Attributes = big
	out, err := finalize(e, fixedTime)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Evidence) != events.MaxEvidence || len(out.Evidence[1].Attributes) != events.MaxAttributes {
		t.Fatalf("limits: %d items, %d attributes", len(out.Evidence), len(out.Evidence[1].Attributes))
	}
	for _, v := range out.Evidence[1].Attributes {
		if len(v) != events.MaxAttributeValueLen {
			t.Fatalf("value of %d bytes", len(v))
		}
	}
}

func TestMapperNeverProducesTrustInternal(t *testing.T) {
	for _, k := range []Kind{KindPriorityDecided, KindSafeMode, KindQueryFailed} {
		for _, applied := range []bool{true, false} {
			d := baseDecision()
			d.Applied = applied
			e, err := testMapper().FromDecision(k, d)
			if err != nil {
				t.Fatal(err)
			}
			if e.TrustLevel != events.TrustUnauthenticated {
				t.Fatalf("trust %s", e.TrustLevel)
			}
			if err := events.Check(e, events.Options{Now: fixedTime}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestEmptyIDRefused(t *testing.T) {
	m := testMapper()
	m.NewID = func() string { return "" }
	if _, err := m.FromDecision(KindPriorityDecided, baseDecision()); err == nil {
		t.Fatal("empty id accepted")
	}
}

func TestNonFiniteMeasurementOmitted(t *testing.T) {
	d := baseDecision()
	d.ConfidenceScore = nan()
	e, err := testMapper().FromDecision(KindPriorityDecided, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := e.Evidence[0].Attributes["confidence_score"]; ok {
		t.Fatal("NaN was emitted")
	}
}

func nan() float64 { var z float64; return z / z }
