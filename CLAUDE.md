# pm-ai-agent

A terminal app where a Gemini agent acts as product manager for the git repository it runs in. It keeps a backlog in `backlog/`, writes PRDs and reports under `docs/`, posts GitHub issues, and runs grooming, standup and stakeholder workflows in the background.

## Commands

Tools come from devenv (`devenv shell`).

```sh
go build ./...
go test -race ./...
go vet ./...
golangci-lint run ./...
gofmt -l .
alejandra --check devenv.nix
```

CI runs all of these, so run them before pushing.

## Layout

- `main.go`: reads config, builds the agent, starts the daemon and the UI.
- `internal/agent`: the Gemini chat, its tool loop and the tools. `GenerateResponse` is the chat; `Run` answers in a fresh conversation for workflows.
- `internal/workflows`: grooming, standup and stakeholder update.
- `internal/daemon`: runs workflows on new commits and on a schedule.
- `internal/tui`: the Bubble Tea UI. State and keys in `model.go`, rendering in `view.go`, colors in `styles.go`.
- `pkg/`: backlog files, git, the project scan, the scheduler and the GitHub client.

## Code

- Every line should earn its place. Leave out anything the code doesn't need.
- Write a comment only when it explains a why the code can't show, in a line or two.
- Tools never touch files outside the project root. Use `os.Root` for reads.
- Tests don't call the real Gemini API. Use the fake server in `internal/agent/agent_test.go`.
- Match the code around you in naming, error handling and tests.

## UI

- Colors come from `internal/tui/styles.go`. Text keeps the terminal's foreground; color only marks focus and state.
- No Nerd Font glyphs or emoji. Every view handles loading, empty and error states and fits the terminal at 50x12 and up.
- Put new screenshots in the PR for any UI change.

## Tooling

- Declare tools in `devenv.nix`. Format Nix with alejandra, never nixfmt.

## Pull requests

- Never push to master. Every change goes through a small PR from its own branch, stacked when one builds on another.
- Commits follow Conventional Commits.
