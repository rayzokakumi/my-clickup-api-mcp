package cache

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type MemberInfo struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
}

type SpaceInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ListInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	FolderName string `json:"folder_name,omitempty"`
	FolderID   string `json:"folder_id,omitempty"`
	SpaceName  string `json:"space_name,omitempty"`
	SpaceID    string `json:"space_id,omitempty"`
}

type TeamInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type TagInfo struct {
	Name      string `json:"name"`
	SpaceID   string `json:"space_id"`
	SpaceName string `json:"space_name"`
	TagFg     string `json:"tag_fg,omitempty"`
	TagBg     string `json:"tag_bg,omitempty"`
}

type WorkspaceCache struct {
	LastUpdated time.Time    `json:"last_updated"`
	Teams       []TeamInfo   `json:"teams"`
	Members     []MemberInfo `json:"members"`
	Spaces      []SpaceInfo  `json:"spaces"`
	Lists       []ListInfo   `json:"lists"`
	Tags        []TagInfo    `json:"tags,omitempty"`
}

type Config struct {
	Token string `json:"token"`
}

var (
	cacheMu sync.RWMutex
)

// Dir returns ~/.clickup-mcp, creating it if needed.
func Dir() (string, error) {
	return getCacheDir()
}

func getCacheDir() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(homeDir, ".clickup-mcp")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return dir, nil
}

func getCacheFilePath() (string, error) {
	dir, err := getCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "cache.json"), nil
}

func getConfigFilePath() (string, error) {
	dir, err := getCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func LoadConfigToken() string {
	path, err := getConfigFilePath()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ""
	}
	return strings.TrimSpace(cfg.Token)
}

func SaveConfigToken(token string) error {
	path, err := getConfigFilePath()
	if err != nil {
		return err
	}
	cfg := Config{Token: strings.TrimSpace(token)}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func LoadCache() (*WorkspaceCache, error) {
	cacheMu.RLock()
	defer cacheMu.RUnlock()

	filePath, err := getCacheFilePath()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var cache WorkspaceCache
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil, err
	}
	return &cache, nil
}

func SaveCache(cache *WorkspaceCache) error {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	filePath, err := getCacheFilePath()
	if err != nil {
		return err
	}

	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(filePath, data, 0644)
}

// ListResolveError is returned when a list name matches no cached list (Candidates empty)
// or more than one cached list (Candidates holds every match).
type ListResolveError struct {
	Input      string
	Candidates []ListInfo
}

func (e *ListResolveError) NotFound() bool {
	return len(e.Candidates) == 0
}

func (e *ListResolveError) Error() string {
	if e.NotFound() {
		return fmt.Sprintf("list %q not found in cache; check clickup_cache_status or pass the numeric list ID", e.Input)
	}
	var names []string
	for _, l := range e.Candidates {
		names = append(names, fmt.Sprintf("%s (ID: %s)", l.Path(), l.ID))
	}
	return fmt.Sprintf("list %q is ambiguous, it matches: %s. Use the full list name or the list ID", e.Input, strings.Join(names, "; "))
}

// Path returns the list name prefixed with its space and folder, e.g. "Engineering / Sprint / Development".
func (l ListInfo) Path() string {
	parts := []string{}
	for _, p := range []string{l.SpaceName, l.FolderName, l.Name} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " / ")
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ResolveListID maps a list name or ID to a list ID. An exact ID or name match wins;
// otherwise a partial name match is used only when exactly one list matches.
// Numeric input that is not cached is passed through as a raw list ID.
func ResolveListID(cache *WorkspaceCache, input string) (string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", nil
	}

	var lists []ListInfo
	if cache != nil {
		lists = cache.Lists
	}

	lower := strings.ToLower(input)
	for _, l := range lists {
		if strings.ToLower(l.ID) == lower {
			return l.ID, nil
		}
	}
	if isNumeric(input) {
		return input, nil
	}

	var exact, partial []ListInfo
	for _, l := range lists {
		name := strings.ToLower(l.Name)
		if name == lower {
			exact = append(exact, l)
		} else if strings.Contains(name, lower) {
			partial = append(partial, l)
		}
	}

	matches := exact
	if len(matches) == 0 {
		matches = partial
	}
	if len(matches) == 1 {
		return matches[0].ID, nil
	}
	return "", &ListResolveError{Input: input, Candidates: matches}
}

// ResolveAssigneeIDs maps member names or emails to user IDs. An exact username or email
// match wins; otherwise a partial username match is used only when exactly one member matches.
// Names matching nobody are returned in notFound; names matching several members in ambiguous.
func ResolveAssigneeIDs(cache *WorkspaceCache, names []string) (ids []int64, notFound []string, ambiguous map[string][]MemberInfo) {
	if len(names) == 0 {
		return nil, nil, nil
	}

	var members []MemberInfo
	if cache != nil {
		members = cache.Members
	}

	for _, name := range names {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)

		var exact, partial []MemberInfo
		for _, m := range members {
			if strings.ToLower(m.Username) == lower || strings.ToLower(m.Email) == lower {
				exact = append(exact, m)
			} else if strings.Contains(strings.ToLower(m.Username), lower) {
				partial = append(partial, m)
			}
		}

		matches := exact
		if len(matches) == 0 {
			matches = partial
		}
		switch len(matches) {
		case 0:
			notFound = append(notFound, trimmed)
		case 1:
			ids = append(ids, matches[0].ID)
		default:
			if ambiguous == nil {
				ambiguous = map[string][]MemberInfo{}
			}
			ambiguous[trimmed] = matches
		}
	}

	return ids, notFound, ambiguous
}

// AmbiguousAssigneesError describes names that matched more than one member.
func AmbiguousAssigneesError(ambiguous map[string][]MemberInfo) error {
	var parts []string
	for name, matches := range ambiguous {
		var who []string
		for _, m := range matches {
			who = append(who, fmt.Sprintf("%s <%s>", m.Username, m.Email))
		}
		parts = append(parts, fmt.Sprintf("%q matches %s", name, strings.Join(who, ", ")))
	}
	sort.Strings(parts)
	return fmt.Errorf("ambiguous assignee names: %s. Use the full name or email", strings.Join(parts, "; "))
}

func Summary(cache *WorkspaceCache) string {
	if cache == nil {
		return "Cache is empty. Call clickup_sync_cache to populate."
	}
	return fmt.Sprintf("Cached %d lists, %d members, %d spaces, %d tags (last updated: %s)",
		len(cache.Lists),
		len(cache.Members),
		len(cache.Spaces),
		len(cache.Tags),
		cache.LastUpdated.Format(time.RFC3339),
	)
}
