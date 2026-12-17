package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDynamoDBSearchesPath__IsNextToTheSettingsFile(t *testing.T) {
	var got = DynamoDBSearchesPath(filepath.Join("config", "aws-tui", "settings.json"))
	if got != filepath.Join("config", "aws-tui", "dynamodb-searches.json") {
		t.Errorf("DynamoDBSearchesPath = %q", got)
	}
	if got := DynamoDBSearchesPath(""); got != "" {
		t.Errorf("DynamoDBSearchesPath without settings = %q, want none", got)
	}
}

func TestSaveDynamoDBSearches__ThenLoadGivesTheSameSearches(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "a", "dynamodb-searches.json")
	var searches = DynamoDBSearches{Tables: map[string][]DynamoDBSearch{"users": {{
		Name: "recent", Index: "byTeam", Key: "dev", SortCondition: "between", SortValue: "1", SortValue2: "5",
		Filters:    []DynamoDBFilter{{Attribute: "age", Type: "number", Condition: "between", Value: "18", Value2: "30"}},
		Attributes: "id,age", StrongRead: true, Descending: true,
	}}}}

	if err := SaveDynamoDBSearches(path, searches); err != nil {
		t.Fatal(err)
	}
	var loaded, err = LoadDynamoDBSearches(path)

	if err != nil || !reflect.DeepEqual(loaded, searches) {
		t.Errorf("LoadDynamoDBSearches = %+v, %v, want %+v", loaded, err, searches)
	}
}

func TestLoadDynamoDBSearches__MissingFileGivesNoneAndAnUnreadableOneIsReported(t *testing.T) {
	var path = filepath.Join(t.TempDir(), "dynamodb-searches.json")
	if loaded, err := LoadDynamoDBSearches(path); err != nil || !reflect.DeepEqual(loaded, DynamoDBSearches{}) {
		t.Errorf("missing file = %+v, %v, want none and no error", loaded, err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	var loaded, err = LoadDynamoDBSearches(path)

	if err == nil || !strings.Contains(err.Error(), path) || !reflect.DeepEqual(loaded, DynamoDBSearches{}) {
		t.Errorf("unreadable file = %+v, %v, want none and an error that names the file", loaded, err)
	}
}
