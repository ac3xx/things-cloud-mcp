// Package mcpapps registers MCP Apps views and associates them with MCP tools.
package mcpapps

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const (
	MIMEType    = "text/html;profile=mcp-app"
	ExtensionID = "io.modelcontextprotocol/ui"
)

// CSP lists origins that the host may allow in the view's sandbox.
type CSP struct {
	ConnectDomains  []string `json:"connectDomains,omitempty"`
	ResourceDomains []string `json:"resourceDomains,omitempty"`
	FrameDomains    []string `json:"frameDomains,omitempty"`
	BaseURIDomains  []string `json:"baseUriDomains,omitempty"`
}

type resourceMetadata struct {
	PrefersBorder *bool `json:"prefersBorder,omitempty"`
	CSP           *CSP  `json:"csp,omitempty"`
}

// ResourceOption configures metadata returned when the host reads a view.
type ResourceOption func(*resourceMetadata)

// WithPrefersBorder requests whether the host draws a border around the view.
func WithPrefersBorder(prefersBorder bool) ResourceOption {
	return func(meta *resourceMetadata) {
		meta.PrefersBorder = &prefersBorder
	}
}

// WithCSP configures the view's origin allowlists.
func WithCSP(csp CSP) ResourceOption {
	csp.ConnectDomains = slices.Clone(csp.ConnectDomains)
	csp.ResourceDomains = slices.Clone(csp.ResourceDomains)
	csp.FrameDomains = slices.Clone(csp.FrameDomains)
	csp.BaseURIDomains = slices.Clone(csp.BaseURIDomains)
	return func(meta *resourceMetadata) {
		meta.CSP = &csp
	}
}

// RegisterResource serves a self-contained HTML view at a ui:// URI.
// It panics on a misconfigured URI at registration time.
func RegisterResource(s *server.MCPServer, uri, name, html string, options ...ResourceOption) {
	requireUIURI(uri)

	var ui resourceMetadata
	for _, option := range options {
		option(&ui)
	}
	s.AddResource(mcp.Resource{URI: uri, Name: name, MIMEType: MIMEType},
		func(context.Context, mcp.ReadResourceRequest) ([]mcp.ResourceContents, error) {
			content := mcp.TextResourceContents{URI: uri, MIMEType: MIMEType, Text: html}
			if ui.PrefersBorder != nil || ui.CSP != nil {
				content.Meta = map[string]any{"ui": ui}
			}
			return []mcp.ResourceContents{content}, nil
		})
}

// WithUIResource associates a tool with a registered ui:// resource.
// Apply it after any option that replaces the tool's metadata.
func WithUIResource(uri string) mcp.ToolOption {
	requireUIURI(uri)
	return func(tool *mcp.Tool) {
		var meta mcp.Meta
		if tool.Meta != nil {
			meta = *tool.Meta
		}
		fields := make(map[string]any, len(meta.AdditionalFields)+1)
		maps.Copy(fields, meta.AdditionalFields)
		existingUI, _ := fields["ui"].(map[string]any)
		ui := make(map[string]any, len(existingUI)+1)
		maps.Copy(ui, existingUI)
		ui["resourceUri"] = uri
		fields["ui"] = ui
		meta.AdditionalFields = fields
		tool.Meta = &meta
	}
}

func requireUIURI(uri string) {
	if name, ok := strings.CutPrefix(uri, "ui://"); !ok || name == "" {
		panic("mcpapps: expected a ui:// resource URI")
	}
}

// ClientSupportsApps reports whether this session advertised the Apps MIME type.
// Transports that do not retain initialization state may have no capabilities.
func ClientSupportsApps(ctx context.Context) bool {
	session, ok := server.ClientSessionFromContext(ctx).(server.SessionWithClientInfo)
	if !ok {
		return false
	}
	extension, ok := session.GetClientCapabilities().Extensions[ExtensionID]
	if !ok {
		return false
	}
	// Extensions uses arbitrary JSON values, including typed values supplied
	// by in-process clients.
	data, err := json.Marshal(extension)
	if err != nil {
		return false
	}
	var ui struct {
		MIMETypes []string `json:"mimeTypes"`
	}
	return json.Unmarshal(data, &ui) == nil && slices.Contains(ui.MIMETypes, MIMEType)
}
