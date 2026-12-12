package xray

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"aws-tui/internal/ui/core"

	"github.com/aws/aws-sdk-go-v2/service/xray/types"
)

func getItem(start, end float64) string {
	return fmt.Sprintf(`{"name":"DynamoDB","namespace":"aws","start_time":%g,"end_time":%g,`+
		`"aws":{"operation":"GetItem","table_name":"orders"}}`, start, end)
}

func charge(start, end float64) string {
	return fmt.Sprintf(`{"name":"payments","namespace":"remote","start_time":%g,"end_time":%g}`, start, end)
}

// caller is a segment from 100 to 110 that made the calls
func caller(id string, calls ...string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"start_time":100,"end_time":110,"subsegments":[%s]}`,
		id, id, strings.Join(calls, ","))
}

func TestSegmentTree__RepeatedCalls(t *testing.T) {
	var gets = []string{getItem(101, 102), getItem(102, 103), getItem(103, 104), getItem(104, 105), getItem(105, 106)}
	var named = func(attributes string) string {
		return `{"name":"call","start_time":101,"end_time":102,` + attributes + `}`
	}

	for _, test := range []struct {
		name  string
		trace string
		want  []core.TableRow
	}{
		{"fewer than five calls", caller("fn", gets[:4]...), nil},
		{
			"one after another", caller("fn", gets...),
			[]core.TableRow{{"fn: 5 calls", "DynamoDB aws GetItem, one after another, 5.00s, 50% of fn, table orders"}},
		},
		{
			"given out of order", caller("fn", gets[3], gets[0], gets[4], gets[2], gets[1]),
			[]core.TableRow{{"fn: 5 calls", "DynamoDB aws GetItem, one after another, 5.00s, 50% of fn, table orders"}},
		},
		{
			// The time two calls share is counted once
			"overlapping, with the most time first",
			caller("fn", append([]string{
				charge(101, 103), charge(101, 103), charge(102, 103), charge(103, 104), charge(103, 104),
			}, gets...)...),
			[]core.TableRow{
				{"fn: 5 calls", "DynamoDB aws GetItem, one after another, 5.00s, 50% of fn, table orders"},
				{"fn: 5 calls", "payments remote, up to 3 at once, 3.00s, 30% of fn"},
			},
		},
		{
			"calls of different segments",
			caller("fn", caller("a", gets[:3]...), caller("b", gets[2:]...)), nil,
		},
		{
			"different operations, tables and queries",
			caller("fn", slices.Concat(gets[:2], []string{
				named(`"aws":{"operation":"Query","table_name":"orders"}`),
				named(`"aws":{"operation":"GetItem","table_name":"carts"}`),
				named(`"aws":{"operation":"GetItem","table_name":"orders"}`),
				named(`"sql":{"sanitized_query":"SELECT 1"}`), named(`"sql":{"sanitized_query":"SELECT 2"}`),
			})...), nil,
		},
		{
			"the same query",
			caller("fn", slices.Repeat([]string{named(`"sql":{"sanitized_query":"SELECT 1"}`)}, 5)...),
			[]core.TableRow{{"fn: 5 calls", "call, up to 5 at once, 1.00s, 10% of fn, SELECT 1"}},
		},
		{
			// Whether the call still running overlaps the others is not known
			"one still running",
			caller("fn", append([]string{`{"name":"payments","namespace":"remote","start_time":101,"in_progress":true}`},
				charge(101, 102), charge(102, 103), charge(103, 104), charge(104, 105))...),
			[]core.TableRow{{"fn: 5 calls", "payments remote, 4.00s, 40% of fn"}},
		},
		{
			// Only the time while the caller ran is a part of its time
			"calls that outlast their caller",
			caller("fn", charge(105, 106), charge(106, 107), charge(107, 108), charge(108, 109), charge(109, 120)),
			[]core.TableRow{{"fn: 5 calls", "payments remote, one after another, 15.00s, 50% of fn"}},
		},
		{
			"caller without an end",
			`{"id":"fn","name":"fn","start_time":100,"in_progress":true,"subsegments":[` + strings.Join(gets, ",") + `]}`,
			[]core.TableRow{{"fn: 5 calls", "DynamoDB aws GetItem, one after another, 5.00s, table orders"}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertRows(t, newSegmentTree([]types.Segment{segmentOf("s1", test.trace)}).repeatedCallRows(), test.want)
		})
	}
}
