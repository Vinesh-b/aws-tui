package s3

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"aws-tui/internal/awsapi"
	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/gdamore/tcell/v2"
)

type BucketObjectsTable struct {
	*core.SelectableTable[types.Object]
	ErrorMessageCallback func(text string, a ...any)
	InfoMessageCallback  func(text string, a ...any)
	// ConfirmCallback asks before the action is done
	ConfirmCallback func(title string, message string, confirmLabel string, action func())

	downloadDir     string
	onUpload        func()
	onFolderChanged func(bucket string, dir string)
	selectedObject  types.Object
	selectedBucket  string
	// listedBucket is the bucket of the objects in data. It is not the selected
	// one while that is loading, or if it failed to load.
	listedBucket string
	selectedDir  string
	data         []types.Object
	dirs         []types.CommonPrefix
	serviceCtx   *core.ServiceContext[awsapi.S3BucketsApi]
}

func NewBucketObjectsTable(
	serviceViewCtx *core.ServiceContext[awsapi.S3BucketsApi],
) *BucketObjectsTable {
	var view = &BucketObjectsTable{
		SelectableTable: core.NewSelectableTable[types.Object](
			"Objects",
			core.TableRow{
				"Key",
				"Size",
				"LastModified",
			},
			serviceViewCtx.AppContext,
		).SetFilterColumns(0).SetPinnedFunc(isParentDirRow),
		ErrorMessageCallback: func(text string, a ...any) {},
		InfoMessageCallback:  func(text string, a ...any) {},
		ConfirmCallback:      func(title string, message string, confirmLabel string, action func()) {},
		downloadDir:          ".",
		onUpload:             func() {},
		onFolderChanged:      func(string, string) {},
		selectedObject:       types.Object{},
		selectedBucket:       "",
		selectedDir:          "",
		data:                 nil,
		dirs:                 nil,
		serviceCtx:           serviceViewCtx,
	}

	view.HelpView.View.AddRune(core.APP_KEY_BINDINGS.Download, "Download the selected object to the current directory")
	view.HelpView.View.AddRune(core.APP_KEY_BINDINGS.Upload, "Upload a file to the folder shown")
	view.HelpView.View.AddItem(core.FormatSequenceOr(
		core.APP_KEY_BINDINGS.RemoveItemSequence, core.FormatRune(core.APP_KEY_BINDINGS.RemoveItem),
	), "Delete the selected object", nil)
	view.populateS3ObjectsTable(nil, nil)
	view.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey { return event })
	view.SetSelectionChangedFunc(func(row, column int) {})
	view.SetSelectedFunc(func(row, column int) {})

	return view
}

// parentDirRow is the text of the row that goes up a directory
const parentDirRow = "../"

// isParentDirRow is true for the row that goes up a directory, which is kept at
// the top whatever the filter and the sort are
func isParentDirRow(row core.TableRow, _ types.Object) bool {
	return row[0] == parentDirRow
}

func (inst *BucketObjectsTable) populateS3ObjectsTable(
	data []types.Object, dirs []types.CommonPrefix,
) {
	var cleanedPrefix = filepath.Clean(inst.selectedDir)
	var parentDir = filepath.Dir(cleanedPrefix) + "/"
	if parentDir == "./" {
		parentDir = ""
	}

	var tableData = []core.TableRow{
		{parentDirRow, "-", "-"},
	}
	var privateData = []types.Object{
		{Key: aws.String(parentDir)},
	}

	for _, row := range dirs {
		tableData = append(tableData, core.TableRow{
			filepath.Base(aws.ToString(row.Prefix)) + "/", "-", "-",
		})
		privateData = append(privateData, types.Object{Key: row.Prefix})
	}

	for _, row := range data {
		tableData = append(tableData, core.TableRow{
			filepath.Base(aws.ToString(row.Key)),
			fmt.Sprintf("%.1f KB", float64(aws.ToInt64(row.Size))/1024.0),
			aws.ToTime(row.LastModified).Format(time.DateTime),
		})
	}
	privateData = append(privateData, data...)

	inst.SetTitleExtra(cleanedPrefix)
	inst.SetData(tableData, privateData, 0)
	inst.GetTable().ScrollToBeginning()
}

func (inst *BucketObjectsTable) RefreshObjects(force bool) {
	var dataLoader = core.NewUiDataLoader(inst.serviceCtx.AppContext, 10)
	var bucket, dir = inst.selectedBucket, inst.selectedDir
	var objects []types.Object
	var commonPrefixes []types.CommonPrefix
	var loadFailed = false

	dataLoader.AsyncLoadData(func(ctx context.Context) {
		var err error
		objects, commonPrefixes, err = inst.serviceCtx.Api.ListObjects(
			ctx, bucket, dir, force,
		)

		if err != nil {
			loadFailed = true
			inst.ErrorMessageCallback("%s", err.Error())
			return
		}

		// the current dir is retured in the objects list and we don't want that
		for idx, val := range objects {
			if aws.ToString(val.Key) == dir {
				objects = slices.Delete(objects, idx, idx+1)
				break
			}
		}
	})

	dataLoader.AsyncUpdateView(inst.Box, func() {
		if !loadFailed {
			inst.listedBucket = bucket
			if !force {
				inst.dirs = append(inst.dirs, commonPrefixes...)
				inst.data = append(inst.data, objects...)
			} else {
				inst.dirs = commonPrefixes
				inst.data = objects
			}
		}
		inst.populateS3ObjectsTable(inst.data, inst.dirs)
	})
}

func (inst *BucketObjectsTable) SetSelectedFunc(handler func(row, column int)) {
	inst.SelectableTable.SetSelectedFunc(func(row, column int) {
		var prefix = aws.ToString(inst.selectedObject.Key)
		var isDir = prefix == "" || prefix[len(prefix)-1] == '/'

		if isDir {
			// Load and show files in currently selected directory.
			inst.selectedDir = prefix
			inst.onFolderChanged(inst.selectedBucket, prefix)
			inst.ClearFilter()
			inst.RefreshObjects(true)
		}

		handler(row, column)
	})
}

func (inst *BucketObjectsTable) SetSelectionChangedFunc(handler func(row int, column int)) {
	inst.SelectableTable.SetSelectionChangedFunc(func(row, column int) {
		inst.selectedObject = inst.GetPrivateData(row, 0)
		handler(row, column)
	})
}

func (inst *BucketObjectsTable) SetInputCapture(capture func(event *tcell.EventKey) *tcell.EventKey) {
	inst.SetLoadMoreFunc(func() { inst.RefreshObjects(false) })
	inst.SelectableTable.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Rune() {
		case core.APP_KEY_BINDINGS.Reset:
			inst.RefreshObjects(true)
			return nil
		case core.APP_KEY_BINDINGS.Download:
			inst.DownloadSelected()
			return nil
		case core.APP_KEY_BINDINGS.Upload:
			inst.onUpload()
			return nil
		case core.APP_KEY_BINDINGS.RemoveItem:
			inst.DeleteSelected()
			return nil
		}
		return capture(event)
	})
}

func (inst *BucketObjectsTable) SetSelectedBucket(name string) {
	inst.selectedBucket = name
	inst.selectedDir = ""
	inst.selectedObject = types.Object{}
	inst.ClearFilter()
	inst.onFolderChanged(name, "")
}

// SetOnUpload sets what the key to upload a file does
func (inst *BucketObjectsTable) SetOnUpload(handler func()) {
	inst.onUpload = handler
}

// SetOnFolderChanged sets what is called when another bucket or folder is
// listed
func (inst *BucketObjectsTable) SetOnFolderChanged(handler func(bucket string, dir string)) {
	inst.onFolderChanged = handler
}

// RefreshFolderOf lists the objects again if the object is in the folder shown,
// or in a folder under it, which can be new
func (inst *BucketObjectsTable) RefreshFolderOf(bucket string, key string) {
	if bucket == inst.selectedBucket && strings.HasPrefix(key, inst.selectedDir) {
		inst.RefreshObjects(true)
	}
}

// GetSelectedBucket is the bucket the listed objects belong to. It does not
// follow the cursor of the bucket list.
func (inst *BucketObjectsTable) GetSelectedBucket() string {
	return inst.selectedBucket
}

func (inst *BucketObjectsTable) GetSelectedPrefix() string {
	return aws.ToString(inst.selectedObject.Key)
}

// DownloadSelected saves the selected object into the download directory under
// its own name. It never replaces a file that is already there.
func (inst *BucketObjectsTable) DownloadSelected() {
	var key = inst.GetSelectedPrefix()
	if key == "" || strings.HasSuffix(key, "/") {
		inst.ErrorMessageCallback("Select an object to download")
		return
	}

	var bucket = inst.selectedBucket
	var target = filepath.Join(inst.downloadDir, filepath.Base(key))
	if _, err := os.Stat(target); err == nil {
		inst.ErrorMessageCallback("%s already exists", target)
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		inst.ErrorMessageCallback("%s", err.Error())
		return
	}

	inst.InfoMessageCallback("Downloading %s to %s", key, target)
	// a download can take longer than the timeout of the data loader
	go func() {
		if err := inst.serviceCtx.Api.DownloadFile(inst.serviceCtx.Ctx, bucket, key, target); err != nil {
			inst.ErrorMessageCallback("%s", err.Error())
			return
		}
		inst.InfoMessageCallback("Downloaded %s to %s", key, target)
	}()
}

// DeleteSelected deletes the selected object once that is confirmed. Folders
// are refused, as that would delete everything in them.
func (inst *BucketObjectsTable) DeleteSelected() {
	// Kept, so the list changing underneath can't change what is deleted
	var bucket, key = inst.listedBucket, inst.GetSelectedPrefix()
	if bucket == "" || key == "" || strings.HasSuffix(key, "/") {
		inst.ErrorMessageCallback("Select an object to delete, folders can't be deleted")
		return
	}

	var message = fmt.Sprintf(
		"Delete s3://%s/%s?\n\nThis can't be undone, unless the bucket is versioned.", bucket, key,
	)
	inst.ConfirmCallback("Delete Object", message, "Delete", func() { inst.deleteObject(bucket, key) })
}

// deleteObject deletes the object without blocking the UI, then takes it off
// the list
func (inst *BucketObjectsTable) deleteObject(bucket string, key string) {
	go func() {
		var err = inst.serviceCtx.Api.DeleteObject(inst.serviceCtx.Ctx, bucket, key)

		inst.serviceCtx.App.QueueUpdateDraw(func() {
			if err != nil {
				inst.ErrorMessageCallback("%s", err.Error())
				return
			}
			inst.removeObject(bucket, key)
		})
	}()
}

// removeObject takes the object off the list. The objects are not listed again,
// as that would lose the pages that were loaded and the place of the cursor.
func (inst *BucketObjectsTable) removeObject(bucket string, key string) {
	var idx = slices.IndexFunc(inst.data, func(object types.Object) bool {
		return aws.ToString(object.Key) == key
	})
	if bucket != inst.listedBucket || idx < 0 {
		return
	}

	var row, column = inst.GetTable().GetSelection()
	var selected = inst.GetSelectedPrefix()
	inst.data = slices.Delete(slices.Clone(inst.data), idx, idx+1)
	inst.populateS3ObjectsTable(inst.data, inst.dirs)

	// The cursor stays on what it was on, or goes to what took the place of the
	// deleted object
	var rows = inst.GetTable().GetRowCount()
	for i := 1; i < rows && selected != key; i++ {
		if aws.ToString(inst.GetPrivateData(i, 0).Key) == selected {
			row = i
			break
		}
	}
	inst.Select(min(row, rows-1), column)
}
