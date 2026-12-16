package s3

import (
	"errors"
	"fmt"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/rivo/tview"
)

const defaultContentType = "application/octet-stream"

// UploadView is the form to upload a local file to the folder shown in the
// objects table
type UploadView struct {
	*core.ServicePageView
	ErrorMessageCallback func(text string, a ...any)
	// ConfirmCallback asks before the action is done
	ConfirmCallback func(title string, message string, confirmLabel string, action func())

	bucket string
	dir    string
	// proposedKey and proposedType are what was last filled in. An input that
	// holds something else was edited, and is left as it is.
	proposedKey  string
	proposedType string

	destination  *tview.TextView
	fileInput    *core.PathInput
	keyInput     *core.InputField
	typeInput    *core.InputField
	uploadButton *tview.Button
	cancelButton *tview.Button
	resultOutput *core.SearchableTextView

	uploader   *uploader
	onUploaded func(bucket string, key string)
	serviceCtx *core.ServiceContext[awsapi.S3BucketsApi]
}

func NewUploadView(serviceCtx *core.ServiceContext[awsapi.S3BucketsApi]) *UploadView {
	var view = &UploadView{
		ServicePageView:      core.NewServicePageView(serviceCtx.AppContext),
		ErrorMessageCallback: func(text string, a ...any) {},
		ConfirmCallback:      func(title string, message string, confirmLabel string, action func()) {},
		destination:          tview.NewTextView().SetLabel("To   "),
		fileInput:            core.NewPathInput(serviceCtx.AppContext),
		keyInput:             core.NewInputField(serviceCtx.Theme),
		typeInput:            core.NewInputField(serviceCtx.Theme),
		uploadButton:         tview.NewButton("Upload"),
		cancelButton:         tview.NewButton("Cancel"),
		resultOutput:         core.NewSearchableTextView("Result", serviceCtx.AppContext),
		uploader:             keptUploader(serviceCtx.AppContext),
		onUploaded:           func(string, string) {},
		serviceCtx:           serviceCtx,
	}

	view.fileInput.SetLabel("File ").SetPlaceholder("Path of a local file, Tab completes it")
	view.keyInput.SetLabel("Key  ")
	view.typeInput.SetLabel("Type ")
	view.resultOutput.ErrorMessageCallback = func(text string, a ...any) { view.ErrorMessageCallback(text, a...) }

	var inputs = tview.NewFlex().
		SetDirection(tview.FlexRow).
		AddItem(view.destination, 1, 0, false).
		AddItem(view.fileInput, 1, 0, true).
		AddItem(view.keyInput, 1, 0, false).
		AddItem(view.typeInput, 1, 0, false)
	inputs.SetBorder(true).SetTitle("Upload a File").SetTitleAlign(tview.AlignLeft)

	var buttons = tview.NewFlex().
		SetDirection(tview.FlexColumn).
		AddItem(view.uploadButton, 0, 1, false).
		AddItem(view.cancelButton, 0, 1, false)
	buttons.SetBorder(true)

	view.MainPage.
		SetDirection(tview.FlexRow).
		AddItem(inputs, 6, 0, true).
		AddItem(buttons, 3, 0, false).
		AddItem(view.resultOutput, 0, 1, false)

	view.InitViewNavigation([][]core.View{
		{view.fileInput},
		{view.keyInput},
		{view.typeInput},
		{view.uploadButton, view.cancelButton},
		{view.resultOutput},
	})
	view.SetFocusedRow(0)

	view.fileInput.SetChangedFunc(func(string) { view.propose() })
	view.uploadButton.SetSelectedFunc(view.Upload)
	view.cancelButton.SetSelectedFunc(view.uploader.Cancel)
	view.uploader.SetOnChangeFunc(view.showChange)

	view.SetDestination("", "")
	// The page can be built again while an upload is running
	view.showState(view.uploader.State())

	return view
}

// SetDestination sets the folder to upload to, which is empty for the root of
// the bucket. A key typed for another folder is not kept.
func (inst *UploadView) SetDestination(bucket string, dir string) {
	inst.bucket, inst.dir = bucket, dir
	if bucket == "" {
		inst.destination.SetText("No bucket selected")
	} else {
		inst.destination.SetText(fmt.Sprintf("s3://%s/%s", bucket, dir))
	}
	inst.proposedKey = ""
	inst.keyInput.SetText("")
	inst.propose()
}

// SetOnUploaded sets what is called on the UI goroutine after a file was
// uploaded
func (inst *UploadView) SetOnUploaded(handler func(bucket string, key string)) {
	inst.onUploaded = handler
}

// Open puts the cursor in the input of the file, which starts in the directory
// files are saved to
func (inst *UploadView) Open() {
	if inst.fileInput.GetText() == "" && inst.serviceCtx.DownloadDir != "" {
		inst.fileInput.SetText(
			strings.TrimSuffix(inst.serviceCtx.DownloadDir, string(filepath.Separator)) + string(filepath.Separator),
		)
	}
	inst.SetFocusedRow(0)
	inst.serviceCtx.App.SetFocus(inst.fileInput)
}

// propose fills in the key and the type that go with the file, unless they were
// edited
func (inst *UploadView) propose() {
	var key = inst.dir
	var contentType = ""
	var path = strings.TrimSpace(inst.fileInput.GetText())
	if path != "" && !strings.HasSuffix(path, string(filepath.Separator)) {
		key += filepath.Base(path)
		contentType = mime.TypeByExtension(filepath.Ext(path))
		if contentType == "" {
			contentType = defaultContentType
		}
	}

	if current := inst.keyInput.GetText(); current == "" || current == inst.proposedKey {
		inst.keyInput.SetText(key)
	}
	if current := inst.typeInput.GetText(); current == "" || current == inst.proposedType {
		inst.typeInput.SetText(contentType)
	}
	inst.proposedKey, inst.proposedType = key, contentType
}

// Upload sends the file to the key in the form. It asks first if that would
// replace an object.
func (inst *UploadView) Upload() {
	if inst.bucket == "" {
		inst.ErrorMessageCallback("No bucket selected")
		return
	}
	if strings.TrimSpace(inst.fileInput.GetText()) == "" {
		inst.ErrorMessageCallback("Enter the path of the file to upload")
		return
	}
	var fileName, err = core.ResolvePath(inst.fileInput.GetText())
	if err != nil {
		inst.ErrorMessageCallback("%s", err.Error())
		return
	}
	var key = inst.keyInput.GetText()
	if key == "" || strings.HasSuffix(key, "/") {
		inst.ErrorMessageCallback("Enter the key of the object, with a name after the folder")
		return
	}

	inst.start(awsapi.UploadInput{
		Bucket: inst.bucket, Key: key, FileName: fileName,
		ContentType: strings.TrimSpace(inst.typeInput.GetText()),
	})
}

func (inst *UploadView) start(input awsapi.UploadInput) {
	if !inst.uploader.Start(inst.serviceCtx.Api, input) {
		inst.ErrorMessageCallback("A file is already being uploaded")
		return
	}
	inst.showState(inst.uploader.State())
}

// showChange shows how the upload goes on. The result is shown in the form and
// not over the page, as that would take the focus from what is being done by
// the time a long upload ends.
func (inst *UploadView) showChange(state uploadState) {
	inst.showState(state)

	var exists *awsapi.ObjectExistsError
	switch {
	case state.phase == uploadDone:
		inst.onUploaded(state.input.Bucket, state.input.Key)
	case errors.As(state.err, &exists) && inst.MainPage.HasFocus():
		inst.ConfirmCallback("Replace Object", replaceMessage(exists), "Replace", func() {
			var input = state.input
			input.Overwrite = true
			inst.start(input)
		})
	}
}

func replaceMessage(exists *awsapi.ObjectExistsError) string {
	var message = fmt.Sprintf("Replace s3://%s/%s?", exists.Bucket, exists.Key)
	if exists.LastModified.IsZero() {
		return message
	}
	return fmt.Sprintf("%s It is %s and was modified %s.",
		message, formatBytes(exists.Size), exists.LastModified.Format(time.DateTime))
}

func (inst *UploadView) showState(state uploadState) {
	var from = fmt.Sprintf("%s\nto s3://%s/%s", state.input.FileName, state.input.Bucket, state.input.Key)
	var exists *awsapi.ObjectExistsError
	var text string
	switch {
	case state.phase == uploadNone:
		return
	case state.phase == uploadRunning:
		text = "Uploading " + from + "\n\n" + progressText(state.sent, state.total)
	case state.phase == uploadDone:
		text = "Uploaded " + from
	case state.phase == uploadCancelled:
		text = "Cancelled the upload of " + from
	case errors.As(state.err, &exists):
		text = "Not uploaded, as the object already exists: " + from
	default:
		text = "Failed to upload " + from + "\n\n" + state.err.Error()
	}
	inst.resultOutput.SetText(text, false)
}

// progressText is a bar of what is sent. Small files are sent at once, so there
// is nothing to show until they are.
func progressText(sent int64, total int64) string {
	const width = 20
	if total <= 0 || sent <= 0 {
		return "Sending..."
	}
	var filled = int(min(sent, total) * width / total)
	return fmt.Sprintf("%s%s %d%%  %s of %s",
		strings.Repeat("█", filled), strings.Repeat("░", width-filled),
		min(sent, total)*100/total, formatBytes(sent), formatBytes(total))
}

func formatBytes(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	var value = float64(size) / unit
	for _, name := range []string{"KB", "MB", "GB"} {
		if value < unit {
			return fmt.Sprintf("%.1f %s", value, name)
		}
		value /= unit
	}
	return fmt.Sprintf("%.1f TB", value)
}
