package awsapi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

// UploadCleanUpTimeout is how long an upload that failed or was cancelled can
// take to remove the parts it had sent, which are paid for while they are kept
const UploadCleanUpTimeout = 10 * time.Second

// UploadInput is a local file and the object it is uploaded to
type UploadInput struct {
	Bucket      string
	Key         string
	FileName    string
	ContentType string
	// Overwrite replaces an object that is already there, which otherwise makes
	// the upload fail with an ObjectExistsError
	Overwrite bool
	// OnProgress is called with the bytes sent so far, from any goroutine and
	// from more than one at a time. It can be nil.
	OnProgress func(sent int64, total int64)
}

// ObjectExistsError is the error of an upload that would have replaced an
// object
type ObjectExistsError struct {
	Bucket string
	Key    string
	// Size and LastModified describe the object that is there. LastModified is
	// zero when they are not known.
	Size         int64
	LastModified time.Time
}

func (e *ObjectExistsError) Error() string {
	return fmt.Sprintf("s3://%s/%s already exists", e.Bucket, e.Key)
}

// uploadProgress passes on the bytes the transfer manager has sent
type uploadProgress struct {
	total      int64
	onProgress func(sent int64, total int64)
}

func (inst *uploadProgress) OnObjectBytesTransferred(
	_ context.Context, event *transfermanager.ObjectBytesTransferredEvent,
) {
	inst.onProgress(event.BytesTransferred, inst.total)
}

// UploadFile streams a local file to an object, in parts if it is large. An
// object that is already there is only replaced if the input says so. The parts
// of an upload that fails or is cancelled are removed.
func (inst *s3BucketsApi) UploadFile(ctx context.Context, input UploadInput) error {
	if err := requireArg("bucket name", input.Bucket); err != nil {
		return err
	}
	if err := requireArg("object key", input.Key); err != nil {
		return err
	}
	if err := requireArg("file name", input.FileName); err != nil {
		return err
	}

	// Before it is opened, as opening a named pipe waits for what writes to it
	var info, err = os.Stat(input.FileName)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", input.FileName)
	}

	var upload = &transfermanager.UploadObjectInput{
		Bucket: aws.String(input.Bucket),
		Key:    aws.String(input.Key),
	}
	if input.ContentType != "" {
		upload.ContentType = aws.String(input.ContentType)
	}

	if !input.Overwrite {
		// Asked first, as S3 only checks the condition of an upload in parts
		// once all of them are sent. If it can't be told whether the object is
		// there, the condition decides.
		var head, headErr = inst.clients.s3.HeadObject(ctx, &s3.HeadObjectInput{
			Bucket: upload.Bucket, Key: upload.Key,
		})
		if headErr == nil {
			return &ObjectExistsError{
				Bucket: input.Bucket, Key: input.Key,
				Size: aws.ToInt64(head.ContentLength), LastModified: aws.ToTime(head.LastModified),
			}
		}
		upload.IfNoneMatch = aws.String("*")
	}

	file, err := os.Open(input.FileName)
	if err != nil {
		return err
	}
	defer file.Close()
	upload.Body = file

	var manager = transfermanager.New(inst.clients.s3, func(options *transfermanager.Options) {
		options.FailTimeout = UploadCleanUpTimeout
		if input.OnProgress != nil {
			options.ObjectProgressListeners.Register(
				&uploadProgress{total: info.Size(), onProgress: input.OnProgress},
			)
		}
	})

	_, err = manager.UploadObject(ctx, upload)
	var apiErr smithy.APIError
	if !input.Overwrite && errors.As(err, &apiErr) && apiErr.ErrorCode() == "PreconditionFailed" {
		return &ObjectExistsError{Bucket: input.Bucket, Key: input.Key}
	}
	return inst.logErr(err)
}
