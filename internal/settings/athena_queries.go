package settings

import "path/filepath"

const athenaQueriesFileName = "athena-queries.json"

// AthenaQuery is an Athena query with the data source and database it was
// written for. It is named if the user has saved it to use again.
type AthenaQuery struct {
	Name     string `json:"name,omitempty"`
	Query    string `json:"query"`
	Catalog  string `json:"catalog,omitempty"`
	Database string `json:"database,omitempty"`
}

// AthenaQueries are the Athena queries kept between runs. They have a file of
// their own, as each page writes all that is in its file.
type AthenaQueries struct {
	// Last is the query that was run last, which is put back in the query form
	Last AthenaQuery `json:"last,omitzero"`
	// OutputBucket is the S3 bucket the query run last wrote its results to,
	// which is empty for the location of its workgroup
	OutputBucket string        `json:"outputBucket,omitempty"`
	Saved        []AthenaQuery `json:"saved,omitempty"`
}

// AthenaQueriesPath is where the Athena queries are kept, next to the settings
// file. It is empty if there is no settings file, in which case they are not
// kept.
func AthenaQueriesPath(settingsPath string) string {
	if settingsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(settingsPath), athenaQueriesFileName)
}

// LoadAthenaQueries reads the queries file, which gives no queries and no error
// if it does not exist, and no queries and the error if it can't be read.
func LoadAthenaQueries(path string) (AthenaQueries, error) {
	var loaded AthenaQueries
	if err := readJSON(path, "Athena queries", &loaded); err != nil {
		return AthenaQueries{}, err
	}
	return loaded, nil
}

// SaveAthenaQueries writes the queries file, in the same way as the settings
func SaveAthenaQueries(path string, queries AthenaQueries) error {
	return writeJSON(path, "Athena queries", queries)
}
