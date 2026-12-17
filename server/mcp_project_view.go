package main

import (
	_ "embed"

	"github.com/mark3labs/mcp-go/mcp"

	things "github.com/JamesHJung/things-cloud-mcp"
	"github.com/JamesHJung/things-cloud-mcp/sync"
)

const (
	projectTasksURI        = "ui://things-cloud/project-tasks.html"
	projectTagNamesMetaKey = "things-cloud-mcp/tagNames"
)

//go:embed views/project-tasks.html
var projectTasksHTML string

type projectTasksContent struct {
	ProjectUUID string          `json:"project_uuid"`
	Project     string          `json:"project"`
	Tasks       []taskOutput    `json:"tasks"`
	Headings    []headingOutput `json:"headings"`
}

func projectTasksResult(state *sync.State, projectUUID string, tasks []*things.Task) *mcp.CallToolResult {
	headings, err := projectHeadings(state, projectUUID)
	if err != nil {
		return mcp.NewToolResultError(err.Error())
	}
	content := projectTasksContent{
		ProjectUUID: projectUUID,
		Tasks:       formatTasks(state, tasks),
		Headings:    headings,
	}
	result := jsonToolResultWithIndent(content.Tasks, true)
	if result.IsError {
		return result
	}

	// A missing parent or tag must not discard the task list. The view falls
	// back to a generic title and tag IDs when the corresponding names are absent.
	if project, err := state.Task(projectUUID); err == nil && project != nil {
		content.Project = project.Title
	}
	result.StructuredContent = content

	tagNames := make(map[string]string)
	for _, task := range content.Tasks {
		for _, id := range task.Tags {
			if _, seen := tagNames[id]; seen {
				continue
			}
			tagNames[id] = id
			if tag, err := state.Tag(id); err == nil && tag != nil && tag.Title != "" {
				tagNames[id] = tag.Title
			}
		}
	}
	if len(tagNames) > 0 {
		result.Meta = &mcp.Meta{AdditionalFields: map[string]any{
			projectTagNamesMetaKey: tagNames,
		}}
	}
	return result
}
