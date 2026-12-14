package athena

import (
	"slices"
	"strings"
	"unicode"
)

// sqlNames are the names to suggest in a query besides those of SQL
type sqlNames struct {
	tables    []string
	databases []string
	// columns are those of the tables in the query
	columns []string
}

// sqlClauses are the keywords that say what the names after them are
var sqlClauses = []string{
	"SELECT", "FROM", "JOIN", "WHERE", "ON", "USING", "GROUP", "ORDER", "HAVING", "SET", "VALUES", "LIMIT",
	"INTO", "TABLE", "VIEW", "UPDATE", "DESCRIBE", "PARTITION",
}

// sqlTableClauses are those that are followed by tables
var sqlTableClauses = []string{"FROM", "JOIN", "INTO", "TABLE", "VIEW", "UPDATE", "DESCRIBE"}

// sqlBeforeTable are the keywords that can come where a table does
var sqlBeforeTable = []string{"SELECT", "UNNEST", "LATERAL", "IF", "NOT", "EXISTS"}

// isPlainName is whether the name can be written without quotes
func isPlainName(name string) bool {
	if name == "" || unicode.IsDigit([]rune(name)[0]) || isSqlKeyword(name) {
		return false
	}
	return !strings.ContainsFunc(name, func(c rune) bool { return !isSqlWordRune(c) })
}

func plainNames(names []string) []string {
	var plain []string
	for _, name := range names {
		if isPlainName(name) {
			plain = append(plain, name)
		}
	}
	return plain
}

// matchCase writes what is to be added to the word as the word is written,
// which is in capitals if the word is
func matchCase(word string, added string) string {
	if strings.ToUpper(word) == word {
		return strings.ToUpper(added)
	}
	return strings.ToLower(added)
}

// sqlCandidates are the names that can come next. Those of SQL are written in
// the case of the word that is typed, and the others as they are.
type sqlCandidates struct {
	names []string
	ofSql bool
}

// completeWord is what to add to the word to make it the first of the
// candidates it starts, which is nothing if it already is one of them
func completeWord(word string, candidates []sqlCandidates) string {
	var match = ""
	for _, list := range candidates {
		for _, candidate := range list.names {
			if strings.EqualFold(candidate, word) {
				return ""
			}
			if match != "" || len(candidate) <= len(word) || !strings.EqualFold(candidate[:len(word)], word) {
				continue
			}
			match = candidate[len(word):]
			if list.ofSql {
				match = matchCase(word, match)
			}
		}
	}
	return match
}

// sqlClauseOf is the clause the end of the text is in, and whether a table
// comes next in it, as it does after FROM and after a comma in its tables
func sqlClauseOf(text string) (clause string, tableNext bool) {
	var words = strings.FieldsFunc(text, func(c rune) bool { return !isSqlWordRune(c) })
	for _, word := range slices.Backward(words) {
		if upper := strings.ToUpper(word); slices.Contains(sqlClauses, upper) {
			clause = upper
			break
		}
	}
	if !slices.Contains(sqlTableClauses, clause) {
		return clause, false
	}
	var trimmed = strings.TrimSpace(text)
	return clause, strings.HasSuffix(trimmed, ",") || strings.EqualFold(words[len(words)-1], clause)
}

// sqlCode is the text with its strings, quoted names and comments blanked out,
// so that the words in them are not taken for SQL. A quoted name leaves a word,
// as it stands for one.
func sqlCode(text string) string {
	var lines = strings.Split(text, "\n")
	for idx, line := range lines {
		var runes = []rune(line)
		for _, span := range lexSqlLine(runes) {
			var blank = ' '
			switch span.kind {
			case sqlQuotedName:
				blank = '_'
			case sqlString, sqlComment:
			default:
				continue
			}
			for at := span.start; at < span.end; at++ {
				runes[at] = blank
			}
		}
		lines[idx] = string(runes)
	}
	return strings.Join(lines, "\n")
}

// completeSql is what to add to the word being typed at the end of before, the
// query up to the cursor, or nothing. Where a table comes next it suggests
// those and the databases, at the start of a statement what one can start
// with, and elsewhere columns, keywords and functions. Nothing is suggested in
// a string or comment, or for a word that is already complete.
func completeSql(before string, names sqlNames) string {
	var line = []rune(before[strings.LastIndex(before, "\n")+1:])
	if len(line) == 0 {
		return ""
	}

	// The token the cursor is in, if it is not a word
	if spans := lexSqlLine(line); len(spans) > 0 {
		var last = spans[len(spans)-1]
		if last.end == len(line) {
			switch last.kind {
			case sqlQuotedName:
				return completeQuotedName(before, line[last.start:], names)
			case sqlString, sqlComment, sqlNumber:
				return ""
			}
		}
	}

	var start = len(line)
	for start > 0 && isSqlWordRune(line[start-1]) {
		start--
	}
	var word = string(line[start:])
	if word == "" {
		return ""
	}

	var code = sqlCode(strings.TrimSuffix(before, word))
	code = code[strings.LastIndex(code, ";")+1:]
	var clause, tableNext = sqlClauseOf(code)
	var trimmed = strings.TrimRight(code, " \n\t")
	var tables = sqlCandidates{names: plainNames(names.tables)}
	var columns = sqlCandidates{names: plainNames(names.columns)}
	var databases = sqlCandidates{names: plainNames(names.databases)}
	var keywords = sqlCandidates{sqlKeywords, true}
	var statements = sqlCandidates{sqlStatements, true}
	var functions = sqlCandidates{sqlFunctions, true}

	switch {
	case strings.HasSuffix(code, "."):
		// The table of a database, or the column of a table
		if slices.Contains(sqlTableClauses, clause) {
			return completeWord(word, []sqlCandidates{tables})
		}
		return completeWord(word, []sqlCandidates{columns})
	case trimmed == "":
		return completeWord(word, []sqlCandidates{statements})
	case tableNext:
		return completeWord(word, []sqlCandidates{tables, databases, {sqlBeforeTable, true}})
	case slices.Contains(sqlTableClauses, clause):
		// After a table comes what is done with it
		return completeWord(word, []sqlCandidates{keywords, statements, columns})
	case endsWithWord(trimmed, "GROUP", "ORDER", "PARTITION"):
		return completeWord(word, []sqlCandidates{{[]string{"BY"}, true}})
	default:
		return completeWord(word, []sqlCandidates{columns, keywords, functions, statements, tables})
	}
}

func endsWithWord(text string, words ...string) bool {
	var start = strings.LastIndexFunc(text, func(c rune) bool { return !isSqlWordRune(c) }) + 1
	return slices.Contains(words, strings.ToUpper(text[start:]))
}

// completeQuotedName completes the name after an opening quote, with its
// closing quote. Names that need quotes are suggested here as well.
func completeQuotedName(before string, quoted []rune, names sqlNames) string {
	var quote = string(quoted[0])
	var word = string(quoted[1:])
	// A quote in it is the closing one, or one that is part of the name
	if word == "" || strings.Contains(word, quote) {
		return ""
	}

	var lists = [][]string{names.columns, names.tables}
	var clause, _ = sqlClauseOf(sqlCode(strings.TrimSuffix(before, string(quoted))))
	if slices.Contains(sqlTableClauses, clause) {
		lists = [][]string{names.tables, names.databases}
	}
	for _, list := range lists {
		for _, name := range list {
			if strings.Contains(name, quote) || len(name) < len(word) || !strings.EqualFold(name[:len(word)], word) {
				continue
			}
			return name[len(word):] + quote
		}
	}
	return ""
}
