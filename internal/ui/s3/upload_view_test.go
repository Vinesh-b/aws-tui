package s3

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"
	"aws-tui/internal/ui/s3/s3fake"
	"aws-tui/internal/ui/uitest"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/gdamore/tcell/v2"
)

// uploadPage is the page of the buckets with the folder reports/ of the bucket
// orders listed, and a file to upload
type uploadPage struct {
	t      *testing.T
	api    *s3fake.Api
	ctx    *core.ServiceContext[awsapi.S3BucketsApi]
	view   *S3BucketsDetailsView
	screen tcell.SimulationScreen
	dir    string
	file   string
}

func newUploadPage(t *testing.T, options ...s3fake.Option) *uploadPage {
	t.Helper()
	var page = &uploadPage{t: t, api: s3fake.New(options...), dir: t.TempDir()}
	page.file = filepath.Join(page.dir, "sales.csv")
	if err := os.WriteFile(page.file, []byte("a,b"), 0o600); err != nil {
		t.Fatal(err)
	}
	page.ctx = uitest.NewServiceContextWith[awsapi.S3BucketsApi](page.api)
	page.view = page.build()
	page.screen = uitest.ShowPage(t, page.ctx.App, page.view)
	page.onUI(func() {
		page.view.objectsTable.SetSelectedBucket("orders")
		page.view.objectsTable.selectedDir = "reports/"
		page.view.uploadView.SetDestination("orders", "reports/")
		page.ctx.App.SetFocus(page.view.objectsTable)
	})
	return page
}

func (p *uploadPage) build() *S3BucketsDetailsView {
	var view = NewS3bucketsDetailsView(
		NewBucketListTable(p.ctx),
		NewBucketObjectsTable(p.ctx),
		NewS3ObjectDetailsTable(p.ctx),
		NewObjectPreviewView(p.ctx),
		NewUploadView(p.ctx),
		p.ctx,
	)
	view.InitInputCapture()
	return view
}

func (p *uploadPage) onUI(fn func()) {
	p.t.Helper()
	uitest.OnUI(p.t, p.ctx.App, fn)
}

// upload opens the form with its key, and uploads the file
func (p *uploadPage) upload() {
	p.t.Helper()
	uitest.PressRune(p.t, p.ctx.App, core.APP_KEY_BINDINGS.Upload)
	p.onUI(func() {
		p.view.uploadView.fileInput.SetText(p.file)
		p.view.uploadView.Upload()
	})
}

func (p *uploadPage) awaitResult(want string) {
	p.t.Helper()
	uitest.Eventually(p.t, p.ctx.App, func() bool {
		return strings.Contains(p.view.uploadView.resultOutput.GetText(), want)
	}, "the result says "+want)
}

func TestUploadView__TheKeyOpensTheFormAndUploadsToTheFolderShown(t *testing.T) {
	var page = newUploadPage(t)

	page.upload()

	page.awaitResult("Uploaded " + page.file)
	var uploads = page.api.Uploads()
	if len(uploads) != 1 {
		t.Fatalf("uploads = %d, want 1", len(uploads))
	}
	var got = uploads[0]
	if got.Bucket != "orders" || got.Key != "reports/sales.csv" || got.FileName != page.file || got.Overwrite {
		t.Errorf("upload = %+v", got)
	}
	if !strings.HasPrefix(got.ContentType, "text/csv") {
		t.Errorf("content type = %q, want text/csv", got.ContentType)
	}
	uitest.Eventually(t, page.ctx.App, func() bool {
		return slices.Equal(page.api.Listed(), []string{"orders/reports/"})
	}, "the folder is listed again")
}

func TestUploadView__TheListIsLeftAsItIsInAnotherFolder(t *testing.T) {
	var page = newUploadPage(t, s3fake.WithHeldUploads())
	page.upload()
	page.awaitResult("50%")

	page.onUI(func() { page.view.objectsTable.selectedDir = "images/" })
	page.api.ReleaseUploads()

	page.awaitResult("Uploaded")
	if got := page.api.Listed(); len(got) != 0 {
		t.Errorf("listed %v, want nothing", got)
	}
}

func TestUploadView__TheKeyFollowsTheFileUntilItIsEdited(t *testing.T) {
	var page = newUploadPage(t)
	var view = page.view.uploadView
	var keys []string
	page.onUI(func() {
		var add = func() { keys = append(keys, view.keyInput.GetText()) }
		view.fileInput.SetText("/tmp/a.txt")
		add()
		view.fileInput.SetText("/tmp/b.txt")
		add()
		view.keyInput.SetText("reports/mine.txt")
		view.fileInput.SetText("/tmp/c.txt")
		add()
		view.SetDestination("orders", "images/")
		add()
	})

	var want = []string{"reports/a.txt", "reports/b.txt", "reports/mine.txt", "images/c.txt"}
	if !slices.Equal(keys, want) {
		t.Errorf("keys = %v, want %v", keys, want)
	}
}

func TestUploadView__OpeningAFolderChangesTheDestination(t *testing.T) {
	var page = newUploadPage(t, s3fake.WithDirs([]types.CommonPrefix{newDir("reports/2026/")}))
	page.onUI(func() { page.view.objectsTable.RefreshObjects(true) })
	uitest.AwaitScreenText(t, page.ctx.App, page.screen, "2026/")

	page.onUI(func() {
		page.view.objectsTable.Select(2, 0)
		uitest.PressEnter(page.view.objectsTable)
	})

	var got string
	page.onUI(func() { got = page.view.uploadView.destination.GetText(true) })
	if got != "s3://orders/reports/2026/" {
		t.Errorf("destination = %q", got)
	}
}

func TestUploadView__CancelStopsTheUpload(t *testing.T) {
	var page = newUploadPage(t, s3fake.WithHeldUploads())
	page.upload()
	page.awaitResult("50%")

	page.onUI(page.view.uploadView.uploader.Cancel)

	page.awaitResult("Cancelled the upload")
	if got := page.api.Listed(); len(got) != 0 {
		t.Errorf("listed %v after a cancelled upload, want nothing", got)
	}
}

func TestUploadView__OneUploadRunsAtATime(t *testing.T) {
	var page = newUploadPage(t, s3fake.WithHeldUploads())
	page.upload()
	page.awaitResult("50%")

	page.onUI(page.view.uploadView.Upload)

	uitest.AwaitScreenText(t, page.ctx.App, page.screen, "already being uploaded")
	if got := len(page.api.Uploads()); got != 1 {
		t.Errorf("uploads = %d, want 1", got)
	}
}

func TestUploadView__AnObjectIsOnlyReplacedOnceConfirmed(t *testing.T) {
	var existing = s3fake.WithExisting(awsapi.ObjectExistsError{
		Bucket: "orders", Key: "reports/sales.csv", Size: 2048,
		LastModified: time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC),
	})

	t.Run("cancelled", func(t *testing.T) {
		var page = newUploadPage(t, existing)
		page.upload()
		uitest.AwaitScreenText(t, page.ctx.App, page.screen, "2.0 KB")

		// The focus starts on cancel
		uitest.PressKey(t, page.ctx.App, tcell.KeyEnter)

		page.awaitResult("already exists")
		if got := len(page.api.Uploads()); got != 1 {
			t.Errorf("uploads = %d, want only the one that was refused", got)
		}
	})
	t.Run("confirmed", func(t *testing.T) {
		var page = newUploadPage(t, existing)
		page.upload()
		uitest.AwaitScreenText(t, page.ctx.App, page.screen, "2.0 KB")

		uitest.PressKey(t, page.ctx.App, core.APP_KEY_BINDINGS.ViewFocusRight)
		uitest.PressKey(t, page.ctx.App, tcell.KeyEnter)

		page.awaitResult("Uploaded")
		var uploads = page.api.Uploads()
		if len(uploads) != 2 || !uploads[1].Overwrite || uploads[1].Key != "reports/sales.csv" {
			t.Errorf("uploads = %+v, want a second that overwrites", uploads)
		}
	})
}

func TestUploadView__AFailureIsShownInTheForm(t *testing.T) {
	var page = newUploadPage(t, s3fake.WithUploadErr(errors.New("access denied")))

	page.upload()

	page.awaitResult("access denied")
}

func TestUploadView__RefusesAFormThatIsNotFilledIn(t *testing.T) {
	var page = newUploadPage(t)
	var view = page.view.uploadView
	var callback, received = uitest.CaptureErrors()
	view.ErrorMessageCallback = callback

	for name, tt := range map[string]struct {
		setup func()
		want  string
	}{
		"no bucket": {func() { view.SetDestination("", "") }, "No bucket"},
		"no file":   {func() { view.fileInput.SetText("") }, "path of the file"},
		"no name":   {func() { view.keyInput.SetText("reports/") }, "key of the object"},
	} {
		page.onUI(func() {
			view.SetDestination("orders", "reports/")
			view.fileInput.SetText(page.file)
			tt.setup()
			view.Upload()
		})
		if got := uitest.AwaitError(t, received); !strings.Contains(got, tt.want) {
			t.Errorf("%s: error = %q, want %q", name, got, tt.want)
		}
	}
	if got := len(page.api.Uploads()); got != 0 {
		t.Errorf("uploads = %d, want none", got)
	}
}

// The page is built again for a new theme
func TestUploadView__ANewPageShowsTheUploadThatIsRunning(t *testing.T) {
	var page = newUploadPage(t, s3fake.WithHeldUploads())
	page.upload()
	page.awaitResult("50%")

	page.onUI(func() { page.view = page.build() })
	page.awaitResult("Uploading " + page.file)
	page.api.ReleaseUploads()

	page.awaitResult("Uploaded " + page.file)
}

func TestUploadView__SwitchingTheAccountCancelsTheUpload(t *testing.T) {
	var page = newUploadPage(t, s3fake.WithHeldUploads())
	page.upload()
	page.awaitResult("50%")

	page.onUI(func() { page.ctx.ResetApiClients(aws.Config{Region: "eu-west-1"}, "other") })

	page.awaitResult("Cancelled the upload")
}

func TestUploadView__TabCompletesThePathAndStaysInTheForm(t *testing.T) {
	var page = newUploadPage(t)
	if err := os.MkdirAll(filepath.Join(page.dir, "exports[red]"), 0o700); err != nil {
		t.Fatal(err)
	}
	var inner = filepath.Join(page.dir, "exports[red]", "march.csv")
	if err := os.WriteFile(inner, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	uitest.PressRune(t, page.ctx.App, core.APP_KEY_BINDINGS.Upload)
	page.onUI(func() { page.view.uploadView.fileInput.SetText(page.dir + string(filepath.Separator)) })

	uitest.PressRune(t, page.ctx.App, 'e')
	uitest.PressKey(t, page.ctx.App, tcell.KeyTab)
	// The directory is listed, so the next one takes the file in it
	uitest.PressKey(t, page.ctx.App, tcell.KeyTab)

	var text, key, tab string
	page.onUI(func() {
		text = page.view.uploadView.fileInput.GetText()
		key = page.view.uploadView.keyInput.GetText()
		tab, _ = page.view.tabView.GetCurrentTab()
	})
	if text != inner || key != "reports/march.csv" || tab != S3TabNameUpload {
		t.Errorf("file = %q, key = %q, tab = %q", text, key, tab)
	}

	uitest.PressKey(t, page.ctx.App, tcell.KeyBacktab)
	page.onUI(func() { tab, _ = page.view.tabView.GetCurrentTab() })
	if tab != S3TabNamePreview {
		t.Errorf("tab = %q after Shift+Tab, want %q", tab, S3TabNamePreview)
	}
}
