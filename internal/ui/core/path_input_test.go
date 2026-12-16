package core

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCompletePath(t *testing.T) {
	var home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, dir := range []string{"docs", ".config"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"data.csv", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(home, file), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var sep = string(filepath.Separator)

	for text, want := range map[string][]string{
		"~":                        {"~" + sep},
		"~" + sep:                  {"~" + sep + "data.csv", "~" + sep + "docs" + sep, "~" + sep + "notes.txt"},
		"~" + sep + "d":            {"~" + sep + "data.csv", "~" + sep + "docs" + sep},
		"~" + sep + ".":            {"~" + sep + ".config" + sep},
		home + sep + "no":          {home + sep + "notes.txt"},
		home + sep + "notes.txt":   nil,
		home + sep + "none" + sep:  nil,
		home + sep + "docs" + sep:  nil,
		home + sep + "nothing.txt": nil,
	} {
		if got := completePath(text); !slices.Equal(got, want) {
			t.Errorf("completePath(%q) = %v, want %v", text, got, want)
		}
	}
}
