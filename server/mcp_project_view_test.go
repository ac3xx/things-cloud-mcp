package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	mcpclient "github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"

	things "github.com/JamesHJung/things-cloud-mcp"
	"github.com/JamesHJung/things-cloud-mcp/internal/mcpapps"
	"github.com/JamesHJung/things-cloud-mcp/sync"
)

func TestProjectTasksOverMCP(t *testing.T) {
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version/1/account/test":
			fmt.Fprint(w, `{"history-key":"test-history"}`)
		case "/version/1/history/test-history":
			fmt.Fprint(w, `{"latest-server-index":14}`)
		case "/version/1/history/test-history/items":
			fmt.Fprint(w, `{"current-item-index":14,"items":[
				{"project":{"e":"Task7","t":0,"p":{"tt":"Spring launch","tp":1}}},
				{"tag":{"e":"Tag4","t":0,"p":{"tt":"Planning"}}},
				{"task":{"e":"Task7","t":0,"p":{"tt":"Draft brief","pr":["project"],"dd":1773014400,"tg":["tag"],"ix":1}}},
				{"completed":{"e":"Task7","t":0,"p":{"tt":"Completed task","pr":["project"],"ss":3}}},
				{"heading":{"e":"Task7","t":0,"p":{"tt":"Preparation","tp":2,"pr":["project"],"ix":2}}},
				{"empty-heading":{"e":"Task7","t":0,"p":{"tt":"Follow-up","tp":2,"pr":["project"],"ix":1}}},
				{"trashed-heading":{"e":"Task7","t":0,"p":{"tt":"Archived","tp":2,"pr":["project"],"tr":true}}},
				{"section-task":{"e":"Task7","t":0,"p":{"tt":"Review brief","agr":["heading"],"ix":2}}},
				{"section-completed":{"e":"Task7","t":0,"p":{"tt":"Completed under heading","agr":["heading"],"ss":3}}},
				{"section-trashed":{"e":"Task7","t":0,"p":{"tt":"Trashed under heading","agr":["heading"],"tr":true}}},
				{"section-both":{"e":"Task7","t":0,"p":{"tt":"Send brief","pr":["project"],"agr":["heading"],"ix":3}}},
				{"section-parent":{"e":"Task7","t":0,"p":{"tt":"File brief","pr":["heading"],"ix":4}}},
				{"other-heading":{"e":"Task7","t":0,"p":{"tt":"Elsewhere","tp":2,"pr":["other-project"]}}},
				{"other-task":{"e":"Task7","t":0,"p":{"tt":"Other task","agr":["other-heading"]}}}
			]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(cloud.Close)

	t.Run("streamable HTTP", func(t *testing.T) {
		state, err := sync.Open(filepath.Join(t.TempDir(), "things.db"), things.New(cloud.URL, "test", ""))
		if err != nil {
			t.Fatal(err)
		}
		previous := syncer
		syncer = state
		t.Cleanup(func() {
			syncer = previous
			_ = state.Close()
		})

		endpoint := httptest.NewServer(newMCPHandler())
		t.Cleanup(endpoint.Close)
		testProjectTasksTransport(t, func() (*mcpclient.Client, error) {
			return mcpclient.NewStreamableHttpClient(endpoint.URL + "/mcp")
		})
	})

	t.Run("compiled stdio server", func(t *testing.T) {
		binary := os.Getenv("THINGS_MCP_TEST_BINARY")
		if binary == "" {
			t.Skip("set THINGS_MCP_TEST_BINARY to test the compiled executable")
		}
		testProjectTasksTransport(t, func() (*mcpclient.Client, error) {
			return mcpclient.NewStdioMCPClient(binary, []string{
				"THINGS_USERNAME=test",
				"THINGS_PASSWORD=test",
				"THINGS_API_ENDPOINT=" + cloud.URL,
				"THINGS_DB_PATH=" + filepath.Join(t.TempDir(), "things.db"),
			}, "-stdio")
		})
	})
}

func testProjectTasksTransport(t *testing.T, connect func() (*mcpclient.Client, error)) {
	t.Helper()

	var legacyText string
	for _, apps := range []bool{false, true} {
		t.Run(fmt.Sprintf("apps=%t", apps), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			c, err := connect()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.Close() })
			if err := c.Start(ctx); err != nil {
				t.Fatal(err)
			}

			params := mcp.InitializeParams{
				ProtocolVersion: "2025-11-25",
				ClientInfo:      mcp.Implementation{Name: "test", Version: "1"},
			}
			if apps {
				params.Capabilities.Extensions = map[string]any{
					mcpapps.ExtensionID: map[string]any{"mimeTypes": []string{mcpapps.MIMEType}},
				}
			}
			init, err := c.Initialize(ctx, mcp.InitializeRequest{Params: params})
			if err != nil {
				t.Fatal(err)
			}
			if init.Capabilities.Resources == nil {
				t.Fatal("server did not advertise resources")
			}

			const toolName = "things_list_project_tasks"
			tools, err := c.ListTools(ctx, mcp.ListToolsRequest{})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, tool := range tools.Tools {
				if tool.Name != toolName {
					continue
				}
				found = true
				meta, err := json.Marshal(tool.Meta)
				if err != nil || string(meta) != `{"ui":{"resourceUri":"`+projectTasksURI+`"}}` {
					t.Fatalf("unexpected tool metadata: %s (%v)", meta, err)
				}
			}
			if !found {
				t.Fatalf("%s was absent from tools/list", toolName)
			}

			result, err := c.CallTool(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
				Name: toolName, Arguments: map[string]any{"project_uuid": "project"},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if result.IsError || len(result.Content) != 1 {
				t.Fatalf("unexpected tool result: %#v", result)
			}
			fallback, ok := result.Content[0].(mcp.TextContent)
			if !ok {
				t.Fatalf("expected a text fallback, got %T", result.Content[0])
			}
			var tasks []taskOutput
			if err := json.Unmarshal([]byte(fallback.Text), &tasks); err != nil {
				t.Fatal(err)
			}
			want := []taskOutput{{
				UUID: "task", Title: "Draft brief", Status: "open", Type: "task",
				Deadline: "2026-03-09", ProjectID: "project", Tags: []string{"tag"},
			}, {
				UUID: "section-task", Title: "Review brief", Status: "open", Type: "task",
				ProjectID: "project", HeadingID: "heading", Heading: "Preparation",
			}, {
				UUID: "section-both", Title: "Send brief", Status: "open", Type: "task",
				ProjectID: "project", HeadingID: "heading", Heading: "Preparation",
			}, {
				UUID: "section-parent", Title: "File brief", Status: "open", Type: "task",
				ProjectID: "project", HeadingID: "heading", Heading: "Preparation",
			}}
			if !reflect.DeepEqual(tasks, want) {
				t.Fatalf("text fallback = %#v, want %#v", tasks, want)
			}
			wantHeadings := []headingOutput{
				{UUID: "empty-heading", Title: "Follow-up"},
				{UUID: "heading", Title: "Preparation"},
			}
			if !apps {
				legacyText = fallback.Text
				var projects []taskOutput
				decodeToolText(t, c, "things_list_projects", nil, &projects)
				if len(projects) != 1 || projects[0].UUID != "project" || !reflect.DeepEqual(projects[0].Headings, wantHeadings) {
					t.Fatalf("unexpected projects: %#v", projects)
				}
				var task taskOutput
				decodeToolText(t, c, "things_get_task", map[string]any{"uuid": "section-task"}, &task)
				if !reflect.DeepEqual(task, want[1]) {
					t.Fatalf("unexpected task detail: %#v", task)
				}
				return
			}
			if fallback.Text != legacyText {
				t.Error("Apps support altered the text response")
			}

			var data projectTasksContent
			if err := json.Unmarshal(result.RawStructuredContent, &data); err != nil {
				t.Fatal(err)
			}
			if data.Project != "Spring launch" || data.ProjectUUID != "project" ||
				!reflect.DeepEqual(data.Tasks, want) || !reflect.DeepEqual(data.Headings, wantHeadings) {
				t.Errorf("unexpected structured content: %#v", data)
			}
			if result.Meta == nil || !reflect.DeepEqual(result.Meta.AdditionalFields[projectTagNamesMetaKey],
				map[string]any{"tag": "Planning"}) {
				t.Errorf("unexpected result metadata: %#v", result.Meta)
			}

			resource, err := c.ReadResource(ctx, mcp.ReadResourceRequest{Params: mcp.ReadResourceParams{URI: projectTasksURI}})
			if err != nil || len(resource.Contents) != 1 {
				t.Fatalf("resources/read = %#v, %v", resource, err)
			}
			html, ok := resource.Contents[0].(mcp.TextResourceContents)
			if !ok || html.URI != projectTasksURI || html.MIMEType != mcpapps.MIMEType ||
				html.Text != projectTasksHTML || !strings.HasPrefix(html.Text, "<!doctype html>") ||
				!reflect.DeepEqual(html.Meta["ui"], map[string]any{"prefersBorder": true}) {
				t.Fatalf("unexpected project view metadata or HTML")
			}

			empty, err := c.CallTool(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{
				Name: toolName, Arguments: map[string]any{"project_uuid": "project", "offset": len(want)},
			}})
			if err != nil || empty.IsError {
				t.Fatalf("empty project page: %#v, %v", empty, err)
			}
			if err := json.Unmarshal(empty.RawStructuredContent, &data); err != nil {
				t.Fatal(err)
			}
			if data.Project != "Spring launch" || data.Tasks == nil || len(data.Tasks) != 0 ||
				!reflect.DeepEqual(data.Headings, wantHeadings) || empty.Content[0].(mcp.TextContent).Text != "[]" {
				t.Errorf("unexpected empty page: %#v", data)
			}
		})
	}
}

func decodeToolText(t *testing.T, c *mcpclient.Client, name string, arguments map[string]any, out any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	result, err := c.CallTool(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{Name: name, Arguments: arguments},
	})
	if err != nil || result.IsError || len(result.Content) != 1 {
		t.Fatalf("%s returned %#v, %v", name, result, err)
	}
	fallback, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("%s returned %T, want text", name, result.Content[0])
	}
	if err := json.Unmarshal([]byte(fallback.Text), out); err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
}
