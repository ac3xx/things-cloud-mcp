package mcpapps

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func TestWithUIResourcePreservesMetadata(t *testing.T) {
	const uri = "ui://test/view.html"
	shared := &mcp.Meta{AdditionalFields: map[string]any{
		"other": "keep",
		"ui":    map[string]any{"visibility": []string{"app"}},
	}}
	tool := mcp.NewTool("test",
		func(tool *mcp.Tool) { tool.Meta = shared },
		WithUIResource(uri),
	)
	got, err := json.Marshal(tool.Meta)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"other":"keep","ui":{"resourceUri":"ui://test/view.html","visibility":["app"]}}`; string(got) != want {
		t.Errorf("tool metadata = %s, want %s", got, want)
	}
	if _, mutated := shared.AdditionalFields["ui"].(map[string]any)["resourceUri"]; mutated {
		t.Error("option modified the caller's metadata")
	}
}

func TestRegisterResourceMetadata(t *testing.T) {
	const uri = "ui://test/view.html"
	const html = "<!doctype html><title>Test</title>"
	s := server.NewMCPServer("test", "1")
	RegisterResource(s, uri, "Test", html, WithPrefersBorder(false), WithCSP(CSP{
		ConnectDomains: []string{"https://example.com"},
	}))

	c := connect(t, s, nil)
	result, err := c.ReadResource(t.Context(), mcp.ReadResourceRequest{Params: mcp.ReadResourceParams{URI: uri}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Contents) != 1 {
		t.Fatalf("got %d resource contents, want 1", len(result.Contents))
	}
	content, ok := result.Contents[0].(mcp.TextResourceContents)
	if !ok || content.URI != uri || content.MIMEType != MIMEType || content.Text != html {
		t.Fatalf("unexpected resource content: %#v", result.Contents[0])
	}
	got, err := json.Marshal(content.Meta)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"ui":{"csp":{"connectDomains":["https://example.com"]},"prefersBorder":false}}`; string(got) != want {
		t.Errorf("resource metadata = %s, want %s", got, want)
	}
}

func TestClientSupportsApps(t *testing.T) {
	s := server.NewMCPServer("test", "1")
	s.AddTool(mcp.NewTool("probe"), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if ClientSupportsApps(ctx) {
			return mcp.NewToolResultText("yes"), nil
		}
		return mcp.NewToolResultText("no"), nil
	})
	if ClientSupportsApps(t.Context()) {
		t.Error("reported support without a client session")
	}
	for _, tc := range []struct {
		name       string
		extensions map[string]any
		want       string
	}{
		{"supported", map[string]any{ExtensionID: map[string]any{"mimeTypes": []string{"text/plain", MIMEType}}}, "yes"},
		{"absent", nil, "no"},
		{"wrong MIME type", map[string]any{ExtensionID: map[string]any{"mimeTypes": []string{"text/html"}}}, "no"},
		{"missing MIME types", map[string]any{ExtensionID: map[string]any{}}, "no"},
		{"malformed", map[string]any{ExtensionID: map[string]any{"mimeTypes": MIMEType}}, "no"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := connect(t, s, tc.extensions)
			result, err := c.CallTool(t.Context(), mcp.CallToolRequest{Params: mcp.CallToolParams{Name: "probe"}})
			if err != nil {
				t.Fatal(err)
			}
			if got := result.Content[0].(mcp.TextContent).Text; got != tc.want {
				t.Errorf("support = %q, want %q", got, tc.want)
			}
		})
	}
}

func connect(t *testing.T, s *server.MCPServer, extensions map[string]any) *client.Client {
	t.Helper()
	c, err := client.NewInProcessClient(s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	_, err = c.Initialize(t.Context(), mcp.InitializeRequest{Params: mcp.InitializeParams{
		ProtocolVersion: "2025-11-25",
		ClientInfo:      mcp.Implementation{Name: "test", Version: "1"},
		Capabilities:    mcp.ClientCapabilities{Extensions: extensions},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}
