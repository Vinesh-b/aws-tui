package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAthenaQueriesPath__IsNextToTheSettingsFileAndNotThatOfInsights(t *testing.T) {
	var settingsPath = filepath.Join("config", "aws-tui", "settings.json")

	var got = AthenaQueriesPath(settingsPath)

	if got != filepath.Join("config", "aws-tui", "athena-queries.json") || got == QueriesPath(settingsPath) {
		t.Errorf("AthenaQueriesPath = %q", got)
	}
	if got := AthenaQueriesPath(""); got != "" {
		t.Errorf("AthenaQueriesPath without settings = %q, want none", got)
	}
}

func TestSaveAthenaQueries__ThenLoadGivesTheSameQueries(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "a", "athena-queries.json")
	var queries = AthenaQueries{
		Last:         AthenaQuery{Query: "SELECT 1", Catalog: "AwsDataCatalog", Database: "sales"},
		OutputBucket: "results",
		Saved:        []AthenaQuery{{Name: "orders", Query: "SELECT *\nFROM orders", Catalog: "AwsDataCatalog", Database: "sales"}},
	}

	if err := SaveAthenaQueries(path, queries); err != nil {
		t.Fatal(err)
	}
	var loaded, err = LoadAthenaQueries(path)

	if err != nil || !reflect.DeepEqual(loaded, queries) {
		t.Errorf("LoadAthenaQueries = %+v, %v, want %+v", loaded, err, queries)
	}
}

func TestLoadAthenaQueries__MissingFileGivesNoQueriesAndAnUnreadableOneIsReported(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "athena-queries.json")
	if loaded, err := LoadAthenaQueries(path); err != nil || !reflect.DeepEqual(loaded, AthenaQueries{}) {
		t.Errorf("missing file = %+v, %v, want none and no error", loaded, err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	var loaded, err = LoadAthenaQueries(path)

	if err == nil || !strings.Contains(err.Error(), path) || !reflect.DeepEqual(loaded, AthenaQueries{}) {
		t.Errorf("unreadable file = %+v, %v, want none and an error that names the file", loaded, err)
	}
}
