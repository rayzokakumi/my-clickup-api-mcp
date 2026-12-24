// Package docstore remembers which ClickUp Docs and pages were created by this MCP server
// and which of them the user has allowed to be edited without asking each time
// ("always edit"). It is stored in ~/.clickup-mcp/docs.json.
package docstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"my-clickup-api-mcp/internal/cache"
)

type Page struct {
	Name         string     `json:"name,omitempty"`
	CreatedByMCP bool       `json:"created_by_mcp"`
	CreatedAt    time.Time  `json:"created_at,omitempty"`
	AlwaysEdit   bool       `json:"always_edit,omitempty"`
	GrantedAt    *time.Time `json:"granted_at,omitempty"`
}

type Doc struct {
	Name         string           `json:"name,omitempty"`
	WorkspaceID  string           `json:"workspace_id,omitempty"`
	CreatedByMCP bool             `json:"created_by_mcp"`
	CreatedAt    time.Time        `json:"created_at,omitempty"`
	AlwaysEdit   bool             `json:"always_edit,omitempty"`
	GrantedAt    *time.Time       `json:"granted_at,omitempty"`
	Pages        map[string]*Page `json:"pages,omitempty"`
}

type Store struct {
	Docs map[string]*Doc `json:"docs"`
}

var mu sync.Mutex

func path() (string, error) {
	dir, err := cache.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "docs.json"), nil
}

func load() (*Store, error) {
	p, err := path()
	if err != nil {
		return nil, err
	}
	s := &Store{Docs: map[string]*Doc{}}
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", p, err)
	}
	if s.Docs == nil {
		s.Docs = map[string]*Doc{}
	}
	return s, nil
}

func save(s *Store) error {
	p, err := path()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// update loads the store, applies fn and saves it, holding the lock throughout.
func update(fn func(s *Store) error) error {
	mu.Lock()
	defer mu.Unlock()
	s, err := load()
	if err != nil {
		return err
	}
	if err := fn(s); err != nil {
		return err
	}
	return save(s)
}

func docEntry(s *Store, docID string) *Doc {
	d := s.Docs[docID]
	if d == nil {
		d = &Doc{}
		s.Docs[docID] = d
	}
	if d.Pages == nil {
		d.Pages = map[string]*Page{}
	}
	return d
}

// RecordDocCreated marks a Doc as created by this server.
func RecordDocCreated(docID, name, workspaceID string) error {
	return update(func(s *Store) error {
		d := docEntry(s, docID)
		d.Name, d.WorkspaceID, d.CreatedByMCP, d.CreatedAt = name, workspaceID, true, time.Now()
		return nil
	})
}

// RecordPageCreated marks a page as created by this server. The Doc itself may belong to someone else.
func RecordPageCreated(docID, pageID, name string) error {
	return update(func(s *Store) error {
		d := docEntry(s, docID)
		d.Pages[pageID] = &Page{Name: name, CreatedByMCP: true, CreatedAt: time.Now()}
		return nil
	})
}

// Snapshot returns a copy of the store.
func Snapshot() (*Store, error) {
	mu.Lock()
	defer mu.Unlock()
	return load()
}

// Lookup returns the record of a Doc and (if pageID is set) one of its pages; either may be nil.
func Lookup(docID, pageID string) (*Doc, *Page, error) {
	s, err := Snapshot()
	if err != nil {
		return nil, nil, err
	}
	d := s.Docs[docID]
	if d == nil {
		return nil, nil, nil
	}
	if pageID == "" {
		return d, nil, nil
	}
	return d, d.Pages[pageID], nil
}

// CanEditPageFreely reports whether a page may be edited without asking: only a page this
// server created, and only when the user turned on "always edit" for that page or for its
// Doc (which this server must also have created).
func CanEditPageFreely(docID, pageID string) (bool, error) {
	d, p, err := Lookup(docID, pageID)
	if err != nil || d == nil || p == nil || !p.CreatedByMCP {
		return false, err
	}
	return p.AlwaysEdit || (d.CreatedByMCP && d.AlwaysEdit), nil
}

// CanAddPageFreely reports whether a new page may be added to a Doc without asking:
// only a Doc this server created with "always edit" turned on.
func CanAddPageFreely(docID string) (bool, error) {
	d, _, err := Lookup(docID, "")
	if err != nil || d == nil {
		return false, err
	}
	return d.CreatedByMCP && d.AlwaysEdit, nil
}

// SetAlwaysEdit turns "always edit" on or off for a Doc (pageID empty) or one page.
// Turning it on is refused for anything this server did not create.
func SetAlwaysEdit(docID, pageID string, on bool) error {
	return update(func(s *Store) error {
		d := s.Docs[docID]
		now := time.Now()
		if pageID == "" {
			if d == nil || !d.CreatedByMCP {
				if !on {
					return nil
				}
				return fmt.Errorf("doc %s was not created by this MCP server, so \"always edit\" cannot be turned on for it; every edit needs confirmation", docID)
			}
			d.AlwaysEdit = on
			d.GrantedAt = nil
			if on {
				d.GrantedAt = &now
			}
			return nil
		}
		var p *Page
		if d != nil {
			p = d.Pages[pageID]
		}
		if p == nil || !p.CreatedByMCP {
			if !on {
				return nil
			}
			return fmt.Errorf("page %s was not created by this MCP server, so \"always edit\" cannot be turned on for it; every edit needs confirmation", pageID)
		}
		p.AlwaysEdit = on
		p.GrantedAt = nil
		if on {
			p.GrantedAt = &now
		}
		return nil
	})
}

// SortedDocIDs returns the store's Doc IDs, newest first.
func (s *Store) SortedDocIDs() []string {
	ids := make([]string, 0, len(s.Docs))
	for id := range s.Docs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := s.Docs[ids[i]], s.Docs[ids[j]]
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		return ids[i] < ids[j]
	})
	return ids
}
