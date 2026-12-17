package settings

import "path/filepath"

const dynamoDBSearchesFileName = "dynamodb-searches.json"

// DynamoDBFilter is a condition on one attribute of a search. The type and the
// condition are the codes of the choices in the search form.
type DynamoDBFilter struct {
	Attribute string `json:"attribute"`
	Type      string `json:"type"`
	Condition string `json:"condition"`
	Value     string `json:"value,omitempty"`
	// Value2 is the second value of between
	Value2 string `json:"value2,omitempty"`
}

// DynamoDBSearch is a search of a DynamoDB table as it is entered in the search
// form: a query when it has a key, and a scan otherwise. It is named if the
// user has saved it to use again.
type DynamoDBSearch struct {
	Name string `json:"name,omitempty"`
	// Index is the index to search, empty for the table
	Index string `json:"index,omitempty"`
	Key   string `json:"key,omitempty"`
	// SortCondition compares the sort key with the values, of which SortValue2
	// is the second of between
	SortCondition string           `json:"sortCondition,omitempty"`
	SortValue     string           `json:"sortValue,omitempty"`
	SortValue2    string           `json:"sortValue2,omitempty"`
	Filters       []DynamoDBFilter `json:"filters,omitempty"`
	// Attributes are the attributes to show, as they are entered
	Attributes string `json:"attributes,omitempty"`
	StrongRead bool   `json:"strongRead,omitempty"`
	Descending bool   `json:"descending,omitempty"`
}

// DynamoDBSearches are the searches kept between runs, by the name of their
// table. Tables with the same name in other accounts and regions share them.
type DynamoDBSearches struct {
	Tables map[string][]DynamoDBSearch `json:"tables,omitempty"`
}

// DynamoDBSearchesPath is where the searches are kept, next to the settings
// file. It is empty if there is no settings file, in which case they are not
// kept.
func DynamoDBSearchesPath(settingsPath string) string {
	if settingsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(settingsPath), dynamoDBSearchesFileName)
}

// LoadDynamoDBSearches reads the searches file, which gives no searches and no
// error if it does not exist, and no searches and the error if it can't be read.
func LoadDynamoDBSearches(path string) (DynamoDBSearches, error) {
	var loaded DynamoDBSearches
	if err := readJSON(path, "DynamoDB searches", &loaded); err != nil {
		return DynamoDBSearches{}, err
	}
	return loaded, nil
}

// SaveDynamoDBSearches writes the searches file, in the same way as the settings
func SaveDynamoDBSearches(path string, searches DynamoDBSearches) error {
	return writeJSON(path, "DynamoDB searches", searches)
}
