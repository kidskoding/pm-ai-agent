package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/kidskoding/pm-ai-agent/pkg/models"
)

const (
	margin = 1
	// chatChrome counts the rows around the chat: header, rule, rule,
	// input and key help. The other views have no input row.
	chatChrome = 5
	minWidth   = 50
	minHeight  = 12
	gap        = "  "
)

var viewNames = [viewCount]string{"Chat", "Backlog", "Workflows"}

func (m Model) View() string {
	if m.width == 0 {
		return ""
	}
	if m.width < minWidth || m.height < minHeight {
		return mutedStyle.Render(fmt.Sprintf("Make the terminal at least %d columns wide and %d rows tall.", minWidth, minHeight))
	}

	inner := m.width - 2*margin
	rule := ruleStyle.Render(strings.Repeat("─", inner))

	var lines []string
	lines = append(lines, m.header(inner), rule)
	switch m.view {
	case chatView:
		lines = append(lines, fit(m.chatBody(inner), m.chat.Height), rule, m.input.View())
	case backlogView:
		h := m.height - chatChrome + 1
		lines = append(lines, fit(m.backlogBody(inner, h), h), rule)
	case workflowsView:
		h := m.height - chatChrome + 1
		lines = append(lines, fit(m.workflowsBody(inner), h), rule)
	}
	lines = append(lines, m.help(inner))

	pad := strings.Repeat(" ", margin)
	out := strings.Split(strings.Join(lines, "\n"), "\n")
	for i, line := range out {
		out[i] = pad + ansi.Truncate(line, inner, "…")
	}
	return strings.Join(out, "\n")
}

func (m Model) header(width int) string {
	parts := []string{boldStyle.Render("pm-ai-agent") + " "}
	for v, name := range viewNames {
		if view(v) == backlogView && m.loaded && m.backlogErr == nil && len(m.tasks) > 0 {
			name += " " + strconv.Itoa(len(m.tasks))
		}
		style := inactiveTabStyle
		if view(v) == m.view {
			style = activeTabStyle
		}
		parts = append(parts, style.Render(name))
	}
	left := strings.Join(parts, gap)

	var info []string
	for _, s := range []string{m.cfg.Project, m.cfg.ModelName} {
		if s != "" {
			info = append(info, s)
		}
	}
	return spread(left, mutedStyle.Render(strings.Join(info, " · ")), width)
}

func (m Model) help(width int) string {
	type hint struct{ key, desc string }
	var hints []hint
	switch m.view {
	case chatView:
		hints = []hint{{"enter", "send"}, {"tab", "switch view"}, {"ctrl+c", "quit"}, {"pgup/pgdn", "scroll"}, {"esc", "clear"}}
	case backlogView:
		if len(m.tasks) > 0 {
			hints = append(hints, hint{"↑/↓", "select"})
		}
		hints = append(hints, hint{"r", "reload"}, hint{"tab", "switch view"}, hint{"ctrl+c", "quit"})
	case workflowsView:
		hints = []hint{{"tab", "switch view"}, {"ctrl+c", "quit"}}
	}

	status := m.status()
	room := width - lipgloss.Width(status) - len(gap)
	var left string
	for i, h := range hints {
		keyStyle := plainStyle
		if m.view == chatView && m.waiting && i == 0 {
			keyStyle = mutedStyle
		}
		next := keyStyle.Render(h.key) + " " + mutedStyle.Render(h.desc)
		if left != "" {
			next = gap + gap + next
		}
		if lipgloss.Width(left+next) > room {
			break
		}
		left += next
	}
	return spread(left, status, width)
}

// status names the workflows running in the background, from any view.
func (m Model) status() string {
	var running []string
	for _, w := range m.cfg.Workflows {
		if m.runs[w.Name].Status == models.WorkflowRunning {
			running = append(running, w.Title)
		}
	}
	if len(running) == 0 {
		return ""
	}
	return m.spinner.View() + " " + warnStyle.Render(strings.Join(running, ", ")+" running")
}

func (m Model) chatBody(width int) string {
	if len(m.messages) > 0 || m.waiting {
		return m.chat.View()
	}

	reach := fmt.Sprintf("It can see the %d files in this project. ", m.cfg.FileCount)
	if m.cfg.FileCount == 0 {
		reach = "It couldn't list this project's files, so point it at the ones that matter. "
	}
	examples := []string{
		"Add a high priority task for CSV export",
		"Write a PRD for single sign-on",
		"What's missing before we can ship the next release?",
	}
	var sb strings.Builder
	sb.WriteString(wrap("Ask the agent about this project, or give it product work to do.", width))
	sb.WriteString("\n\n")
	for _, e := range examples {
		sb.WriteString(gap + mutedStyle.Render(e) + "\n")
	}
	sb.WriteString("\n")
	sb.WriteString(mutedStyle.Render(wrap(reach+"Tasks go in backlog/ and PRDs in docs/prd/.", width)))
	return sb.String()
}

func (m Model) chatContent() string {
	width := m.chat.Width
	if width <= 0 {
		return ""
	}
	blocks := make([]string, 0, len(m.messages)+1)
	for _, msg := range m.messages {
		var label string
		switch msg.role {
		case userRole:
			label = accentStyle.Bold(true).Render("You")
		case agentRole:
			label = boldStyle.Render("Agent")
		case errorRole:
			label = errorStyle.Bold(true).Render("Error")
		}
		blocks = append(blocks, label+"\n"+wrap(msg.text, width))
	}
	if m.waiting {
		blocks = append(blocks, boldStyle.Render("Agent")+"\n"+m.spinner.View()+mutedStyle.Render(" Thinking"))
	}
	return strings.Join(blocks, "\n\n")
}

func (m Model) backlogBody(width, height int) string {
	switch {
	case !m.loaded:
		return mutedStyle.Render("Loading the backlog…")
	case m.backlogErr != nil:
		return errorStyle.Bold(true).Render("Couldn't read the backlog") + "\n" +
			wrap(m.backlogErr.Error(), width) + "\n\n" +
			mutedStyle.Render(wrap("Fix or remove that file in backlog/, then press r to reload.", width))
	case len(m.tasks) == 0:
		return "No tasks yet.\n\n" + mutedStyle.Render(wrap(`Ask in Chat, for example "Add a high priority task for CSV export". `+
			"Each task is saved as a JSON file in backlog/, so it can be reviewed and committed like code.", width))
	}

	detail := m.taskDetail(width, max(height/2, 3))
	rows := max(height-2-strings.Count(detail, "\n")-1, 1)
	start := max(m.selected-rows+1, 0)
	end := min(start+rows, len(m.tasks))

	const priorityWidth, statusWidth = 8, 7
	position := ""
	if start > 0 || end < len(m.tasks) {
		position = fmt.Sprintf("%d–%d of %d", start+1, end, len(m.tasks))
	}
	// Size the title column to the titles, so status stays next to them.
	titleWidth := lipgloss.Width("Title") + lipgloss.Width(position) + len(gap)
	for _, t := range m.tasks {
		titleWidth = max(titleWidth, lipgloss.Width(t.Title))
	}
	titleWidth = min(titleWidth, width-2-priorityWidth-statusWidth-2*len(gap))
	header := mutedStyle.Render("  " + cell("Priority", priorityWidth) + gap + cell("Title", titleWidth-lipgloss.Width(position)) + position + gap + "Status")

	lines := []string{header}
	for i := start; i < end; i++ {
		t := m.tasks[i]
		marker, title, prio := "  ", plainStyle.Render(t.Title), priority(t.Priority)
		status := mutedStyle.Render("Pending")
		if t.Status == models.TaskCompleted {
			title, prio = mutedStyle.Render(t.Title), mutedStyle.Render(priorityName(t.Priority))
			status = okStyle.Render("Done")
		}
		if i == m.selected {
			marker, title = selectedStyle.Render("› "), selectedStyle.Render(t.Title)
		}
		lines = append(lines, marker+cell(prio, priorityWidth)+gap+cell(title, titleWidth)+gap+status)
	}
	return strings.Join(lines, "\n") + "\n\n" + detail
}

func (m Model) taskDetail(width, maxLines int) string {
	t := m.tasks[m.selected]
	story := wrap(t.UserStory, width)
	if strings.TrimSpace(t.UserStory) == "" {
		story = mutedStyle.Render("No user story.")
	}
	status := "pending"
	if t.Status == models.TaskCompleted {
		status = "done"
	}
	meta := mutedStyle.Render(fmt.Sprintf("%s priority, %s", strings.ToLower(priorityName(t.Priority)), status))
	lines := strings.Split(boldStyle.Render(wrap(t.Title, width))+"\n"+story+"\n"+meta, "\n")
	if len(lines) > maxLines {
		lines = append(lines[:maxLines-1], mutedStyle.Render("…"))
	}
	return strings.Join(lines, "\n")
}

func priority(p models.Priority) string {
	switch p {
	case models.High:
		return errorStyle.Render(priorityName(p))
	case models.Medium:
		return warnStyle.Render(priorityName(p))
	default:
		return mutedStyle.Render(priorityName(p))
	}
}

func priorityName(p models.Priority) string {
	switch p {
	case models.High:
		return "High"
	case models.Medium:
		return "Medium"
	default:
		return "Low"
	}
}

func (m Model) workflowsBody(width int) string {
	headers := []string{"Workflow", "Runs", "Writes to", "Last run"}
	rows := make([][]string, len(m.cfg.Workflows))
	for i, w := range m.cfg.Workflows {
		rows[i] = []string{w.Title, w.When, w.Output, m.lastRun(w.Name)}
	}

	widths := make([]int, len(headers))
	for c, h := range headers {
		widths[c] = lipgloss.Width(h)
		for _, r := range rows {
			widths[c] = max(widths[c], lipgloss.Width(r[c]))
		}
	}
	columns := []int{0, 1, 2, 3}
	total := len(gap) * (len(widths) - 1)
	for _, w := range widths {
		total += w
	}
	// The output folders are the first thing to give up on a narrow terminal.
	if total > width {
		columns = []int{0, 1, 3}
	}

	render := func(cells []string) string {
		out := make([]string, len(columns))
		for i, c := range columns {
			out[i] = cell(cells[c], widths[c])
		}
		return strings.TrimRight(strings.Join(out, gap), " ")
	}
	lines := []string{mutedStyle.Render(render(headers))}
	for _, r := range rows {
		lines = append(lines, render(r))
	}

	for _, w := range m.cfg.Workflows {
		run := m.runs[w.Name]
		if run.Status == models.WorkflowFailed {
			lines = append(lines, "", errorStyle.Bold(true).Render(w.Title+" failed"), wrap(run.Err, width))
		}
	}

	note := "Set GITHUB_TOKEN and GITHUB_REPO to also post standups and updates as GitHub issues."
	if m.cfg.GitHubRepo != "" {
		note = "Standups and updates are also posted as issues on " + m.cfg.GitHubRepo + "."
	}
	lines = append(lines, "", mutedStyle.Render(wrap(note, width)))
	return strings.Join(lines, "\n")
}

func (m Model) lastRun(name string) string {
	run, ok := m.runs[name]
	if !ok {
		return mutedStyle.Render("Not run yet")
	}
	switch run.Status {
	case models.WorkflowRunning:
		return m.spinner.View() + " " + warnStyle.Render("Running")
	case models.WorkflowFailed:
		return errorStyle.Render("Failed") + " " + mutedStyle.Render(clock(run.LastRun))
	default:
		return okStyle.Render("Done") + " " + mutedStyle.Render(clock(run.LastRun))
	}
}

func clock(t time.Time) string {
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("Jan 2 15:04")
}

// spread puts left and right on one line of the given width, shortening
// right when they don't both fit.
func spread(left, right string, width int) string {
	room := width - lipgloss.Width(left) - len(gap)
	if right == "" || room < 8 {
		return left
	}
	right = ansi.Truncate(right, room, "…")
	return left + strings.Repeat(" ", width-lipgloss.Width(left)-lipgloss.Width(right)) + right
}

// cell truncates or pads s to exactly width columns.
func cell(s string, width int) string {
	s = ansi.Truncate(s, width, "…")
	return s + strings.Repeat(" ", max(width-lipgloss.Width(s), 0))
}

func wrap(s string, width int) string {
	return lipgloss.NewStyle().Width(width).Render(s)
}

// fit pads or cuts s to exactly height lines, so the footer stays put.
func fit(s string, height int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}
