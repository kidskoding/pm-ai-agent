package daemon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kidskoding/pm-ai-agent/pkg/models"
)

func TestParseTime(t *testing.T) {
	cases := []struct {
		in           string
		hour, minute int
	}{
		{"", 9, 0},
		{"10:30", 10, 30},
		{" 07:05 ", 7, 5},
		{"23:59", 23, 59},
		{"24:00", 9, 0},
		{"10:60", 9, 0},
		{"-1:00", 9, 0},
		{"noon", 9, 0},
		{"10", 9, 0},
	}
	for _, c := range cases {
		h, m := parseTime(c.in, 9, 0)
		if h != c.hour || m != c.minute {
			t.Errorf("parseTime(%q) = %d:%d, want %d:%d", c.in, h, m, c.hour, c.minute)
		}
	}
}

type workflowFunc func(context.Context) error

func (f workflowFunc) Run(ctx context.Context) error { return f(ctx) }

func nextEvent(t *testing.T, d *Daemon) models.WorkflowRun {
	t.Helper()
	select {
	case run := <-d.Events:
		return run
	case <-time.After(time.Second):
		t.Fatal("no event")
		return models.WorkflowRun{}
	}
}

func TestRunReportsOutcome(t *testing.T) {
	d := New(nil, nil, nil)
	ctx := context.Background()

	d.run(ctx, "standup", workflowFunc(func(context.Context) error { return nil }))
	if run := nextEvent(t, d); run.Status != models.WorkflowRunning {
		t.Fatalf("first event %+v", run)
	}
	if run := nextEvent(t, d); run.Status != models.WorkflowDone {
		t.Fatalf("second event %+v", run)
	}

	d.run(ctx, "standup", workflowFunc(func(context.Context) error { return errors.New("no network") }))
	nextEvent(t, d)
	if run := nextEvent(t, d); run.Status != models.WorkflowFailed || run.Err != "no network" {
		t.Fatalf("failure event %+v", run)
	}
}

func TestRunSkipsOverlappingRuns(t *testing.T) {
	d := New(nil, nil, nil)
	ctx := context.Background()
	release := make(chan struct{})
	calls := 0
	slow := workflowFunc(func(context.Context) error {
		calls++
		<-release
		return nil
	})

	done := make(chan struct{})
	go func() {
		d.run(ctx, "grooming", slow)
		close(done)
	}()
	nextEvent(t, d)

	d.run(ctx, "grooming", slow)
	close(release)
	<-done
	if calls != 1 {
		t.Fatalf("workflow ran %d times, want 1", calls)
	}
}
