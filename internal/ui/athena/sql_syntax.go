package athena

import (
	"slices"
	"strings"
	"unicode"

	"aws-tui/internal/ui/core"

	"github.com/gdamore/tcell/v2"
)

type sqlTokenKind int

const (
	sqlKeyword sqlTokenKind = iota
	sqlFunction
	// sqlQuotedName is a name in quotes, such as "orders" or, in DDL, `orders`
	sqlQuotedName
	sqlString
	sqlNumber
	sqlComment
)

// The colours are those of the Logs Insights queries
var sqlTokenColours = map[sqlTokenKind]tcell.Color{
	sqlKeyword:    tcell.NewHexColor(0xC678DD),
	sqlFunction:   tcell.NewHexColor(0x61AFEF),
	sqlQuotedName: tcell.NewHexColor(0xE5C07B),
	sqlString:     tcell.NewHexColor(0x98C379),
	sqlNumber:     tcell.NewHexColor(0xD19A66),
	sqlComment:    tcell.NewHexColor(0x7F848E),
}

// sqlStatements are the keywords a statement starts with
var sqlStatements = []string{
	"SELECT", "WITH", "SHOW", "DESCRIBE", "EXPLAIN", "INSERT", "CREATE", "ALTER", "DROP", "UPDATE", "DELETE",
	"MERGE", "MSCK", "UNLOAD", "VACUUM", "OPTIMIZE", "PREPARE", "EXECUTE", "DEALLOCATE",
}

// sqlKeywords are the other keywords, in the order they are suggested
var sqlKeywords = []string{
	"FROM", "WHERE", "AND", "OR", "NOT", "JOIN", "ON", "GROUP", "ORDER", "BY", "LIMIT", "AS", "IN", "IS", "NULL",
	"LIKE", "BETWEEN", "HAVING", "DISTINCT", "DESC", "ASC", "LEFT", "RIGHT", "INNER", "OUTER", "FULL", "CROSS",
	"CASE", "WHEN", "THEN", "ELSE", "END", "UNION", "ALL", "ANY", "EXCEPT", "INTERSECT", "EXISTS", "OFFSET", "FETCH",
	"FIRST", "LAST", "NULLS", "USING", "NATURAL", "LATERAL", "UNNEST", "ORDINALITY", "TABLESAMPLE", "OVER",
	"PARTITION", "WINDOW", "ROWS", "RANGE", "PRECEDING", "FOLLOWING", "UNBOUNDED", "CURRENT", "ROW", "FILTER",
	"WITHIN", "ROLLUP", "CUBE", "GROUPING", "SETS", "QUALIFY", "ESCAPE", "TRUE", "FALSE", "INTERVAL", "AT", "ZONE",
	"INTO", "VALUES", "SET", "MATCHED", "TABLE", "TABLES", "VIEW", "VIEWS", "DATABASE", "DATABASES", "SCHEMA",
	"SCHEMAS", "COLUMNS", "PARTITIONS", "PARTITIONED", "CLUSTERED", "BUCKETS", "EXTERNAL", "REPLACE", "IF", "ADD",
	"RENAME", "TO", "LOCATION", "STORED", "FORMAT", "DELIMITED", "FIELDS", "TERMINATED", "SERDE", "SERDEPROPERTIES",
	"TBLPROPERTIES", "COMMENT", "REPAIR", "ANALYZE", "RECURSIVE", "DATE", "TIMESTAMP", "TIME", "VARCHAR", "CHAR",
	"STRING", "BIGINT", "INTEGER", "INT", "SMALLINT", "TINYINT", "DOUBLE", "FLOAT", "REAL", "DECIMAL", "BOOLEAN",
	"VARBINARY", "STRUCT",
}

// sqlFunctions are the functions that are suggested. Any other name before a
// bracket is coloured as one too.
var sqlFunctions = []string{
	"count", "sum", "avg", "min", "max", "approx_distinct", "approx_percentile", "array_agg", "arbitrary", "count_if",
	"max_by", "min_by", "stddev", "variance", "coalesce", "nullif", "if", "cast", "try_cast", "try", "typeof",
	"concat", "lower", "upper", "trim", "ltrim", "rtrim", "substr", "length", "replace", "split", "split_part",
	"strpos", "reverse", "lpad", "rpad", "regexp_like", "regexp_extract", "regexp_extract_all", "regexp_replace",
	"abs", "ceil", "floor", "round", "mod", "power", "sqrt", "greatest", "least", "now", "current_date",
	"current_timestamp", "date", "date_trunc", "date_add", "date_diff", "date_format", "date_parse", "day", "month",
	"year", "hour", "minute", "extract", "from_unixtime", "to_unixtime", "from_iso8601_timestamp",
	"from_iso8601_date", "to_iso8601", "json_extract", "json_extract_scalar", "json_parse", "json_format",
	"cardinality", "contains", "element_at", "array_join", "array_distinct", "map_keys", "map_values", "transform",
	"row_number", "rank", "dense_rank", "lag", "lead", "first_value", "last_value", "url_extract_host",
	"url_extract_path", "url_extract_parameter",
}

// sqlSpan covers the runes [start, end) of a line
type sqlSpan struct {
	start, end int
	kind       sqlTokenKind
}

func isSqlWordRune(c rune) bool {
	return c == '_' || unicode.IsLetter(c) || unicode.IsDigit(c)
}

func isSqlKeyword(word string) bool {
	var upper = strings.ToUpper(word)
	return slices.Contains(sqlKeywords, upper) || slices.Contains(sqlStatements, upper)
}

// lexSqlLine tokenises one line of SQL. As a line is all it is given, a comment
// or string that goes on over more lines is only found on its first. A name
// after a dot is a column or table, whatever keyword it is the same as.
func lexSqlLine(line []rune) []sqlSpan {
	var spans []sqlSpan
	var length = len(line)
	var afterDot = false

	// A quote is written twice inside quotes
	var scanQuoted = func(start int, quote rune) int {
		for end := start + 1; end < length; end++ {
			if line[end] != quote {
				continue
			}
			if end+1 < length && line[end+1] == quote {
				end++
				continue
			}
			return end + 1
		}
		return length
	}

	for i := 0; i < length; {
		var c = line[i]
		var end = i + 1
		var dotted = afterDot
		afterDot = false

		switch {
		case c == '-' && i+1 < length && line[i+1] == '-':
			return append(spans, sqlSpan{i, length, sqlComment})
		case c == '/' && i+1 < length && line[i+1] == '*':
			end = length
			for at := i + 2; at+1 < length; at++ {
				if line[at] == '*' && line[at+1] == '/' {
					end = at + 2
					break
				}
			}
			spans = append(spans, sqlSpan{i, end, sqlComment})
		case c == '\'':
			end = scanQuoted(i, c)
			spans = append(spans, sqlSpan{i, end, sqlString})
		case c == '"' || c == '`':
			end = scanQuoted(i, c)
			spans = append(spans, sqlSpan{i, end, sqlQuotedName})
		case unicode.IsDigit(c):
			for end < length && (isSqlWordRune(line[end]) || line[end] == '.') {
				end++
			}
			spans = append(spans, sqlSpan{i, end, sqlNumber})
		case isSqlWordRune(c):
			for end < length && isSqlWordRune(line[end]) {
				end++
			}
			if dotted {
				break
			}
			var word = string(line[i:end])
			var next = end
			for next < length && line[next] == ' ' {
				next++
			}
			var called = next < length && line[next] == '('

			switch {
			case called && slices.Contains(sqlFunctions, strings.ToLower(word)):
				spans = append(spans, sqlSpan{i, end, sqlFunction})
			case isSqlKeyword(word):
				spans = append(spans, sqlSpan{i, end, sqlKeyword})
			case called:
				spans = append(spans, sqlSpan{i, end, sqlFunction})
			}
		case c == '.':
			afterDot = true
		}
		i = end
	}

	return spans
}

// lexSqlSpans colours a line of SQL
func lexSqlSpans(line []rune) []core.SyntaxSpan {
	var tokens = lexSqlLine(line)
	var spans = make([]core.SyntaxSpan, 0, len(tokens))
	for _, token := range tokens {
		spans = append(spans, core.SyntaxSpan{Start: token.start, End: token.end, Colour: sqlTokenColours[token.kind]})
	}
	return spans
}
