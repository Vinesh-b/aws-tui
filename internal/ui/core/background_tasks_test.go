package core

import (
	"testing"
	"time"
)

func TestBackgroundTasks__WaitEndsWithTheTasksOrAtTheTimeout(t *testing.T) {
	var tasks BackgroundTasks
	if !tasks.Wait(time.Minute) {
		t.Error("waiting for no tasks timed out")
	}

	var release = make(chan struct{})
	tasks.Go(func() { <-release })
	if tasks.Wait(time.Millisecond) {
		t.Error("waiting ended before the task did")
	}

	close(release)
	if !tasks.Wait(time.Minute) {
		t.Error("waiting did not end with the task")
	}
}

func TestKeptState__IsBuiltOnceForEachName(t *testing.T) {
	var appCtx = &AppContext{}
	var builds = 0
	var build = func() *int { builds++; return new(int) }

	var first = KeptState(appCtx, "a", build)
	if KeptState(appCtx, "a", build) != first || builds != 1 {
		t.Errorf("built %d times, want the first to be kept", builds)
	}
	if KeptState(appCtx, "b", build) == first {
		t.Error("two names share their state")
	}
}
