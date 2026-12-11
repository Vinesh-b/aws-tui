package xray

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"aws-tui/internal/ui/core"
)

// sdkInfoKey is the key of the aws block of a segment that names the X-Ray SDK
// that sent it, which is left out as it says nothing of the request
const sdkInfoKey = "xray"

// dataValue is a value of a segment as text: a string as it is, and anything
// else as json, which the preview of the details shows formatted
func dataValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	var encoded, err = json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

// keyedRows are the values in the order of their keys, each labelled by its
// key
func keyedRows(values map[string]any, label func(key string) string) []core.TableRow {
	var rows []core.TableRow
	for _, key := range slices.Sorted(maps.Keys(values)) {
		rows = append(rows, core.TableRow{label(key), dataValue(values[key])})
	}
	return rows
}

// awsRows are the fields of the aws block of a segment, without the one that
// names the X-Ray SDK
func awsRows(document *segmentDocument, label func(key string) string) []core.TableRow {
	var fields = maps.Clone(document.Aws)
	delete(fields, sdkInfoKey)
	return keyedRows(fields, label)
}

// segmentDataSections are the HTTP request, whose status is shown with the
// segment, the SQL query, annotations, metadata
// and aws block of one segment, each labelled by its key alone
func segmentDataSections(document *segmentDocument) []core.TableRow {
	var key = func(key string) string { return key }

	var request = document.Http.Request
	var http []core.TableRow
	for _, row := range []core.TableRow{
		{"Method", request.Method},
		{"URL", request.Url},
		{"Client IP", request.ClientIp},
	} {
		if row[1] != "" {
			http = append(http, row)
		}
	}

	var sql []core.TableRow
	if document.Sql.SanitizedQuery != "" {
		sql = []core.TableRow{{"Query", document.Sql.SanitizedQuery}}
		if document.Sql.DatabaseType != "" {
			sql = append(sql, core.TableRow{"Database", document.Sql.DatabaseType})
		}
		if document.Sql.Url != "" {
			sql = append(sql, core.TableRow{"URL", document.Sql.Url})
		}
	}

	return slices.Concat(
		core.DetailsSection("HTTP", http...),
		core.DetailsSection("SQL", sql...),
		core.DetailsSection("Annotations", keyedRows(document.Annotations, key)...),
		core.DetailsSection("Metadata", keyedRows(document.Metadata, key)...),
		core.DetailsSection("AWS", awsRows(document, key)...),
	)
}

// dataLabel names a value of a segment by the segment and the key
func dataLabel(document *segmentDocument, key string) string {
	return document.Name + ": " + key
}

// httpCall is the request of a segment, which is the one it handled for a
// segment and the one it made for a subsegment, and is empty without one
func httpCall(document *segmentDocument) string {
	var request = document.Http.Request
	var parts []string
	for _, part := range []string{request.Method, request.Url, core.FormatOptionalInt(document.Http.Response.Status)} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, " ")
}

// sqlQuery is the query of a segment that called a database, with the kind of
// database, and is empty without one
func sqlQuery(document *segmentDocument) string {
	var sql = document.Sql
	switch {
	case sql.SanitizedQuery == "":
		return ""
	case sql.DatabaseType == "":
		return sql.SanitizedQuery
	}
	return sql.DatabaseType + ": " + sql.SanitizedQuery
}

// dataSections are the annotations, metadata, aws blocks, HTTP requests and SQL
// queries of the segments, in the order the segments are shown. Annotations and the
// fields of the aws blocks have a row each, and the metadata a row for each
// namespace.
func (inst segmentTree) dataSections() []core.TableRow {
	var annotations, metadata, awsFields, requests, queries []core.TableRow
	inst.walk(func(document *segmentDocument, depth int) {
		var label = func(key string) string { return dataLabel(document, key) }
		annotations = append(annotations, keyedRows(document.Annotations, label)...)
		metadata = append(metadata, keyedRows(document.Metadata, label)...)
		awsFields = append(awsFields, awsRows(document, label)...)
		if call := httpCall(document); call != "" {
			requests = append(requests, core.TableRow{document.Name, call})
		}
		if query := sqlQuery(document); query != "" {
			queries = append(queries, core.TableRow{document.Name, query})
		}
	})

	return slices.Concat(
		core.DetailsSection("Annotations", annotations...),
		core.DetailsSection("Metadata", metadata...),
		core.DetailsSection("AWS", awsFields...),
		core.DetailsSection("HTTP", requests...),
		core.DetailsSection("SQL", queries...),
	)
}
