package splunk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// AITKModelClient defines the interface for interacting with the Splunk AITK/DSDL model.
type AITKModelClient interface {
	Predict(ctx context.Context, features []models.ContainerFeatures) ([]models.ModelPrediction, error)
	GetModelVersion(ctx context.Context) (string, error)
	IsAvailable(ctx context.Context) bool
}

// aitkClient implements AITKModelClient using the Splunk REST API.
type aitkClient struct {
	httpClient *http.Client
	endpoint   string
	token      string
	modelName  string
}

// NewAITKModelClient creates a new AITK model client.
func NewAITKModelClient(endpoint, token, modelName string) AITKModelClient {
	return &aitkClient{
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		endpoint:  endpoint,
		token:     token,
		modelName: modelName,
	}
}

// aitkPredictRequest is the request body sent to the AITK ML apply endpoint.
type aitkPredictRequest struct {
	ModelName string                    `json:"model_name"`
	Features  []models.ContainerFeatures `json:"features"`
}

// aitkPredictResponse is the response from the AITK ML apply endpoint.
type aitkPredictResponse struct {
	Predictions []models.ModelPrediction `json:"predictions"`
}

// aitkModelInfoResponse is the response from the model info endpoint.
type aitkModelInfoResponse struct {
	Entry []struct {
		Content struct {
			Version string `json:"version"`
		} `json:"content"`
	} `json:"entry"`
}

// Predict sends container features to the AITK model and returns predictions.
func (c *aitkClient) Predict(ctx context.Context, features []models.ContainerFeatures) ([]models.ModelPrediction, error) {
	reqBody := aitkPredictRequest{
		ModelName: c.modelName,
		Features:  features,
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal predict request: %w", err)
	}

	url := c.endpoint + "/servicesNS/nobody/search/ml/apply"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("failed to create predict request: %w", err)
	}

	req.Header.Set("Authorization", "Splunk "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to execute predict request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("AITK predict returned status %d: %s", resp.StatusCode, string(body))
	}

	var predictResp aitkPredictResponse
	if err := json.NewDecoder(resp.Body).Decode(&predictResp); err != nil {
		return nil, fmt.Errorf("failed to decode predict response: %w", err)
	}

	return predictResp.Predictions, nil
}

// GetModelVersion retrieves the current model version from the AITK endpoint.
func (c *aitkClient) GetModelVersion(ctx context.Context) (string, error) {
	url := c.endpoint + "/servicesNS/nobody/search/ml/models/" + c.modelName
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create model version request: %w", err)
	}

	req.Header.Set("Authorization", "Splunk "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to get model version: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("AITK model info returned status %d: %s", resp.StatusCode, string(body))
	}

	var infoResp aitkModelInfoResponse
	if err := json.NewDecoder(resp.Body).Decode(&infoResp); err != nil {
		return "", fmt.Errorf("failed to decode model info response: %w", err)
	}

	if len(infoResp.Entry) == 0 {
		return "", fmt.Errorf("no model entry found for %s", c.modelName)
	}

	return infoResp.Entry[0].Content.Version, nil
}

// IsAvailable checks if the AITK model endpoint is reachable and the model is loaded.
func (c *aitkClient) IsAvailable(ctx context.Context) bool {
	_, err := c.GetModelVersion(ctx)
	return err == nil
}
