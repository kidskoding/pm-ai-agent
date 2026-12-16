// Package daemon runs the workflows in the background: grooming after each
// new commit, the standup daily and the stakeholder update on Mondays.
package daemon

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kidskoding/pm-ai-agent/pkg/git"
	"github.com/kidskoding/pm-ai-agent/pkg/models"
	"github.com/kidskoding/pm-ai-agent/pkg/scheduler"
)

type Workflow interface {
	Run(ctx context.Context) error
}

type Daemon struct {
	grooming    Workflow
	standup     Workflow
	stakeholder Workflow
	sched       *scheduler.Scheduler
	standupAt   string

	// Events reports each workflow as it starts and finishes. Events are
	// dropped rather than block a workflow when nobody reads them.
	Events chan models.WorkflowRun

	mu      sync.Mutex
	running map[string]bool
}

func New(grooming, standup, stakeholder Workflow) *Daemon {
	d := &Daemon{
		grooming:    grooming,
		standup:     standup,
		stakeholder: stakeholder,
		sched:       scheduler.New(),
		Events:      make(chan models.WorkflowRun, 20),
		running:     map[string]bool{},
	}

	hour, minute := parseTime(os.Getenv("STANDUP_TIME"), 9, 0)
	d.standupAt = fmt.Sprintf("%02d:%02d", hour, minute)
	d.sched.Add(scheduler.Job{
		Name:   "standup",
		Hour:   hour,
		Minute: minute,
		Fn:     func(ctx context.Context) { d.run(ctx, "standup", d.standup) },
	})
	monday := time.Monday
	d.sched.Add(scheduler.Job{
		Name:    "stakeholder",
		Hour:    9,
		Weekday: &monday,
		Fn:      func(ctx context.Context) { d.run(ctx, "stakeholder", d.stakeholder) },
	})
	return d
}

// StandupTime is when the daily standup runs, as HH:MM.
func (d *Daemon) StandupTime() string {
	return d.standupAt
}

// Run starts the scheduler and checks for new commits every minute until
// ctx is cancelled.
func (d *Daemon) Run(ctx context.Context) {
	go d.sched.Run(ctx)

	last, _ := git.LatestHash()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hash, err := git.LatestHash()
			if err != nil || hash == last {
				continue
			}
			last = hash
			go d.run(ctx, "grooming", d.grooming)
		}
	}
}

// run skips a workflow that's still going from an earlier trigger, so two
// grooming passes can't add the same tasks.
func (d *Daemon) run(ctx context.Context, name string, w Workflow) {
	d.mu.Lock()
	if d.running[name] {
		d.mu.Unlock()
		return
	}
	d.running[name] = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.running, name)
		d.mu.Unlock()
	}()

	d.emit(models.WorkflowRun{Name: name, Status: models.WorkflowRunning, LastRun: time.Now()})
	if err := w.Run(ctx); err != nil {
		d.emit(models.WorkflowRun{Name: name, Status: models.WorkflowFailed, LastRun: time.Now(), Err: err.Error()})
		return
	}
	d.emit(models.WorkflowRun{Name: name, Status: models.WorkflowDone, LastRun: time.Now()})
}

func (d *Daemon) emit(run models.WorkflowRun) {
	select {
	case d.Events <- run:
	default:
	}
}

// parseTime reads "HH:MM", falling back to the defaults for anything else.
func parseTime(s string, defaultHour, defaultMinute int) (int, int) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok {
		return defaultHour, defaultMinute
	}
	hour, err1 := strconv.Atoi(h)
	minute, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return defaultHour, defaultMinute
	}
	return hour, minute
}
