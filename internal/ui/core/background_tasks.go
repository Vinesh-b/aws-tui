package core

import (
	"sync"
	"time"
)

// BackgroundTasks are what the app waits for when it exits, such as an upload
// that removes the parts it had sent. They end once the context of the app is
// cancelled.
type BackgroundTasks struct {
	running sync.WaitGroup
}

// Go runs the task in the background. The task must not wait on the UI
// goroutine, which has ended when the app waits for the task.
func (inst *BackgroundTasks) Go(task func()) {
	inst.running.Go(task)
}

// Wait waits for the tasks that are running, but not longer than the timeout.
// It returns whether they have all ended.
func (inst *BackgroundTasks) Wait(timeout time.Duration) bool {
	var ended = make(chan struct{})
	go func() {
		defer close(ended)
		inst.running.Wait()
	}()

	var timer = time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ended:
		return true
	case <-timer.C:
		return false
	}
}

// KeptState is the state with the name, which is built the first time it is
// asked for. Pages are built again when the theme, the keys or the api clients
// change, and state that is kept lasts through that. It is only called on the
// UI goroutine, or before the app runs.
func KeptState[T any](appCtx *AppContext, name string, build func() T) T {
	if state, ok := appCtx.keptState[name].(T); ok {
		return state
	}
	var state = build()
	if appCtx.keptState == nil {
		appCtx.keptState = map[string]any{}
	}
	appCtx.keptState[name] = state
	return state
}
