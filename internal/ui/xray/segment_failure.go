package xray

import (
	"slices"
	"strings"
)

// failureRole is the part a segment plays in a failure of the trace
type failureRole int

const (
	failureNone failureRole = iota
	// failureOrigin is a failing segment with no failing segment called from
	// it, where the failure started
	failureOrigin
	// failureSpread is a failing segment that failed because a segment it
	// called did
	failureSpread
)

// failureMarker is put before the name of a segment to show its part in a
// failure, and is as wide for every segment so the names stay lined up
func failureMarker(role failureRole) string {
	switch role {
	case failureOrigin:
		return "● "
	case failureSpread:
		return "↑ "
	}
	return "  "
}

// failurePaths are where the failures of a trace started and the segments
// they spread to, which are the failing segments over them
type failurePaths struct {
	roles map[*segmentDocument]failureRole
	// origins are where the failures of a segment they spread to started, in
	// the order the segments are shown
	origins map[*segmentDocument][]*segmentDocument
	// top is the highest segment the failure of an origin spread to
	top map[*segmentDocument]*segmentDocument
	// first is the first origin shown, which is nil without one
	first *segmentDocument
}

// failed is whether the segment failed in any way. Errors, faults and
// throttles are one chain, as an error a segment called with is what makes
// it fault.
func failed(document *segmentDocument) bool {
	return document.Fault || document.Error || document.Throttle
}

// newFailurePaths finds the failures of the segments of the list, which are
// in the order walk visits them.
//
// A failing segment with a failing segment anywhere under it spread the
// failure, as the segments between often do not say they failed, and one
// without is where it started. A failing segment whose cause is an exception
// another segment recorded spread the failure too, which started at that
// segment, whether or not it says it failed.
func newFailurePaths(list []segmentRow, exceptions map[string]recordedException) failurePaths {
	var paths = failurePaths{
		roles:   map[*segmentDocument]failureRole{},
		origins: map[*segmentDocument][]*segmentDocument{},
		top:     map[*segmentDocument]*segmentDocument{},
	}

	// The segments are visited each after the one it was called from, so the
	// callers of the segment being visited are on the stack
	var parents = map[*segmentDocument]*segmentDocument{}
	var depths = map[*segmentDocument]int{}
	var stack []*segmentDocument
	for _, row := range list {
		depths[row.document] = row.depth
		stack = append(stack[:min(row.depth, len(stack))], row.document)
		if len(stack) > 1 {
			parents[row.document] = stack[len(stack)-2]
		}
	}
	// The top of an origin is the highest segment its failure reached
	var setTop = func(origin *segmentDocument, document *segmentDocument) {
		if top, found := paths.top[origin]; !found || depths[document] < depths[top] {
			paths.top[origin] = document
		}
	}

	var failingUnder = map[*segmentDocument]bool{}
	for _, row := range list {
		if failed(row.document) {
			for caller := parents[row.document]; caller != nil; caller = parents[caller] {
				failingUnder[caller] = true
			}
		}
	}

	for _, row := range list {
		var document = row.document
		if !failed(document) {
			continue
		}
		if failingUnder[document] {
			paths.roles[document] = failureSpread
			continue
		}

		var origin = document
		if id := document.Cause.exceptionId(); id != "" {
			paths.roles[document] = failureSpread
			var recorded, found = exceptions[id]
			if !found || recorded.segment == document {
				continue
			}
			origin = recorded.segment
			paths.origins[document] = []*segmentDocument{origin}
			setTop(origin, document)
			if paths.roles[origin] == failureNone {
				paths.roles[origin] = failureOrigin
			}
		} else {
			paths.roles[document] = failureOrigin
			setTop(origin, document)
		}

		// The failure spread up to the callers that failed
		for caller := parents[document]; caller != nil; caller = parents[caller] {
			if !failed(caller) {
				continue
			}
			if !slices.Contains(paths.origins[caller], origin) {
				paths.origins[caller] = append(paths.origins[caller], origin)
			}
			setTop(origin, caller)
		}
	}

	for _, row := range list {
		if paths.roles[row.document] == failureOrigin {
			paths.first = row.document
			break
		}
	}
	return paths
}

// marker is put before the name of the segment
func (inst failurePaths) marker(document *segmentDocument) string {
	return failureMarker(inst.roles[document])
}

// description is the part the segment plays in the failures of the trace,
// which is empty for a segment that did not fail
func (inst failurePaths) description(document *segmentDocument) string {
	switch inst.roles[document] {
	case failureOrigin:
		if top := inst.top[document]; top != nil && top != document {
			return "started here, spread to " + top.Name
		}
		return "started here"
	case failureSpread:
		var names []string
		for _, origin := range inst.origins[document] {
			names = append(names, origin.Name)
		}
		if len(names) == 0 {
			return "spread from a segment it called"
		}
		return "from " + strings.Join(names, ", ")
	}
	return ""
}
