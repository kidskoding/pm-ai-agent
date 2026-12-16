package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"google.golang.org/genai"

	"github.com/kidskoding/pm-ai-agent/pkg/backlog"
)

// gemini serves canned generateContent replies in order and keeps each
// request body, so tests go through the real SDK and wire format.
type gemini struct {
	mu       sync.Mutex
	replies  []string
	requests []map[string]any
}

func (g *gemini) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !strings.HasSuffix(r.URL.Path, "/models/test-model:generateContent") {
		http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		return
	}
	body, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	g.requests = append(g.requests, req)
	if len(g.replies) == 0 {
		http.Error(w, "no reply left", http.StatusInternalServerError)
		return
	}
	reply := g.replies[0]
	g.replies = g.replies[1:]
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, reply)
}

func newTestAgent(t *testing.T, replies ...string) (*PMAgent, *gemini) {
	t.Helper()
	g := &gemini{replies: replies}
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:      "test-key",
		Backend:     genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	return newAgent(client.Models, "test-model", t.TempDir(), "main.go\n", nil), g
}

const (
	createTaskCall = `{"candidates":[{"content":{"role":"model","parts":[
		{"functionCall":{"name":"create_task","args":{"title":"Add login","user_story":"As a user I want to log in","priority":"HIGH"}},"thoughtSignature":"c2lnbmF0dXJl"}
	]}}]}`
	textReply = `{"candidates":[{"content":{"role":"model","parts":[{"text":"I added Add login to the backlog."}]}}]}`
)

func TestToolResultsGoBackToTheModel(t *testing.T) {
	a, g := newTestAgent(t, createTaskCall, textReply)

	answer, err := a.GenerateResponse(context.Background(), "We need a login page")
	if err != nil {
		t.Fatal(err)
	}
	if answer != "I added Add login to the backlog." {
		t.Fatalf("answer: %q", answer)
	}
	tasks, _ := backlog.Load(a.tools.root)
	if len(tasks) != 1 || tasks[0].Title != "Add login" {
		t.Fatalf("backlog: %+v", tasks)
	}

	if len(g.requests) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(g.requests))
	}
	second, _ := json.Marshal(g.requests[1]["contents"])
	for _, want := range []string{`"thoughtSignature":"c2lnbmF0dXJl"`, `"functionResponse"`, `Created task \"Add login\"`} {
		if !strings.Contains(string(second), want) {
			t.Errorf("second request is missing %s:\n%s", want, second)
		}
	}
	if _, ok := g.requests[0]["systemInstruction"]; !ok {
		t.Error("the system prompt wasn't sent")
	}
}

func TestHistoryCarriesAcrossTurns(t *testing.T) {
	a, g := newTestAgent(t, textReply, textReply)
	ctx := context.Background()
	if _, err := a.GenerateResponse(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.GenerateResponse(ctx, "second"); err != nil {
		t.Fatal(err)
	}
	if n := len(g.requests[1]["contents"].([]any)); n != 3 {
		t.Fatalf("second turn sent %d messages, want 3", n)
	}
}

func TestFailedTurnLeavesHistoryAlone(t *testing.T) {
	a, _ := newTestAgent(t, textReply)
	ctx := context.Background()
	if _, err := a.GenerateResponse(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.GenerateResponse(ctx, "second"); err == nil {
		t.Fatal("expected an error once the server runs out of replies")
	}
	if len(a.history) != 2 {
		t.Fatalf("history has %d messages after a failed turn, want 2", len(a.history))
	}
}

type loopingModel struct{ calls int }

func (m *loopingModel) GenerateContent(context.Context, string, []*genai.Content, *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
	m.calls++
	return &genai.GenerateContentResponse{Candidates: []*genai.Candidate{{Content: genai.NewContentFromParts(
		[]*genai.Part{genai.NewPartFromFunctionCall("scan_todos", nil)}, genai.RoleModel)}}}, nil
}

func TestToolLoopIsBounded(t *testing.T) {
	m := &loopingModel{}
	a := newAgent(m, "test-model", t.TempDir(), "", nil)
	_, err := a.GenerateResponse(context.Background(), "go")
	if err == nil || m.calls != maxToolRounds {
		t.Fatalf("got %v after %d calls", err, m.calls)
	}
}

type blockedModel struct{}

func (blockedModel) GenerateContent(context.Context, string, []*genai.Content, *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
	return &genai.GenerateContentResponse{PromptFeedback: &genai.GenerateContentResponsePromptFeedback{BlockReason: genai.BlockedReasonSafety}}, nil
}

func TestBlockedPromptIsAnError(t *testing.T) {
	a := newAgent(blockedModel{}, "test-model", t.TempDir(), "", nil)
	_, err := a.GenerateResponse(context.Background(), "go")
	if err == nil || !strings.Contains(err.Error(), "SAFETY") {
		t.Fatalf("got %v", err)
	}
}

func TestRunKeepsChatHistoryClean(t *testing.T) {
	a, g := newTestAgent(t, textReply, textReply)
	ctx := context.Background()
	if _, err := a.Run(ctx, "write the standup"); err != nil {
		t.Fatal(err)
	}
	if len(a.history) != 0 {
		t.Fatalf("Run added %d messages to the chat", len(a.history))
	}
	if _, err := a.GenerateResponse(ctx, "hello"); err != nil {
		t.Fatal(err)
	}
	if n := len(g.requests[1]["contents"].([]any)); n != 1 {
		t.Fatalf("chat turn sent %d messages, want just its own", n)
	}
}

func TestFailedTurnRemembersToolsThatRan(t *testing.T) {
	a, _ := newTestAgent(t, createTaskCall)
	if _, err := a.GenerateResponse(context.Background(), "We need a login page"); err == nil {
		t.Fatal("expected an error once the server runs out of replies")
	}
	if len(a.history) != 2 {
		t.Fatalf("history has %d messages, want the prompt and a note", len(a.history))
	}
	note := a.history[1]
	if note.Role != genai.RoleModel || !strings.Contains(note.Parts[0].Text, `create_task: Created task "Add login"`) {
		t.Fatalf("note: %+v", note.Parts[0])
	}
}

func TestOldToolOutputIsDropped(t *testing.T) {
	long := strings.Repeat("x", maxOldOutput+1)
	history := []*genai.Content{
		genai.NewContentFromText("read it", genai.RoleUser),
		genai.NewContentFromParts([]*genai.Part{
			{FunctionResponse: &genai.FunctionResponse{Name: "read_file", Response: map[string]any{"output": long}}},
			{FunctionResponse: &genai.FunctionResponse{Name: "scan_todos", Response: map[string]any{"output": "short"}}},
		}, genai.RoleUser),
	}
	got := compact(history)
	if out := got[1].Parts[0].FunctionResponse.Response["output"].(string); strings.Contains(out, "xxx") {
		t.Fatal("long output was kept")
	}
	if got[1].Parts[1] != history[1].Parts[1] {
		t.Fatal("short output was replaced")
	}
	if history[1].Parts[0].FunctionResponse.Response["output"] != long {
		t.Fatal("compact changed the original history")
	}
}
