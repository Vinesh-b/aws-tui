package xray

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"aws-tui/internal/ui/core"
)

// stackFramesShown is how many frames of the stack of an exception are shown,
// the rest being counted
const stackFramesShown = 10

// segmentCause is why a segment failed: the exceptions it recorded, or the ID
// of an exception another segment of the trace recorded
type segmentCause struct {
	WorkingDirectory string             `json:"working_directory"`
	Exceptions       []segmentException `json:"exceptions"`
	// ExceptionId is set when the cause was given as the ID of an exception
	ExceptionId string `json:"-"`
}

type segmentException struct {
	Id      string `json:"id"`
	Type    string `json:"type"`
	Message string `json:"message"`
	Remote  bool   `json:"remote"`
	// Cause is the ID of the exception behind this one
	Cause string `json:"cause"`
	// Truncated is how many frames were left out of the stack, and Skipped
	// how many exceptions were left out of the cause
	Truncated int          `json:"truncated"`
	Skipped   int          `json:"skipped"`
	Stack     []stackFrame `json:"stack"`
}

type stackFrame struct {
	Path  string `json:"path"`
	Line  int    `json:"line"`
	Label string `json:"label"`
}

// UnmarshalJSON reads a cause given as an object or as the ID of an exception.
// A cause of any other form is left out, rather than failing the whole
// document, which would leave the segment without its name and times.
func (inst *segmentCause) UnmarshalJSON(data []byte) error {
	var id string
	if json.Unmarshal(data, &id) == nil {
		*inst = segmentCause{ExceptionId: id}
		return nil
	}
	// plain has the fields without this method, so reading it does not recurse
	type plain segmentCause
	var cause plain
	if json.Unmarshal(data, &cause) == nil {
		*inst = segmentCause(cause)
	} else {
		*inst = segmentCause{}
	}
	return nil
}

// recorded is whether the segment has a cause that could be read
func (inst *segmentCause) recorded() bool {
	return inst != nil && (inst.ExceptionId != "" || len(inst.Exceptions) > 0)
}

// exceptionId is the ID of the exception another segment recorded that the
// cause is, which is empty for a cause of its own or none
func (inst *segmentCause) exceptionId() string {
	if inst == nil {
		return ""
	}
	return inst.ExceptionId
}

// recordedException is an exception with the segment that recorded it
type recordedException struct {
	segment   *segmentDocument
	exception segmentException
}

// exceptionText is the type and message of an exception, and whether it was
// thrown by the service called
func exceptionText(exception segmentException) string {
	var text = exception.Type
	switch {
	case text != "" && exception.Message != "":
		text += ": " + exception.Message
	case text == "":
		text = exception.Message
	}
	if text == "" {
		text = "exception " + exception.Id
	}
	if exception.Remote {
		text += " (remote)"
	}
	return text
}

// frameText is where a frame of a stack is, with its path relative to the
// working directory of the segment
func frameText(frame stackFrame, workingDirectory string) string {
	var path = frame.Path
	if workingDirectory != "" {
		if relative, found := strings.CutPrefix(path, strings.TrimSuffix(workingDirectory, "/")+"/"); found {
			path = relative
		}
	}
	if frame.Line > 0 {
		path += ":" + strconv.Itoa(frame.Line)
	}
	if frame.Label == "" {
		return "at " + path
	}
	if path == "" {
		return "at " + frame.Label
	}
	return fmt.Sprintf("at %s (%s)", frame.Label, path)
}

// exceptionIndex is the exceptions of the trace by their ID, the first of an
// ID being kept
func (inst segmentTree) exceptionIndex() map[string]recordedException {
	var index = map[string]recordedException{}
	inst.walk(func(document *segmentDocument, depth int) {
		if document.Cause == nil {
			return
		}
		for _, exception := range document.Cause.Exceptions {
			if _, found := index[exception.Id]; exception.Id != "" && !found {
				index[exception.Id] = recordedException{document, exception}
			}
		}
	})
	return index
}

// exceptionRows are the exceptions of the segments, in the order the segments
// are shown, each segment named on its first row
func (inst segmentTree) exceptionRows() []core.TableRow {
	var index = inst.exceptionIndex()
	var rows []core.TableRow
	inst.walk(func(document *segmentDocument, depth int) {
		rows = append(rows, segmentExceptionRows(document, document.Name, index)...)
	})
	return rows
}

// segmentExceptionRows are the exceptions of the segment, with label on the
// first row. Each exception has its stack under it and the exceptions behind
// it after that. A segment whose cause is an exception of another segment
// names that segment rather than showing the exception again.
func segmentExceptionRows(
	document *segmentDocument, label string, index map[string]recordedException,
) []core.TableRow {
	var cause = document.Cause
	if !cause.recorded() {
		return nil
	}
	var rows []core.TableRow
	var add = func(value string) {
		rows = append(rows, core.TableRow{label, value})
		label = ""
	}

	if cause.ExceptionId != "" {
		if recorded, found := index[cause.ExceptionId]; found && recorded.segment != document {
			add("see " + recorded.segment.Name + ": " + exceptionText(recorded.exception))
		} else if found {
			add(exceptionText(recorded.exception))
		} else {
			add("exception " + cause.ExceptionId)
		}
		return rows
	}

	// The exceptions behind another of the segment are shown under it
	// rather than on their own
	var causes = map[string]bool{}
	for _, exception := range cause.Exceptions {
		if exception.Cause != "" {
			causes[exception.Cause] = true
		}
	}
	var shown = map[string]bool{}

	var addStack = func(exception segmentException) {
		var frames = exception.Stack[:min(len(exception.Stack), stackFramesShown)]
		for _, frame := range frames {
			add("  " + frameText(frame, cause.WorkingDirectory))
		}
		if more := len(exception.Stack) - len(frames) + exception.Truncated; more > 0 {
			add(fmt.Sprintf("  … %d more frames", more))
		}
		if exception.Skipped > 0 {
			add(fmt.Sprintf("  … %d exceptions left out", exception.Skipped))
		}
	}

	var addChain = func(exception segmentException) {
		if exception.Id != "" {
			shown[exception.Id] = true
		}
		add(exceptionText(exception))
		addStack(exception)

		// The chain is followed until it leaves the trace or comes back
		// to an exception already shown
		for next := exception.Cause; next != "" && !shown[next]; {
			shown[next] = true
			var recorded, found = index[next]
			switch {
			case !found:
				add("  caused by: exception " + next)
				next = ""
			case recorded.segment != document:
				add("  caused by: see " + recorded.segment.Name + ": " + exceptionText(recorded.exception))
				next = ""
			default:
				add("  caused by: " + exceptionText(recorded.exception))
				addStack(recorded.exception)
				next = recorded.exception.Cause
			}
		}
	}

	// Exceptions that are only behind others are shown under them, and
	// then any left, which are those whose causes lead back to themselves
	for _, exception := range cause.Exceptions {
		if exception.Id == "" || !causes[exception.Id] && !shown[exception.Id] {
			addChain(exception)
		}
	}
	for _, exception := range cause.Exceptions {
		if exception.Id != "" && !shown[exception.Id] {
			addChain(exception)
		}
	}
	return rows
}
