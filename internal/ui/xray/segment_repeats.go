package xray

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"aws-tui/internal/ui/core"
)

// minRepeatedCalls is how many times a segment makes the same call before it
// is shown as repeated, which is more than a call is usually retried
const minRepeatedCalls = 5

// callKey is what tells the calls a segment makes apart
type callKey struct {
	name, call, table, query string
}

func callKeyOf(document *segmentDocument) callKey {
	var table, _ = document.Aws["table_name"].(string)
	return callKey{document.Name, segmentCall(document), table, document.Sql.SanitizedQuery}
}

// target is the table and the query a call was of, of those it has
func (inst callKey) target() []string {
	var target []string
	if inst.table != "" {
		target = append(target, "table "+inst.table)
	}
	if inst.query != "" {
		target = append(target, inst.query)
	}
	return target
}

// interval is when a call ran
type interval struct {
	start, end float64
}

// repeatedCalls are the calls of one kind a segment made itself
type repeatedCalls struct {
	caller *segmentDocument
	key    callKey
	count  int
	// timed are when the calls that have both of their times ran, in the
	// order they started
	timed []interval
}

// repeatedCalls finds the calls segments made over and over, those that took
// the most time first
func (inst segmentTree) repeatedCalls() []repeatedCalls {
	var repeated []repeatedCalls
	for _, row := range inst.list() {
		var calls = map[callKey]*repeatedCalls{}
		var order []callKey
		for _, document := range byStart(inst.under(row.document)) {
			var key = callKeyOf(document)
			if calls[key] == nil {
				calls[key] = &repeatedCalls{caller: row.document, key: key}
				order = append(order, key)
			}
			calls[key].count++
			if document.StartTime != nil && document.EndTime != nil {
				calls[key].timed = append(calls[key].timed, interval{*document.StartTime, *document.EndTime})
			}
		}
		for _, key := range order {
			if calls[key].count >= minRepeatedCalls {
				repeated = append(repeated, *calls[key])
			}
		}
	}
	slices.SortStableFunc(repeated, func(a, b repeatedCalls) int {
		return cmp.Compare(covered(b.timed), covered(a.timed))
	})
	return repeated
}

// covered is the time the intervals cover, counting the time they share once.
// They are in the order they start.
func covered(intervals []interval) float64 {
	var total = 0.0
	var end = math.Inf(-1)
	for _, each := range intervals {
		total += max(each.end-max(each.start, end), 0)
		end = max(end, each.end)
	}
	return total
}

// atOnce is the most intervals that run at one time. One that starts as
// another ends does not run with it.
func atOnce(intervals []interval) int {
	var most = 0
	var running []float64
	for _, each := range intervals {
		running = slices.DeleteFunc(running, func(end float64) bool { return end <= each.start })
		running = append(running, each.end)
		most = max(most, len(running))
	}
	return most
}

// share is the part of the time of the caller the calls cover, of the calls
// while it ran, which is false when the caller has no time to be a part of
func (inst repeatedCalls) share() (float64, bool) {
	var caller = inst.caller
	if caller.StartTime == nil || caller.EndTime == nil || *caller.EndTime <= *caller.StartTime {
		return 0, false
	}
	var within []interval
	for _, each := range inst.timed {
		within = append(within, interval{max(each.start, *caller.StartTime), min(each.end, *caller.EndTime)})
	}
	return covered(within) / (*caller.EndTime - *caller.StartTime), true
}

// label is how many calls there were, which is short to leave the width of a
// narrow pane to the values
func (inst repeatedCalls) label() string {
	return fmt.Sprintf("%d calls", inst.count)
}

// description is what was called, whether the calls ran one after another,
// the time they took, and the table or query they were of
func (inst repeatedCalls) description() string {
	var parts = []string{strings.TrimSpace(inst.key.name + " " + inst.key.call)}
	if most := atOnce(inst.timed); most > 1 {
		parts = append(parts, fmt.Sprintf("up to %d at once", most))
	} else if len(inst.timed) == inst.count {
		parts = append(parts, "one after another")
	}
	if len(inst.timed) > 0 {
		var time = covered(inst.timed)
		parts = append(parts, formatSeconds(&time))
		if share, ok := inst.share(); ok {
			parts = append(parts, fmt.Sprintf("%.0f%% of %s", share*100, inst.caller.Name))
		}
	}
	return strings.Join(append(parts, inst.key.target()...), ", ")
}

// repeatedCallRows are the calls repeated in the trace, each labelled by the
// segment that made them too
func (inst segmentTree) repeatedCallRows() []core.TableRow {
	var rows []core.TableRow
	for _, calls := range inst.repeated {
		rows = append(rows, core.TableRow{dataLabel(calls.caller, calls.label()), calls.description()})
	}
	return rows
}

// segmentRepeatedCallRows are the calls the segment itself repeated
func (inst segmentTree) segmentRepeatedCallRows(document *segmentDocument) []core.TableRow {
	var rows []core.TableRow
	for _, calls := range inst.repeated {
		if calls.caller == document {
			rows = append(rows, core.TableRow{calls.label(), calls.description()})
		}
	}
	return rows
}
