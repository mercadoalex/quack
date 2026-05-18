package splunk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// MetricsQuerier defines the interface for querying metrics from Splunk.
type MetricsQuerier interface {
	QueryMetrics(ctx context.Context, window time.Duration) (*models.MetricsWindow, error)
}

// splunkQuerier implements MetricsQuerier using the Splunk REST API.
type splunkQuerier struct {
	httpClient *http.Client
	searchURL  string
	token      string
	index      string
}

// NewMetricsQuerier creates a new Splunk-backed MetricsQuerier.
func NewMetricsQuerier(searchURL, token, index string) MetricsQuerier {
	return &splunkQuerier{
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		searchURL: searchURL,
		token:     token,
		index:     index,
	}
}

// splunkSearchResult represents a single result from Splunk search export.
type splunkSearchResult struct {
	Result json.RawMessage `json:"result"`
}

// QueryMetrics queries Splunk for metrics within the given time window and
// parses the results into a MetricsWindow.
func (q *splunkQuerier) QueryMetrics(ctx context.Context, window time.Duration) (*models.MetricsWindow, error) {
	now := time.Now()
	start := now.Add(-window)

	// Build SPL query
	spl := fmt.Sprintf("search index=%s earliest=-%ds | spath", q.index, int(window.Seconds()))

	// Build form data for the search export endpoint
	form := url.Values{}
	form.Set("search", spl)
	form.Set("output_mode", "json")

	endpoint := q.searchURL + "/services/search/jobs/export"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBufferString(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("failed to create search request: %w", err)
	}

	req.Header.Set("Authorization", "Splunk "+q.token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := q.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to execute search: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("splunk search returned status %d: %s", resp.StatusCode, string(body))
	}

	metricsWindow := &models.MetricsWindow{
		Start: start,
		End:   now,
	}

	// Parse streaming JSON results (one JSON object per line)
	decoder := json.NewDecoder(resp.Body)
	for decoder.More() {
		var result splunkSearchResult
		if err := decoder.Decode(&result); err != nil {
			// Skip malformed lines
			continue
		}

		if result.Result == nil {
			continue
		}

		// Try to parse as SchedulerSnapshot
		var schedSnap models.SchedulerSnapshot
		if err := json.Unmarshal(result.Result, &schedSnap); err == nil && schedSnap.QueueDepth > 0 {
			metricsWindow.SchedulerSnapshots = append(metricsWindow.SchedulerSnapshots, schedSnap)
			continue
		}

		// Try to parse as PodMetricsSnapshot
		var podSnap models.PodMetricsSnapshot
		if err := json.Unmarshal(result.Result, &podSnap); err == nil && podSnap.PodName != "" {
			metricsWindow.PodSnapshots = append(metricsWindow.PodSnapshots, podSnap)
		}
	}

	return metricsWindow, nil
}
