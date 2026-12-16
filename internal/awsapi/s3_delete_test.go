package awsapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestS3DeleteObject__DeletesTheObjectWithTheKey(t *testing.T) {
	var requests = make(chan string, 1)
	var fake = useFakeAws(t, func(_ int, req *http.Request, _ string) *http.Response {
		requests <- req.Method + " " + req.URL.Host + req.URL.EscapedPath()
		return response(204, "application/xml", "")
	})

	var err = NewS3BucketsApi(fake.clients, testLogger()).DeleteObject(context.Background(), "orders", "reports/a b.csv")

	if err != nil {
		t.Fatal(err)
	}
	if got := <-requests; !strings.HasPrefix(got, "DELETE ") ||
		!strings.Contains(got, "orders") || !strings.HasSuffix(got, "/reports/a%20b.csv") {
		t.Errorf("request = %q, want a DELETE of the object", got)
	}
}

func TestS3DeleteObject__ReportsServiceErrors(t *testing.T) {
	var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
		return response(403, "application/xml", `<Error><Code>AccessDenied</Code><Message>no</Message></Error>`)
	})

	var err = NewS3BucketsApi(fake.clients, testLogger()).DeleteObject(context.Background(), "orders", "a.csv")

	if err == nil || !strings.Contains(err.Error(), "AccessDenied") {
		t.Errorf("err = %v, want AccessDenied", err)
	}
}

func TestS3DeleteObject__SendsNothingWithoutABucketOrKey(t *testing.T) {
	var fake = useFakeAws(t, func(int, *http.Request, string) *http.Response {
		return response(204, "application/xml", "")
	})
	var api = NewS3BucketsApi(fake.clients, testLogger())

	for name, err := range map[string]error{
		"no bucket": api.DeleteObject(context.Background(), "", "a.csv"),
		"no key":    api.DeleteObject(context.Background(), "orders", ""),
	} {
		if err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if fake.calls() != 0 {
		t.Errorf("%d requests were sent, want none", fake.calls())
	}
}

func TestS3DeleteObject__IsRefusedInReadOnlyMode(t *testing.T) {
	var fake = useReadOnlyFakeAws(t, "")

	var err = NewS3BucketsApi(fake.clients, testLogger()).DeleteObject(context.Background(), "orders", "a.csv")

	var refused *ReadOnlyError
	if !errors.As(err, &refused) || fake.calls() != 0 {
		t.Errorf("err = %v with %d requests, want it refused", err, fake.calls())
	}
}
