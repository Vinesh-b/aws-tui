package app

import (
	"context"
	"log"
	"testing"

	"aws-tui/internal/safetest"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// What a module logs would be written over the screen
func TestCreateApplication__TheStandardLogDoesNotWriteToTheTerminal(t *testing.T) {
	var terminal safetest.LogCapture
	var logger = log.New(&terminal, "", 0)

	CreateApplication(context.Background(), aws.Config{Region: "us-east-1"}, "test-version", WithStandardLog(logger))
	logger.Print("from a module")

	if got := terminal.String(); got != "" {
		t.Errorf("the terminal was written to: %q", got)
	}
}
