package awsapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aws-tui/internal/safetest"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// uploadBackend answers the requests of an upload, and records each as its
// method, the query that tells which request it is, and its condition
type uploadBackend struct {
	requests safetest.Recorder[string]
	types    safetest.Recorder[string]
	// exists is whether the object is there when it is asked for
	exists bool
	// putStatus is the status of a put, which is 200 if it is not set
	putStatus int
	// onPart is called for each part before it is answered
	onPart func()
}

func (b *uploadBackend) handle(_ int, req *http.Request, _ string) *http.Response {
	var query = req.URL.Query()
	var name = req.Method
	switch {
	case query.Has("uploads"):
		name = "CREATE"
	case query.Has("partNumber"):
		name = "PART"
	case query.Has("uploadId") && req.Method == http.MethodPost:
		name = "COMPLETE"
	case query.Has("uploadId") && req.Method == http.MethodDelete:
		name = "ABORT"
	}
	if condition := req.Header.Get("If-None-Match"); condition != "" {
		name += " if none match " + condition
	}
	b.requests.Record(name)
	b.types.Record(req.Header.Get("Content-Type"))

	var resp = response(200, "application/xml", "")
	switch {
	case name == "HEAD" && !b.exists:
		resp = response(404, "application/xml", "")
	case name == "HEAD":
		resp.Header.Set("Content-Length", "12")
		resp.ContentLength = 12
		resp.Header.Set("Last-Modified", "Tue, 02 Jan 2024 03:04:05 GMT")
	case name == "CREATE":
		resp = response(200, "application/xml",
			`<InitiateMultipartUploadResult><UploadId>u-1</UploadId></InitiateMultipartUploadResult>`)
	case name == "PART":
		if b.onPart != nil {
			b.onPart()
		}
		resp.Header.Set("ETag", `"part"`)
	case strings.HasPrefix(name, "COMPLETE"):
		resp = response(200, "application/xml",
			`<CompleteMultipartUploadResult><ETag>"all"</ETag></CompleteMultipartUploadResult>`)
	case strings.HasPrefix(name, "PUT") && b.putStatus != 0:
		resp = response(b.putStatus, "application/xml",
			`<Error><Code>PreconditionFailed</Code><Message>it is there</Message></Error>`)
	}
	return resp
}

func (b *uploadBackend) api(t *testing.T) (S3BucketsApi, *fakeHttp) {
	var fake = useFakeAws(t, b.handle)
	return NewS3BucketsApi(fake.clients, testLogger()), fake
}

func uploadOf(t *testing.T, size int64) UploadInput {
	t.Helper()
	var fileName = filepath.Join(t.TempDir(), "sales.csv")
	if err := os.WriteFile(fileName, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(fileName, size); err != nil {
		t.Fatal(err)
	}
	return UploadInput{Bucket: "bucket", Key: "reports/sales.csv", FileName: fileName, ContentType: "text/csv"}
}

func count(values []string, want string) int {
	var total = 0
	for _, value := range values {
		if strings.HasPrefix(value, want) {
			total++
		}
	}
	return total
}

func TestS3UploadFile__SendsTheFileOnlyIfThereIsNoObject(t *testing.T) {
	var backend = &uploadBackend{}
	var api, fake = backend.api(t)
	var input = uploadOf(t, 0)
	if err := os.WriteFile(input.FileName, []byte("a,b,c"), 0o600); err != nil {
		t.Fatal(err)
	}
	var sent safetest.Recorder[int64]
	input.OnProgress = func(bytes int64, total int64) {
		sent.Record(bytes)
		sent.Record(total)
	}

	if err := api.UploadFile(context.Background(), input); err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(backend.requests.Calls(), ", "); got != "HEAD, PUT if none match *" {
		t.Errorf("requests = %s", got)
	}
	if !strings.Contains(fake.requestBody(1), "a,b,c") {
		t.Errorf("body = %q, want it to hold the file", fake.requestBody(1))
	}
	if got := backend.types.Calls()[1]; got != "text/csv" {
		t.Errorf("content type = %q, want text/csv", got)
	}
	if got := sent.Calls(); len(got) != 2 || got[0] != 5 || got[1] != 5 {
		t.Errorf("progress = %v, want 5 of 5", got)
	}
}

func TestS3UploadFile__AnEmptyFileIsUploaded(t *testing.T) {
	var backend = &uploadBackend{}
	var api, _ = backend.api(t)

	if err := api.UploadFile(context.Background(), uploadOf(t, 0)); err != nil {
		t.Fatal(err)
	}
	if count(backend.requests.Calls(), "PUT") != 1 {
		t.Errorf("requests = %v, want a put", backend.requests.Calls())
	}
}

func TestS3UploadFile__AnObjectThatIsThereIsNotReplaced(t *testing.T) {
	var backend = &uploadBackend{exists: true}
	var api, _ = backend.api(t)

	var err = api.UploadFile(context.Background(), uploadOf(t, 5))

	var exists *ObjectExistsError
	if !errors.As(err, &exists) || exists.Size != 12 || exists.LastModified.Year() != 2024 {
		t.Errorf("err = %#v, want one that describes the object", err)
	}
	if got := backend.requests.Calls(); len(got) != 1 {
		t.Errorf("requests = %v, want nothing to be sent", got)
	}
}

// The object can be made after it was looked for, or not be allowed to be seen
func TestS3UploadFile__AFailedConditionIsAnObjectThatIsThere(t *testing.T) {
	var backend = &uploadBackend{putStatus: 412}
	var api, _ = backend.api(t)

	var err = api.UploadFile(context.Background(), uploadOf(t, 5))

	var exists *ObjectExistsError
	if !errors.As(err, &exists) || exists.Key != "reports/sales.csv" {
		t.Errorf("err = %v, want an ObjectExistsError", err)
	}
}

func TestS3UploadFile__OverwriteReplacesWithoutACondition(t *testing.T) {
	var backend = &uploadBackend{exists: true}
	var api, _ = backend.api(t)
	var input = uploadOf(t, 5)
	input.Overwrite = true

	if err := api.UploadFile(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(backend.requests.Calls(), ", "); got != "PUT" {
		t.Errorf("requests = %s, want only a put without a condition", got)
	}
}

const multipartSize = 20 * 1024 * 1024

func TestS3UploadFile__ALargeFileIsSentInParts(t *testing.T) {
	var backend = &uploadBackend{}
	var api, _ = backend.api(t)
	var input = uploadOf(t, multipartSize)
	var last safetest.Recorder[int64]
	input.OnProgress = func(sent int64, total int64) { last.Record(sent) }

	if err := api.UploadFile(context.Background(), input); err != nil {
		t.Fatal(err)
	}

	var requests = backend.requests.Calls()
	if count(requests, "PART") != 3 || requests[len(requests)-1] != "COMPLETE if none match *" {
		t.Errorf("requests = %v, want 3 parts and a conditional end", requests)
	}
	var highest int64
	for _, sent := range last.Calls() {
		highest = max(highest, sent)
	}
	if highest != multipartSize {
		t.Errorf("sent = %d, want %d", highest, multipartSize)
	}
}

// Parts are paid for until they are removed, so they are also removed when the
// context of the upload is what ended it
func TestS3UploadFile__CancellingRemovesTheParts(t *testing.T) {
	var ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	var backend = &uploadBackend{onPart: cancel}
	var api, _ = backend.api(t)

	var err = api.UploadFile(ctx, uploadOf(t, multipartSize))

	if err == nil {
		t.Error("expected an error for a cancelled upload")
	}
	var requests = backend.requests.Calls()
	if count(requests, "ABORT") != 1 || count(requests, "COMPLETE") != 0 {
		t.Errorf("requests = %v, want the upload aborted", requests)
	}
}

func TestS3UploadFile__RefusesWhatItCannotUpload(t *testing.T) {
	var backend = &uploadBackend{}
	var api, _ = backend.api(t)
	var dir = t.TempDir()

	for name, tt := range map[string]struct {
		input UploadInput
		want  string
	}{
		"no bucket": {UploadInput{Key: "k", FileName: "f"}, "bucket name not set"},
		"no key":    {UploadInput{Bucket: "b", FileName: "f"}, "object key not set"},
		"no file":   {UploadInput{Bucket: "b", Key: "k"}, "file name not set"},
		"directory": {UploadInput{Bucket: "b", Key: "k", FileName: dir}, "not a regular file"},
		"missing":   {UploadInput{Bucket: "b", Key: "k", FileName: filepath.Join(dir, "none")}, "none"},
	} {
		var err = api.UploadFile(context.Background(), tt.input)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tt.want)
		}
	}
	if backend.requests.Count() != 0 {
		t.Errorf("requests = %v, want none", backend.requests.Calls())
	}
}

func TestS3UploadFile__IsRefusedInReadOnlyMode(t *testing.T) {
	var backend = &uploadBackend{}
	var fake = &fakeHttp{handler: backend.handle}
	fake.clients = NewAwsApiClients(WithReadOnly(aws.Config{
		Region: "us-east-1", HTTPClient: fake, RetryMaxAttempts: 1,
		Credentials: aws.AnonymousCredentials{},
	}), "test")

	for _, size := range []int64{5, multipartSize} {
		var err = NewS3BucketsApi(fake.clients, testLogger()).UploadFile(context.Background(), uploadOf(t, size))

		var refused *ReadOnlyError
		if !errors.As(err, &refused) {
			t.Errorf("%d bytes: err = %v, want it refused", size, err)
		}
	}
	for _, request := range backend.requests.Calls() {
		if request != "HEAD" {
			t.Errorf("%s was sent in read-only mode", request)
		}
	}
}
