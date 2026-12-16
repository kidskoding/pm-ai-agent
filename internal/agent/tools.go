package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"google.golang.org/genai"

	"github.com/kidskoding/pm-ai-agent/pkg/backlog"
	"github.com/kidskoding/pm-ai-agent/pkg/ghclient"
	"github.com/kidskoding/pm-ai-agent/pkg/git"
	"github.com/kidskoding/pm-ai-agent/pkg/models"
)

// maxReadBytes keeps one read_file call from filling the model's context.
const maxReadBytes = 64 << 10

var toolDefs = []*genai.FunctionDeclaration{
	function("create_task", "Add a task to the project backlog.", map[string]any{
		"title":      prop("string", "Short, specific task title"),
		"user_story": prop("string", "As a <user>, I want <goal> so that <reason>"),
		"priority":   map[string]any{"type": "string", "enum": []string{"LOW", "MEDIUM", "HIGH"}},
	}, "title", "user_story", "priority"),
	function("delete_task", "Remove a task from the backlog by its title.", map[string]any{
		"title": prop("string", "Title of the task to delete"),
	}, "title"),
	function("read_file", "Read a file in the project, by path relative to the project root.", map[string]any{
		"path": prop("string", "Relative path to the file"),
	}, "path"),
	function("generate_prd", "Write a product requirements document to docs/prd/.", map[string]any{
		"filename": prop("string", "File name such as auth_service.md"),
		"content":  prop("string", "Full Markdown content of the PRD"),
	}, "filename", "content"),
	function("scan_todos", "List the TODO and FIXME comments in the project's source files.", map[string]any{}),
	function("read_git_log", "Read the most recent commits with author, date and message.", map[string]any{
		"n": prop("integer", "Number of commits, at most 50"),
	}, "n"),
	function("post_github_issue", "Open a GitHub issue on the project's repository.", map[string]any{
		"title":  prop("string", "Issue title"),
		"body":   prop("string", "Issue body in Markdown"),
		"labels": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	}, "title", "body"),
}

func function(name, description string, properties map[string]any, required ...string) *genai.FunctionDeclaration {
	params := map[string]any{"type": "object", "properties": properties}
	if len(required) > 0 {
		params["required"] = required
	}
	return &genai.FunctionDeclaration{
		Name:                 name,
		Description:          description,
		ParametersJsonSchema: params,
	}
}

func prop(typ, description string) map[string]any {
	return map[string]any{"type": typ, "description": description}
}

// toolbox runs the agent's tools against one project directory.
type toolbox struct {
	root   string
	github *ghclient.Client
}

// run executes a tool call and returns what the model should see. Failures
// come back as text too, so the model can correct itself or tell the user.
func (t toolbox) run(ctx context.Context, call *genai.FunctionCall) string {
	out, err := t.dispatch(ctx, call)
	if err != nil {
		return "Error: " + err.Error()
	}
	return out
}

func (t toolbox) dispatch(ctx context.Context, call *genai.FunctionCall) (string, error) {
	switch call.Name {
	case "create_task":
		var args models.Task
		if err := decode(call, &args); err != nil {
			return "", err
		}
		args.Priority = models.Priority(strings.ToUpper(string(args.Priority)))
		file, err := backlog.Add(t.root, args)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Created task %q in %s.", args.Title, file), nil

	case "delete_task":
		var args struct {
			Title string `json:"title"`
		}
		if err := decode(call, &args); err != nil {
			return "", err
		}
		deleted, err := backlog.Delete(t.root, args.Title)
		if err != nil {
			return "", err
		}
		if !deleted {
			return fmt.Sprintf("No task titled %q.", args.Title), nil
		}
		return fmt.Sprintf("Deleted task %q.", args.Title), nil

	case "read_file":
		var args struct {
			Path string `json:"path"`
		}
		if err := decode(call, &args); err != nil {
			return "", err
		}
		return t.readFile(args.Path)

	case "generate_prd":
		var args struct {
			Filename string `json:"filename"`
			Content  string `json:"content"`
		}
		if err := decode(call, &args); err != nil {
			return "", err
		}
		file, err := t.writePRD(args.Filename, args.Content)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Wrote %s.", file), nil

	case "scan_todos":
		items, err := git.ScanTodos(t.root)
		if err != nil {
			return "", err
		}
		if len(items) == 0 {
			return "No TODO or FIXME comments found.", nil
		}
		var sb strings.Builder
		for _, item := range items {
			fmt.Fprintf(&sb, "%s:%d: %s\n", item.File, item.Line, item.Text)
		}
		return sb.String(), nil

	case "read_git_log":
		var args struct {
			N int `json:"n"`
		}
		if err := decode(call, &args); err != nil {
			return "", err
		}
		if args.N <= 0 {
			args.N = 10
		}
		args.N = min(args.N, 50)
		commits, err := git.ReadLog(t.root, args.N)
		if err != nil {
			return "", err
		}
		var sb strings.Builder
		for _, c := range commits {
			fmt.Fprintf(&sb, "%s %s (%s): %s\n", c.Hash[:7], c.Author, c.Date, c.Message)
		}
		return sb.String(), nil

	case "post_github_issue":
		var args struct {
			Title  string   `json:"title"`
			Body   string   `json:"body"`
			Labels []string `json:"labels"`
		}
		if err := decode(call, &args); err != nil {
			return "", err
		}
		if t.github == nil {
			return "", errors.New("GitHub isn't set up; set GITHUB_TOKEN and GITHUB_REPO to post issues")
		}
		if err := t.github.CreateIssue(ctx, args.Title, args.Body, args.Labels); err != nil {
			return "", err
		}
		return fmt.Sprintf("Opened GitHub issue %q.", args.Title), nil
	}

	return "", fmt.Errorf("unknown tool %q", call.Name)
}

func decode(call *genai.FunctionCall, v any) error {
	data, err := json.Marshal(call.Args)
	if err == nil {
		err = json.Unmarshal(data, v)
	}
	if err != nil {
		return fmt.Errorf("invalid arguments for %s: %w", call.Name, err)
	}
	return nil
}

func (t toolbox) readFile(name string) (string, error) {
	root, err := os.OpenRoot(t.root)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()

	// os.Root refuses any path that leaves the project, through symlinks too.
	f, err := root.Open(filepath.Clean(name))
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, maxReadBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxReadBytes {
		return fmt.Sprintf("%s (first %d bytes):\n\n%s", name, maxReadBytes, data[:maxReadBytes]), nil
	}
	return fmt.Sprintf("%s:\n\n%s", name, data), nil
}

func (t toolbox) writePRD(filename, content string) (string, error) {
	if filename == "" || path.Base(filename) != filename || strings.ContainsAny(filename, `/\`) {
		return "", fmt.Errorf("PRD filename %q must be a plain file name", filename)
	}
	if filepath.Ext(filename) != ".md" {
		filename += ".md"
	}

	root, err := os.OpenRoot(t.root)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()

	dir := filepath.Join("docs", "prd")
	if err := root.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	file := filepath.Join(dir, filename)
	if err := root.WriteFile(file, []byte(content), 0o644); err != nil {
		return "", err
	}
	return file, nil
}
