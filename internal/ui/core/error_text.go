package core

import (
	"errors"
	"fmt"
	"strings"

	"github.com/aws/smithy-go"
)

// ErrorText is the error as it is shown to the user. What an AWS service says
// went wrong comes after the operation, the http status and the request id in
// the text of the error, which only the log needs, so they are left out. Text
// added around the error of the service is kept.
func ErrorText(err error) string {
	var operationErr *smithy.OperationError
	var apiErr smithy.APIError
	if !errors.As(err, &operationErr) || !errors.As(operationErr, &apiErr) {
		return err.Error()
	}

	var text = apiErr.ErrorCode()
	if message := strings.TrimSpace(apiErr.ErrorMessage()); message != "" {
		text = fmt.Sprintf("%s (%s)", message, apiErr.ErrorCode())
	}
	return strings.Replace(err.Error(), operationErr.Error(), text, 1)
}
