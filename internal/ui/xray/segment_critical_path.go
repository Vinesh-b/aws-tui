package xray

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"aws-tui/internal/ui/core"
)

// criticalPath is what the response of a trace was waiting on at each moment:
// the deepest segment running, or its caller while none of its calls ran
type criticalPath struct {
	// total is how long the segment the trace was entered by took, which the
	// intervals add up to
	total float64
	// intervals are when the response waited on each segment, in order
	intervals map[*segmentDocument][]interval
}

// entry is the segment the trace was entered by, which is the first not
// called from another in the trace. It is nil when none of those has its times.
func (inst segmentTree) entry() *segmentDocument {
	for _, document := range byStart(inst.roots) {
		if _, ok := segmentInterval(document); ok {
			return document
		}
	}
	return nil
}

// segmentInterval is when the segment ran, which is false for one that took
// no time or is without one of its times
func segmentInterval(document *segmentDocument) (interval, bool) {
	if document.StartTime == nil || document.EndTime == nil || *document.EndTime <= *document.StartTime {
		return interval{}, false
	}
	return interval{*document.StartTime, *document.EndTime}, true
}

// criticalPath follows the trace back from the end of the segment it was
// entered by. Calls are only followed while their caller ran, as the clocks of
// services differ and some calls outlast their caller.
func (inst segmentTree) criticalPath() criticalPath {
	var path = criticalPath{intervals: map[*segmentDocument][]interval{}}
	var entry = inst.entry()
	if entry == nil {
		return path
	}

	// following are the callers of the segment being followed, as segments
	// can name each other as their parents
	var following = map[*segmentDocument]bool{}
	var follow func(document *segmentDocument, within interval)
	follow = func(document *segmentDocument, within interval) {
		following[document] = true
		defer delete(following, document)

		var calls = byStart(inst.under(document))
		for at := within.end; at > within.start; {
			// The call running just before is what was waited on, and of
			// those running together the one that started first
			var running *segmentDocument
			var start, idleFrom = within.start, within.start
			for _, call := range calls {
				var ran, ok = segmentInterval(call)
				if !ok || following[call] || ran.start >= at {
					continue
				}
				if ran.end >= at {
					running, start = call, max(ran.start, within.start)
					break
				}
				idleFrom = max(idleFrom, ran.end)
			}
			if running != nil {
				follow(running, interval{start, at})
				at = start
				continue
			}
			path.intervals[document] = append(path.intervals[document], interval{idleFrom, at})
			at = idleFrom
		}
	}

	var ran, _ = segmentInterval(entry)
	path.total = ran.end - ran.start
	follow(entry, ran)
	for _, intervals := range path.intervals {
		slices.Reverse(intervals)
	}
	return path
}

// pathPart is the part segments of one kind, called in the same way, have in
// the critical path
type pathPart struct {
	document *segmentDocument
	// caller is the part of the segments that called these, which is nil for
	// those not called from another
	caller *pathPart
	count  int
	time   float64
}

// pathParts are the segments of the critical path, those the response waited
// on the longest first. The same calls are one part, as are the segments each
// of them called.
func (inst segmentTree) pathParts() []*pathPart {
	type partKey struct {
		caller *pathPart
		call   callKey
		origin string
	}
	var byKey = map[partKey]*pathPart{}
	var parts []*pathPart
	// callers are the parts of the callers of the segment being visited
	var callers []*pathPart
	for _, row := range inst.list() {
		callers = callers[:min(row.depth, len(callers))]
		var key = partKey{call: callKeyOf(row.document), origin: row.document.Origin}
		if len(callers) > 0 {
			key.caller = callers[len(callers)-1]
		}
		var part = byKey[key]
		if part == nil {
			part = &pathPart{document: row.document, caller: key.caller}
			byKey[key] = part
			parts = append(parts, part)
		}
		callers = append(callers, part)
		if intervals := inst.critical.intervals[row.document]; len(intervals) > 0 {
			part.count++
			part.time += covered(intervals)
		}
	}

	parts = slices.DeleteFunc(parts, func(part *pathPart) bool { return part.count == 0 })
	slices.SortStableFunc(parts, func(a, b *pathPart) int { return cmp.Compare(b.time, a.time) })
	return parts
}

// callerName is the name of the segments these were called from, past those
// of the same name, as the segment X-Ray adds for a call has the name of the
// call
func (inst *pathPart) callerName() string {
	for caller := inst.caller; caller != nil; caller = caller.caller {
		if caller.document.Name != inst.document.Name {
			return caller.document.Name
		}
	}
	return ""
}

// formatShare is a part of a whole as a percentage, which is not 0% for a
// part that is only small
func formatShare(part, whole float64) string {
	if percent := part / whole * 100; percent > 0 && percent < 0.5 {
		return "<1%"
	}
	return fmt.Sprintf("%.0f%%", part/whole*100)
}

// criticalPathRows are how long the response waited on each segment, and how
// much of its time that was. Segments that look the same but were called from
// different ones are told apart by their caller.
func (inst segmentTree) criticalPathRows() []core.TableRow {
	type look struct {
		call   callKey
		origin string
	}
	var parts = inst.pathParts()
	var alike = map[look]int{}
	for _, part := range parts {
		alike[look{callKeyOf(part.document), part.document.Origin}]++
	}

	var rows []core.TableRow
	for _, part := range parts {
		var key = callKeyOf(part.document)
		var values []string
		if part.count > 1 {
			values = append(values, fmt.Sprintf("%d calls", part.count))
		}
		values = append(values, formatSeconds(&part.time), formatShare(part.time, inst.critical.total))
		if caller := part.callerName(); caller != "" && alike[look{key, part.document.Origin}] > 1 {
			values = append(values, "from "+caller)
		}
		if part.document.Origin != "" {
			values = append(values, part.document.Origin)
		}
		rows = append(rows, core.TableRow{
			strings.TrimSpace(key.name + " " + key.call),
			strings.Join(append(values, key.target()...), ", "),
		})
	}
	return rows
}
