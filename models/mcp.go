package models

// MCPResource represents a resource exposed via MCP protocol.
type MCPResource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

// MCPTool represents a tool exposed via MCP protocol.
type MCPTool struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	InputSchema interface{} `json:"inputSchema"`
}

// MCPResponse is the response to an MCP query.
type MCPResponse struct {
	Content     string `json:"content"`
	ContentType string `json:"contentType"`
}
