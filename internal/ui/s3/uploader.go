package s3

import (
	"context"
	"sync"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"
)

// uploadRefresh is how often the progress of an upload is shown
const uploadRefresh = 100 * time.Millisecond

type uploadPhase int

const (
	uploadNone uploadPhase = iota
	uploadRunning
	uploadDone
	uploadFailed
	uploadCancelled
)

// uploadState is an upload as it is at one time
type uploadState struct {
	input awsapi.UploadInput
	phase uploadPhase
	sent  int64
	total int64
	err   error
}

// uploader runs one upload at a time. It is kept when the page is built again,
// such as for a new theme, so the new page shows the upload that is running.
type uploader struct {
	appCtx *core.AppContext

	mtx    sync.Mutex
	state  uploadState
	cancel context.CancelFunc

	// onChange shows the state. It is only used on the UI goroutine.
	onChange func(state uploadState)
}

// keptUploader is the uploader of the app
func keptUploader(appCtx *core.AppContext) *uploader {
	return core.KeptState(appCtx, "s3.uploader", func() *uploader {
		var inst = &uploader{appCtx: appCtx, onChange: func(uploadState) {}}
		// An upload does not go on to an account that is no longer shown
		appCtx.OnApiClientsReset(inst.Cancel)
		return inst
	})
}

// SetOnChangeFunc sets what is called on the UI goroutine as an upload goes on,
// and once when it ends
func (inst *uploader) SetOnChangeFunc(onChange func(state uploadState)) {
	inst.onChange = onChange
}

func (inst *uploader) State() uploadState {
	inst.mtx.Lock()
	defer inst.mtx.Unlock()
	return inst.state
}

// Cancel stops the upload that is running, if there is one
func (inst *uploader) Cancel() {
	inst.mtx.Lock()
	defer inst.mtx.Unlock()
	if inst.cancel != nil {
		inst.cancel()
	}
}

func (inst *uploader) setProgress(sent int64, total int64) {
	inst.mtx.Lock()
	defer inst.mtx.Unlock()
	// Parts are sent side by side, so they can be reported out of order
	inst.state.sent = max(inst.state.sent, sent)
	inst.state.total = total
}

// finish is the state of the upload that ended with the error
func (inst *uploader) finish(err error, cancelled bool) uploadState {
	inst.mtx.Lock()
	defer inst.mtx.Unlock()
	inst.cancel = nil
	inst.state.err = err
	switch {
	case err == nil:
		inst.state.phase = uploadDone
	case cancelled:
		inst.state.phase = uploadCancelled
	default:
		inst.state.phase = uploadFailed
	}
	return inst.state
}

// Start uploads in the background, and returns false if an upload is running
func (inst *uploader) Start(api awsapi.S3BucketsApi, input awsapi.UploadInput) bool {
	inst.mtx.Lock()
	defer inst.mtx.Unlock()
	if inst.state.phase == uploadRunning {
		return false
	}

	// An upload can take longer than the timeout of the data loader
	var ctx, cancel = context.WithCancel(inst.appCtx.Ctx)
	inst.cancel = cancel
	inst.state = uploadState{input: input, phase: uploadRunning}
	input.OnProgress = inst.setProgress

	var ended = make(chan error, 1)
	inst.appCtx.Tasks.Go(func() {
		ended <- api.UploadFile(ctx, input)
	})
	go inst.watch(ctx, cancel, ended)
	return true
}

// watch shows the upload until it ends. Only this goroutine ends it, so the
// end is shown once and nothing is shown after it.
func (inst *uploader) watch(ctx context.Context, cancel context.CancelFunc, ended <-chan error) {
	defer cancel()
	var ticker = time.NewTicker(uploadRefresh)
	defer ticker.Stop()

	var show = func(state uploadState) {
		// Nothing runs what is queued once the app has stopped
		if inst.appCtx.Ctx.Err() == nil {
			inst.appCtx.App.QueueUpdateDraw(func() { inst.onChange(state) })
		}
	}
	for {
		select {
		case err := <-ended:
			show(inst.finish(err, ctx.Err() != nil))
			return
		case <-ticker.C:
			show(inst.State())
		}
	}
}
