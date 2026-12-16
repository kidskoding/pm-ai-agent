package agent

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/llms/googleai"

	"github.com/kidskoding/pm-ai-agent/pkg/ghclient"
)

type PMAgent struct {
	LLM     *googleai.GoogleAI
	History []llms.MessageContent
	tools   toolbox
}

func NewPMAgent(ctx context.Context, projectContext string, github *ghclient.Client) (*PMAgent, error) {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY environment variable is not set")
	}

	llm, err := googleai.New(ctx, googleai.WithAPIKey(apiKey))
	if err != nil {
		return nil, err
	}

	preamble := fmt.Sprintf(`You are an Elite Autonomous Product Manager. 
You are currently managing a Go project with the following structure:
%s

Your capabilities:
1. CREATE_TASK: Add items to the JSON backlog.
2. DELETE_TASK: Remove items from the backlog by their exact title.
3. READ_FILE: Inspect actual source code to give precise technical PM advice.
4. GENERATE_PRD: Write deep, professional Product Requirement Documents in Markdown.
5. SCAN_TODOS: Look for TODO/FIXME in the source code.
6. READ_GIT_LOG: See what the engineers have been shipping.
7. POST_GITHUB_ISSUE: Escalate tasks to GitHub Issues.

Strategic Mandate:
- Don't just answer questions; proactively manage the project.
- If you notice a file is missing or a feature is underspecified, READ the relevant code and propose a TASK.
- Use tools to maintain a 'Single Source of Truth' in the 'backlog/' and 'docs/prd/' directories.`, projectContext)

	history := []llms.MessageContent{
		llms.TextParts(llms.ChatMessageTypeSystem, preamble),
	}

	return &PMAgent{
		LLM:     llm,
		History: history,
		tools:   toolbox{root: ".", github: github},
	}, nil
}

func (a *PMAgent) GenerateResponse(ctx context.Context, prompt string) (string, error) {
	a.History = append(a.History, llms.TextParts(llms.ChatMessageTypeGeneric, prompt))

	resp, err := a.LLM.GenerateContent(ctx, a.History,
		llms.WithModel("gemini-2.0-flash"),
		llms.WithTools(toolDefs),
	)
	if err != nil {
		return "", err
	}

	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("no response from agent")
	}

	choice := resp.Choices[0]

	if len(choice.ToolCalls) > 0 {
		var toolResults []string
		for _, tc := range choice.ToolCalls {
			toolResults = append(toolResults, a.tools.run(ctx, *tc.FunctionCall))
		}

		// Combine tool results and return
		finalMsg := strings.Join(toolResults, "\n")
		a.History = append(a.History, llms.TextParts(llms.ChatMessageTypeAI, finalMsg))
		return finalMsg, nil
	}

	responseText := choice.Content
	a.History = append(a.History, llms.TextParts(llms.ChatMessageTypeAI, responseText))

	return responseText, nil
}
