package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"google.golang.org/genai"

	"github.com/kidskoding/pm-ai-agent/pkg/ghclient"
)

// DefaultModel is used when GEMINI_MODEL isn't set.
const DefaultModel = "gemini-3.8-flash"

// maxToolRounds stops a model that keeps calling tools without answering.
const maxToolRounds = 25

// Tool outputs from earlier turns longer than this are dropped from the chat
// history, so a few large file reads don't fill the context window.
const maxOldOutput = 2000

type generator interface {
	GenerateContent(ctx context.Context, model string, contents []*genai.Content, config *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error)
}

// PMAgent is a Gemini chat with tools for working on one project. It is
// safe for concurrent use: chat turns run one at a time, and Run calls run
// alongside them.
type PMAgent struct {
	gen    generator
	model  string
	config *genai.GenerateContentConfig
	tools  toolbox

	mu      sync.Mutex
	history []*genai.Content
}

// New connects to the Gemini API with GEMINI_API_KEY and uses GEMINI_MODEL,
// or DefaultModel when that's unset.
func New(ctx context.Context, projectContext string, github *ghclient.Client) (*PMAgent, error) {
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		return nil, errors.New("GEMINI_API_KEY is not set. Create a key at https://aistudio.google.com/apikey and add it to .env or your environment")
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: key, Backend: genai.BackendGeminiAPI})
	if err != nil {
		return nil, err
	}
	model := os.Getenv("GEMINI_MODEL")
	if model == "" {
		model = DefaultModel
	}
	return newAgent(client.Models, model, ".", projectContext, github), nil
}

func newAgent(gen generator, model, root, projectContext string, github *ghclient.Client) *PMAgent {
	return &PMAgent{
		gen:   gen,
		model: model,
		config: &genai.GenerateContentConfig{
			SystemInstruction: genai.NewContentFromText(systemPrompt(projectContext), genai.RoleUser),
			Tools:             []*genai.Tool{{FunctionDeclarations: toolDefs}},
		},
		tools: toolbox{root: root, github: github},
	}
}

func systemPrompt(projectContext string) string {
	return `You are the product manager for the software project in the current directory. Its files:

` + projectContext + `
Keep the backlog in backlog/ and PRDs in docs/prd/ with your tools. Read the relevant code before you propose work, and make each task specific enough to start on. When a tool reports an error, fix the call or tell the user what went wrong. Reply in plain text, since a terminal shows your answers.`
}

// Model is the name of the Gemini model the agent talks to.
func (a *PMAgent) Model() string {
	return a.model
}

// GenerateResponse sends prompt as the next message of the chat, runs any
// tools the model calls and returns its answer. A turn that fails before any
// tool runs leaves the chat as it was; one that fails after tools ran keeps a
// note of what they did, so the model knows on the next turn.
func (a *PMAgent) GenerateResponse(ctx context.Context, prompt string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	answer, history, err := a.turn(ctx, a.history, prompt)
	if history != nil {
		a.history = history
	}
	return answer, err
}

// Run answers prompt in a conversation of its own, so background work
// neither waits on the chat nor shows up in it.
func (a *PMAgent) Run(ctx context.Context, prompt string) (string, error) {
	answer, _, err := a.turn(ctx, nil, prompt)
	return answer, err
}

func (a *PMAgent) turn(ctx context.Context, history []*genai.Content, prompt string) (string, []*genai.Content, error) {
	request := genai.NewContentFromText(prompt, genai.RoleUser)
	turn := append(compact(history), request)
	var ran []string
	fail := func(err error) (string, []*genai.Content, error) {
		if len(ran) == 0 {
			return "", nil, err
		}
		note := "Before this turn failed I ran these tools, and their changes are in place:\n" +
			strings.Join(ran, "\n") + "\nThen it failed: " + err.Error()
		return "", append(history[:len(history):len(history)], request, genai.NewContentFromText(note, genai.RoleModel)), err
	}

	for range maxToolRounds {
		resp, err := a.gen.GenerateContent(ctx, a.model, turn, a.config)
		if err != nil {
			return fail(err)
		}
		content, err := firstContent(resp)
		if err != nil {
			return fail(err)
		}
		// The reply goes back as is: Gemini rejects function calls whose
		// thought signatures were dropped.
		turn = append(turn, content)

		var calls []*genai.FunctionCall
		var text strings.Builder
		for _, p := range content.Parts {
			switch {
			case p.FunctionCall != nil:
				calls = append(calls, p.FunctionCall)
			case p.Text != "" && !p.Thought:
				text.WriteString(p.Text)
			}
		}
		if len(calls) == 0 {
			return text.String(), turn, nil
		}

		results := make([]*genai.Part, len(calls))
		for i, c := range calls {
			out := a.tools.run(ctx, c)
			ran = append(ran, "- "+c.Name+": "+firstLine(out))
			results[i] = &genai.Part{FunctionResponse: &genai.FunctionResponse{
				ID:       c.ID,
				Name:     c.Name,
				Response: map[string]any{"output": out},
			}}
		}
		turn = append(turn, genai.NewContentFromParts(results, genai.RoleUser))
	}
	return fail(fmt.Errorf("the model kept calling tools for %d rounds without answering", maxToolRounds))
}

// compact copies history with long tool outputs replaced by a short note. The
// model can call the tool again if it still needs the output.
func compact(history []*genai.Content) []*genai.Content {
	out := make([]*genai.Content, len(history), len(history)+1)
	for i, c := range history {
		out[i] = c
		for j, p := range c.Parts {
			r := p.FunctionResponse
			if r == nil {
				continue
			}
			if s, _ := r.Response["output"].(string); len(s) <= maxOldOutput {
				continue
			}
			if out[i] == c {
				out[i] = &genai.Content{Role: c.Role, Parts: append([]*genai.Part(nil), c.Parts...)}
			}
			out[i].Parts[j] = &genai.Part{FunctionResponse: &genai.FunctionResponse{
				ID:       r.ID,
				Name:     r.Name,
				Response: map[string]any{"output": "(output dropped from an earlier turn to save space; call the tool again if you need it)"},
			}}
		}
	}
	return out
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

func firstContent(resp *genai.GenerateContentResponse) (*genai.Content, error) {
	if len(resp.Candidates) == 0 {
		if fb := resp.PromptFeedback; fb != nil && fb.BlockReason != "" {
			return nil, fmt.Errorf("the prompt was blocked: %s", fb.BlockReason)
		}
		return nil, errors.New("the model returned no answer")
	}
	c := resp.Candidates[0]
	if c.Content == nil || len(c.Content.Parts) == 0 {
		return nil, fmt.Errorf("the model returned an empty answer (finish reason %s)", c.FinishReason)
	}
	return c.Content, nil
}
