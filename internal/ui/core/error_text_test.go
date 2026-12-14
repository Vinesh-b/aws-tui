package core

import (
	"errors"
	"fmt"
	"testing"

	"github.com/aws/smithy-go"
)

func TestErrorText__IsWhatTheServiceSays(t *testing.T) {
	var ofOperation = func(err error) error {
		return &smithy.OperationError{
			ServiceID: "Athena", OperationName: "StartQueryExecution",
			Err: fmt.Errorf("https response error StatusCode: 400, RequestID: 7c0f, %w", err),
		}
	}
	var invalid = ofOperation(&smithy.GenericAPIError{Code: "InvalidRequestException", Message: "line 1:1: mismatched input 'BAD'"})
	var tests = []struct {
		name string
		err  error
		want string
	}{
		{"service error", invalid, "line 1:1: mismatched input 'BAD' (InvalidRequestException)"},
		{"with text around it", fmt.Errorf("Can't list the buckets: %w", invalid),
			"Can't list the buckets: line 1:1: mismatched input 'BAD' (InvalidRequestException)"},
		{"without a message", ofOperation(&smithy.GenericAPIError{Code: "Throttling"}), "Throttling"},
		{"not from the service", ofOperation(errors.New("no route to host")),
			"operation error Athena: StartQueryExecution, https response error StatusCode: 400, RequestID: 7c0f, no route to host"},
		{"other error", errors.New("The query is empty"), "The query is empty"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ErrorText(tt.err); got != tt.want {
				t.Errorf("text = %q, want %q", got, tt.want)
			}
		})
	}
}
