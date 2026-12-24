package cache

import (
	"errors"
	"testing"
)

func TestResolveListID(t *testing.T) {
	ws := &WorkspaceCache{Lists: []ListInfo{
		{ID: "100", Name: "Development", SpaceName: "Engineering"},
		{ID: "101", Name: "DevOps", SpaceName: "Engineering"},
		{ID: "200", Name: "Backlog", SpaceName: "Engineering"},
		{ID: "201", Name: "Backlog", SpaceName: "Marketing"},
		{ID: "300", Name: "Bugs", SpaceName: "Engineering"},
	}}

	cases := []struct {
		input      string
		wantID     string
		wantErr    bool
		candidates int
	}{
		{"Development", "100", false, 0},
		{"development", "100", false, 0},
		{"101", "101", false, 0},
		{"999", "999", false, 0}, // uncached numeric ID passes through
		{"Bug", "300", false, 0}, // unique partial match
		{"Dev", "", true, 2},     // Development and DevOps
		{"Backlog", "", true, 2}, // same name in two spaces
		{"Roadmap", "", true, 0}, // not found
		{"", "", false, 0},
	}

	for _, tc := range cases {
		id, err := ResolveListID(ws, tc.input)
		if id != tc.wantID {
			t.Errorf("ResolveListID(%q) id = %q, want %q", tc.input, id, tc.wantID)
		}
		if (err != nil) != tc.wantErr {
			t.Errorf("ResolveListID(%q) err = %v, wantErr %v", tc.input, err, tc.wantErr)
			continue
		}
		var re *ListResolveError
		if err != nil && (!errors.As(err, &re) || len(re.Candidates) != tc.candidates) {
			t.Errorf("ResolveListID(%q) err = %v, want %d candidates", tc.input, err, tc.candidates)
		}
	}
}

func TestResolveListIDNilCache(t *testing.T) {
	if id, err := ResolveListID(nil, "123"); id != "123" || err != nil {
		t.Errorf("numeric with nil cache = %q, %v", id, err)
	}
	var re *ListResolveError
	if _, err := ResolveListID(nil, "Development"); !errors.As(err, &re) || !re.NotFound() {
		t.Errorf("name with nil cache should be not-found, got %v", err)
	}
}

func TestResolveAssigneeIDs(t *testing.T) {
	ws := &WorkspaceCache{Members: []MemberInfo{
		{ID: 1, Username: "Alex Smith", Email: "alex@example.com"},
		{ID: 2, Username: "Alice Brown", Email: "alice@example.com"},
		{ID: 3, Username: "Jane Doe", Email: "jane@example.com"},
	}}

	ids, notFound, ambiguous := ResolveAssigneeIDs(ws, []string{"alex smith", "jane", "alice@example.com", "Bob", "Al"})
	if len(ids) != 3 || ids[0] != 1 || ids[1] != 3 || ids[2] != 2 {
		t.Errorf("ids = %v, want [1 3 2]", ids)
	}
	if len(notFound) != 1 || notFound[0] != "Bob" {
		t.Errorf("notFound = %v, want [Bob]", notFound)
	}
	if len(ambiguous) != 1 || len(ambiguous["Al"]) != 2 {
		t.Errorf("ambiguous = %v, want Al -> 2 members", ambiguous)
	}
	if err := AmbiguousAssigneesError(ambiguous); err == nil {
		t.Error("AmbiguousAssigneesError returned nil")
	}
}
