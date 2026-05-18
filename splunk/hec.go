package splunk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// HECClient defines the interface for sending metric events to Splunk HEC.
type HECClient interface {
	// SendBatch sends a batch of metric events to Splunk HEC.
	SendBatch(ctx context.Context, events []models.MetricEvent) error

	// IsHealthy returns true if Splunk HEC is reachable.
	IsHealthy(ctx context.Context) bool
}

// hecClient is the concrete implementation of HECClient.
type hecClient struct {
	httpClient *http.Client
	url        string
	token      string
}

// NewHECClient creates a new HEC client with the given Splunk HEC URL and token.
func NewHECClient(url, token string) HECClient {
	return &hecClient{
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		url:   url,
		token: token,
	}
}

// SendBatch sends a batch of metric events to Splunk HEC as newline-delimited JSON.
func (c *hecClient) SendBatch(ctx context.Context, events []models.MetricEvent) error {
	if len(events) == 0 {
		return nil
	}

	var buf bytes.Buffer
	for _, event := range events {
		data, err := json.Marshal(event)
		if err != nil {
			return fmt.Errorf("failed to marshal event: %w", err)
		}
		buf.Write(data)
		buf.WriteByte('\n')
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, &buf)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Splunk "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send batch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HEC returned non-200 status: %d", resp.StatusCode)
	}

	return nil
}

// IsHealthy checks if the Splunk HEC endpoint is reachable by querying the health endpoint.
func (c *hecClient) IsHealthy(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+"/services/collector/health", nil)
	if err != nil {
		return false
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}
