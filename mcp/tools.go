package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
)

// toolInput represents the JSON body for tool execution requests.
type toolInput struct {
	CycleID string `json:"cycleID,omitempty"`
}

// handleListTools returns the list of available MCP tools.
func (s *MCPServer) handleListTools(w http.ResponseWriter, r *http.Request) {
	tools := []models.MCPTool{
		{
			Name:        "get_scheduling_recommendation",
			Description: "Returns the current prioritization state with scheduling recommendation",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			Name:        "explain_decision",
			Description: "Returns a detailed explanation of a specific decision by cycle ID",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"cycleID": map[string]interface{}{
						"type":        "string",
						"description": "The cycle ID of the decision to explain",
					},
				},
				"required": []string{"cycleID"},
			},
		},
		{
			Name:        "get_model_info",
			Description: "Returns information about the currently active scoring model",
			InputSchema: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
	}

	writeJSON(w, http.StatusOK, tools)
}

// handleExecuteTool dispatches tool execution based on the tool name.
func (s *MCPServer) handleExecuteTool(w http.ResponseWriter, r *http.Request) {
	toolName := r.PathValue("toolName")
	if toolName == "" {
		http.Error(w, `{"error":"tool name is required"}`, http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	var input toolInput
	if r.Body != nil {
		defer r.Body.Close()
		_ = json.NewDecoder(r.Body).Decode(&input)
	}

	type toolResult struct {
		response *models.MCPResponse
		err      error
	}

	done := make(chan toolResult, 1)
	go func() {
		var resp *models.MCPResponse
		var err error

		switch toolName {
		case "get_scheduling_recommendation":
			resp, err = s.toolGetSchedulingRecommendation()
		case "explain_decision":
			resp, err = s.toolExplainDecision(input.CycleID)
		case "get_model_info":
			resp, err = s.toolGetModelInfo()
		default:
			err = errUnknownTool
		}

		done <- toolResult{resp, err}
	}()

	select {
	case result := <-done:
		if result.err != nil {
			if result.err == errUnknownTool {
				http.Error(w, `{"error":"unknown tool"}`, http.StatusNotFound)
			} else {
				http.Error(w, `{"error":"tool execution failed"}`, http.StatusInternalServerError)
			}
			return
		}
		writeJSON(w, http.StatusOK, result.response)
	case <-ctx.Done():
		http.Error(w, `{"error":"request timeout"}`, http.StatusGatewayTimeout)
	}
}

// errUnknownTool is returned when a tool name is not recognized.
var errUnknownTool = &toolError{msg: "unknown tool"}

type toolError struct {
	msg string
}

func (e *toolError) Error() string {
	return e.msg
}

// toolGetSchedulingRecommendation returns the current state with recommendation.
func (s *MCPServer) toolGetSchedulingRecommendation() (*models.MCPResponse, error) {
	state := s.engine.GetCurrentState()

	content, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}

	return &models.MCPResponse{
		Content:     string(content),
		ContentType: "application/json",
	}, nil
}

// toolExplainDecision returns a detailed explanation for a specific decision.
func (s *MCPServer) toolExplainDecision(cycleID string) (*models.MCPResponse, error) {
	if cycleID == "" {
		return nil, &toolError{msg: "cycleID is required"}
	}

	explanation, err := s.engine.ExplainDecision(cycleID)
	if err != nil {
		return nil, err
	}

	content, err := json.Marshal(explanation)
	if err != nil {
		return nil, err
	}

	return &models.MCPResponse{
		Content:     string(content),
		ContentType: "application/json",
	}, nil
}

// toolGetModelInfo returns the model info from the current state.
func (s *MCPServer) toolGetModelInfo() (*models.MCPResponse, error) {
	state := s.engine.GetCurrentState()

	content, err := json.Marshal(state.ModelInfo)
	if err != nil {
		return nil, err
	}

	return &models.MCPResponse{
		Content:     string(content),
		ContentType: "application/json",
	}, nil
}
