package xray

import (
	"cmp"
	"fmt"
	"slices"

	"aws-tui/internal/ui/core"
)

// maxGapsShown is how many of the gaps of a segment are shown, the rest being
// counted
const maxGapsShown = 5

// minGap is the shortest gap shown, in seconds, which is the shortest that is
// not 0ms
const minGap = 0.0005

// segmentGap is a time a segment ran while none of its calls did
type segmentGap struct {
	interval
	// after is the call that ended as the gap started and before the one
	// that started as it ended, which are nil at the ends of the segment
	after, before *segmentDocument
}

// text is how long the gap is and the calls it is between
func (inst segmentGap) text() string {
	var length = inst.end - inst.start
	var text = formatSeconds(&length)
	switch {
	case inst.after != nil && inst.before != nil:
		return fmt.Sprintf("%s, between %s and %s", text, inst.after.Name, inst.before.Name)
	case inst.before != nil:
		return text + ", before " + inst.before.Name
	case inst.after != nil:
		return text + ", after " + inst.after.Name
	}
	return text
}

// gaps are the times the segment ran while none of its calls did, in order,
// and how many of its calls are without the times to tell
func (inst segmentTree) gaps(document *segmentDocument) (gaps []segmentGap, untimed int) {
	var ran, ok = segmentInterval(document)
	if !ok {
		return nil, 0
	}

	var gap = segmentGap{interval: interval{start: ran.start}}
	for _, call := range byStart(inst.under(document)) {
		if call.StartTime == nil || call.EndTime == nil {
			untimed++
			continue
		}
		var start, end = max(*call.StartTime, ran.start), min(*call.EndTime, ran.end)
		if end <= start {
			continue
		}
		if start > gap.start {
			gap.end, gap.before = start, call
			gaps = append(gaps, gap)
		}
		if end > gap.start {
			gap = segmentGap{interval: interval{start: end}, after: call}
		}
	}
	if ran.end > gap.start {
		gap.end = ran.end
		gaps = append(gaps, gap)
	}
	return gaps, untimed
}

// ownTimeRows are the time of the segment none of its calls account for, which
// are none for a segment that made no calls, as all of its time is its own
func (inst segmentTree) ownTimeRows(document *segmentDocument) []core.TableRow {
	var ran, ok = segmentInterval(document)
	if !ok || len(inst.under(document)) == 0 {
		return nil
	}

	var gaps, untimed = inst.gaps(document)
	var own = 0.0
	for _, gap := range gaps {
		own += gap.end - gap.start
	}
	var text = formatSeconds(&own) + ", " + formatShare(own, ran.end-ran.start)
	switch {
	case untimed == 1:
		text += ", with 1 call not timed"
	case untimed > 1:
		text += fmt.Sprintf(", with %d calls not timed", untimed)
	}
	return []core.TableRow{{"Own Time", text}}
}

// gapRows are the longest gaps between the calls of the segment, in the order
// they came, each labelled by when it started in the trace
func (inst segmentTree) gapRows(document *segmentDocument) []core.TableRow {
	var gaps, _ = inst.gaps(document)
	gaps = slices.DeleteFunc(gaps, func(gap segmentGap) bool {
		// Without a call beside it the gap is all of the segment
		return gap.end-gap.start < minGap || gap.after == nil && gap.before == nil
	})

	slices.SortStableFunc(gaps, func(a, b segmentGap) int {
		return cmp.Compare(b.end-b.start, a.end-a.start)
	})
	var shown, rest = gaps[:min(len(gaps), maxGapsShown)], gaps[min(len(gaps), maxGapsShown):]
	slices.SortFunc(shown, func(a, b segmentGap) int { return cmp.Compare(a.start, b.start) })

	var rows []core.TableRow
	for _, gap := range shown {
		var offset = gap.start - inst.start
		rows = append(rows, core.TableRow{"+" + formatSeconds(&offset), gap.text()})
	}
	if len(rest) > 0 {
		var time = 0.0
		for _, gap := range rest {
			time += gap.end - gap.start
		}
		rows = append(rows, core.TableRow{"…", fmt.Sprintf("%d more, %s", len(rest), formatSeconds(&time))})
	}
	return rows
}
