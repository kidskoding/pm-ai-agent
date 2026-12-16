# pm-ai-agent

A product manager for your repository that runs in the terminal.

![The chat view](docs/images/chat.png)

You run pm-ai-agent inside a project and talk to it. It reads the code and the git history, keeps a backlog of tasks, writes PRDs, and opens GitHub issues. In the background it grooms the backlog after each commit, writes a daily standup from the last day of commits, and posts a weekly update for stakeholders. It uses Google's Gemini models.

Everything it makes is a plain file in the project: tasks are JSON files in `backlog/`, PRDs and reports are Markdown under `docs/`. You can review them in a diff and commit them like any other change.

## Install

You need Go 1.25 or newer and git.

```sh
go install github.com/kidskoding/pm-ai-agent@latest
```

Then get a Gemini API key from [Google AI Studio](https://aistudio.google.com/apikey).

## Run it

Start it from the root of the project you want it to manage:

```sh
cd ~/code/storefront
export GEMINI_API_KEY=your-key
pm-ai-agent
```

It also reads a `.env` file in that directory, so you can keep the key there instead. Add `.env` to the project's `.gitignore` if it isn't already.

| Variable | Required | What it does |
|----------|----------|--------------|
| `GEMINI_API_KEY` | Yes | Your Gemini API key |
| `GEMINI_MODEL` | No | The model to use. Defaults to `gemini-3.8-flash` |
| `GITHUB_TOKEN` | No | A token that can create issues in the repository |
| `GITHUB_REPO` | No | The repository as `owner/name` |
| `STANDUP_TIME` | No | When the daily standup runs, as `HH:MM`. Defaults to `09:00` |

Without `GITHUB_TOKEN` and `GITHUB_REPO`, everything still works except posting to GitHub.

## Using it

There are three views. Tab and Shift+Tab move between them, and Ctrl+C quits.

**Chat** is where you talk to the agent. Ask it about the code ("where do we handle refunds?"), or give it work: "add a high priority task for CSV export", "write a PRD for single sign-on", "open an issue for the flaky checkout test". It can read any file in the project, list TODO and FIXME comments, read the git log, add and remove backlog tasks, write PRDs to `docs/prd/` and open GitHub issues. It remembers the conversation until you quit. Page Up and Page Down scroll, and Esc clears what you've typed.

**Backlog** lists the tasks in `backlog/`, open ones first with the most urgent at the top. Use the arrow keys to pick one and read its full user story. Press `r` to reload after editing the files yourself.

![The backlog view](docs/images/backlog.png)

**Workflows** shows the jobs that run on their own while pm-ai-agent is open, and how each one's last run went:

| Workflow | When it runs | What it does |
|----------|--------------|--------------|
| Backlog grooming | After each new commit | Turns new TODOs and recent commits into backlog tasks, skipping ones already there |
| Daily standup | Every day at `STANDUP_TIME` | Summarizes the last 24 hours of commits per person into `docs/standups/`, and adds it to a `standup-log` issue |
| Stakeholder update | Mondays at 09:00 | Writes the week's progress into `docs/updates/` and opens a `stakeholder-update` issue |

![The workflows view](docs/images/workflows.png)

The workflows only run while the app is open. A standup is skipped on a day with no commits.

## How it works

The agent is a Gemini chat with tools. Each answer can take several rounds: the model asks for a tool, such as reading a file or adding a task, gets the result back and carries on until it has an answer. File reads are confined to the project directory. The background workflows each run in a conversation of their own, so they don't mix with your chat.

```
main.go               wires everything together and starts the UI
internal/agent        the Gemini chat and its tools
internal/workflows    grooming, standup and stakeholder update
internal/daemon       runs the workflows on commits and on a schedule
internal/tui          the terminal UI (Bubble Tea)
pkg/backlog           tasks as JSON files in backlog/
pkg/git               git log, project files and TODO scanning
pkg/scanner           the file list the agent starts with
pkg/scheduler         daily and weekly jobs
pkg/ghclient          GitHub issues
```

## Development

The tools come from [devenv](https://devenv.sh). Run `devenv shell` to get Go, golangci-lint and alejandra, or use your own Go 1.25 or newer.

```sh
go run .
go test -race ./...
golangci-lint run ./...
```

The tests don't call Gemini. The agent tests run the real SDK against a fake server, so they check the full tool loop without an API key. CI runs gofmt, go vet, golangci-lint and the tests on every pull request.

## License

[MIT](LICENSE)
