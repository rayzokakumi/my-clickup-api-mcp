package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"my-clickup-api-mcp/internal/cache"
	"my-clickup-api-mcp/internal/clickup"
	"my-clickup-api-mcp/internal/docstore"
)

type fakePage struct {
	Name, SubTitle, Content string
}

// fakeDocs is a minimal ClickUp v3 Docs API.
type fakeDocs struct {
	mu      sync.Mutex
	pages   map[string]*fakePage // "doc/page" -> page
	docs    map[string]string    // doc -> name
	listing map[string]any       // doc -> page listing override
	writes  []string             // "METHOD path body"
	nextID  int
}

func (f *fakeDocs) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // workspaces/{ws}/docs/...
	if len(parts) < 3 || parts[0] != "workspaces" || parts[2] != "docs" {
		http.NotFound(w, r)
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	if r.Method != http.MethodGet {
		b, _ := json.Marshal(body)
		f.writes = append(f.writes, r.Method+" "+r.URL.Path+" "+string(b))
	}
	rest := parts[3:]
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case r.Method == http.MethodPost && len(rest) == 0:
		f.nextID++
		id := "doc" + string(rune('0'+f.nextID))
		f.docs[id] = body["name"].(string)
		reply(map[string]any{"id": id, "name": body["name"]})
	case r.Method == http.MethodGet && len(rest) == 2 && rest[1] == "page_listing":
		if l, ok := f.listing[rest[0]]; ok {
			reply(l)
			return
		}
		var pages []any
		for key, p := range f.pages {
			if strings.HasPrefix(key, rest[0]+"/") {
				pages = append(pages, map[string]any{"id": strings.TrimPrefix(key, rest[0]+"/"), "name": p.Name})
			}
		}
		reply(pages)
	case r.Method == http.MethodGet && len(rest) == 1:
		name, ok := f.docs[rest[0]]
		if !ok {
			http.NotFound(w, r)
			return
		}
		reply(map[string]any{"id": rest[0], "name": name, "public": false})
	case r.Method == http.MethodPost && len(rest) == 2 && rest[1] == "pages":
		f.nextID++
		id := "page" + string(rune('0'+f.nextID))
		p := &fakePage{}
		p.Name, _ = body["name"].(string)
		p.Content, _ = body["content"].(string)
		f.pages[rest[0]+"/"+id] = p
		reply(map[string]any{"id": id, "doc_id": rest[0], "name": p.Name})
	case len(rest) == 3 && rest[1] == "pages":
		p, ok := f.pages[rest[0]+"/"+rest[2]]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPut {
			if v, ok := body["name"].(string); ok {
				p.Name = v
			}
			if v, ok := body["content"].(string); ok {
				switch body["content_edit_mode"] {
				case "append":
					p.Content += v
				case "prepend":
					p.Content = v + p.Content
				default:
					p.Content = v
				}
			}
			reply(map[string]any{})
			return
		}
		reply(map[string]any{"id": rest[2], "name": p.Name, "sub_title": p.SubTitle, "content": p.Content})
	default:
		http.NotFound(w, r)
	}
}

func setupDocs(t *testing.T) *fakeDocs {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	if err := cache.SaveCache(&cache.WorkspaceCache{
		Teams: []cache.TeamInfo{{ID: "9000", Name: "Test"}},
		Lists: []cache.ListInfo{{ID: "100", Name: "Development", SpaceName: "Engineering", SpaceID: "1", FolderName: "Sprint", FolderID: "50"}},
	}); err != nil {
		t.Fatal(err)
	}
	f := &fakeDocs{pages: map[string]*fakePage{}, docs: map[string]string{"theirdoc": "Team handbook"}}
	f.pages["theirdoc/theirpage"] = &fakePage{Name: "Intro", Content: "line 1\nline 2\nline 3\n"}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	clientMu.Lock()
	cachedClient = clickup.NewClientWithBaseURLs("pk_test", srv.URL, srv.URL)
	clientMu.Unlock()
	t.Cleanup(func() {
		clientMu.Lock()
		cachedClient = nil
		clientMu.Unlock()
	})
	return f
}

type handler func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)

func call(t *testing.T, h handler, args map[string]any) (string, bool) {
	t.Helper()
	req := mcp.CallToolRequest{}
	req.Params.Arguments = args
	res, err := h(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	text := ""
	for _, c := range res.Content {
		if tc, ok := c.(mcp.TextContent); ok {
			text += tc.Text
		}
	}
	return text, res.IsError
}

var tokenRe = regexp.MustCompile(`confirm_token="(confirm-[0-9a-f]+)"`)

func tokenFrom(t *testing.T, text string) string {
	t.Helper()
	m := tokenRe.FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("no confirm token in result:\n%s", text)
	}
	return m[1]
}

func with(args map[string]any, k string, v any) map[string]any {
	out := map[string]any{}
	for key, val := range args {
		out[key] = val
	}
	out[k] = v
	return out
}

func TestCreateDocNeedsConfirmation(t *testing.T) {
	f := setupDocs(t)
	args := map[string]any{"name": "Release notes", "parent": "Development", "content": "# v1.5\n- docs"}

	text, isErr := call(t, handleCreateDoc, args)
	if isErr || !strings.Contains(text, "CONFIRMATION REQUIRED") || !strings.Contains(text, `List "Engineering / Sprint / Development" (ID 100)`) || !strings.Contains(text, "Visibility: ClickUp's default") {
		t.Fatalf("preview wrong (err=%v):\n%s", isErr, text)
	}
	if len(f.writes) != 0 {
		t.Fatalf("preview wrote to ClickUp: %v", f.writes)
	}
	token := tokenFrom(t, text)

	// A changed request cannot reuse the token, and the token is spent by the attempt.
	if text, isErr := call(t, handleCreateDoc, with(with(args, "content", "something else"), "confirm_token", token)); !isErr || !strings.Contains(text, "differ") {
		t.Fatalf("changed args accepted: %s", text)
	}
	if text, isErr := call(t, handleCreateDoc, with(args, "confirm_token", token)); !isErr || !strings.Contains(text, "unknown or was already used") {
		t.Fatalf("spent token accepted: %s", text)
	}

	text, _ = call(t, handleCreateDoc, args)
	token = tokenFrom(t, text)
	text, isErr = call(t, handleCreateDoc, with(args, "confirm_token", token))
	if isErr || !strings.Contains(text, "Doc created.") || !strings.Contains(text, "ClickUp reports public: false") {
		t.Fatalf("create failed or visibility missing: %s", text)
	}
	if strings.Contains(f.writes[0], "visibility") {
		t.Fatalf("server sent a visibility: %v", f.writes[0])
	}
	if len(f.writes) != 2 || !strings.Contains(f.writes[0], `"create_page":false`) || !strings.Contains(f.writes[0], `"parent":{"id":"100","type":6}`) {
		t.Fatalf("unexpected writes: %v", f.writes)
	}
	d, _, _ := docstore.Lookup("doc1", "")
	if d == nil || !d.CreatedByMCP || d.Pages["page2"] == nil || !d.Pages["page2"].CreatedByMCP {
		t.Fatalf("ownership not recorded: %+v", d)
	}

	// Token cannot be replayed.
	if _, isErr := call(t, handleCreateDoc, with(args, "confirm_token", token)); !isErr {
		t.Fatal("token replay accepted")
	}
}

func TestEditForeignPageAlwaysConfirms(t *testing.T) {
	f := setupDocs(t)
	args := map[string]any{"doc": "https://app.clickup.com/9000/v/dc/theirdoc/theirpage", "content": "line 1\nline two\nline 3\n"}

	text, isErr := call(t, handleEditPage, args)
	if isErr || !strings.Contains(text, "-line 2\n+line two") || !strings.Contains(text, "the page follows its Doc, which is not public") {
		t.Fatalf("expected diff preview:\n%s", text)
	}
	if len(f.writes) != 0 {
		t.Fatalf("preview wrote: %v", f.writes)
	}

	// Always edit cannot be granted for a Doc this server did not create.
	if text, isErr := call(t, handleDocAlwaysEdit, map[string]any{"action": "grant", "doc": "theirdoc"}); !isErr || !strings.Contains(text, "Refused") {
		t.Fatalf("grant on foreign doc allowed: %s", text)
	}

	// Someone edits the page after the preview: the approved edit is not applied.
	token := tokenFrom(t, text)
	f.mu.Lock()
	f.pages["theirdoc/theirpage"].Content += "line 4\n"
	f.mu.Unlock()
	if text, isErr := call(t, handleEditPage, with(args, "confirm_token", token)); !isErr || !strings.Contains(text, "changed in ClickUp after the preview") {
		t.Fatalf("stale edit applied: %s", text)
	}

	text, _ = call(t, handleEditPage, args)
	token = tokenFrom(t, text)
	if text, isErr := call(t, handleEditPage, with(args, "confirm_token", token)); isErr || !strings.Contains(text, "Page updated") {
		t.Fatalf("confirmed edit failed: %s", text)
	}
	if got := f.pages["theirdoc/theirpage"].Content; got != "line 1\nline two\nline 3\n" {
		t.Fatalf("content = %q", got)
	}
}

func TestAlwaysEditForOwnDoc(t *testing.T) {
	f := setupDocs(t)
	create := map[string]any{"name": "Scratch", "content": "hello"}
	text, _ := call(t, handleCreateDoc, create)
	if text, isErr := call(t, handleCreateDoc, with(create, "confirm_token", tokenFrom(t, text))); isErr {
		t.Fatal(text)
	}
	edit := map[string]any{"doc": "doc1", "page": "page2", "content": " world", "content_edit_mode": "append"}

	// Before the grant, even our own page needs confirmation.
	if text, _ := call(t, handleEditPage, edit); !strings.Contains(text, "CONFIRMATION REQUIRED") {
		t.Fatalf("edit without grant not confirmed:\n%s", text)
	}

	// The grant itself needs confirmation.
	grant := map[string]any{"action": "grant", "doc": "doc1"}
	text, _ = call(t, handleDocAlwaysEdit, grant)
	if ok, _ := docstore.CanEditPageFreely("doc1", "page2"); ok {
		t.Fatal("grant applied before confirmation")
	}
	if text, isErr := call(t, handleDocAlwaysEdit, with(grant, "confirm_token", tokenFrom(t, text))); isErr {
		t.Fatal(text)
	}

	writes := len(f.writes)
	text, isErr := call(t, handleEditPage, edit)
	if isErr || !strings.Contains(text, "Edited without asking") || len(f.writes) != writes+1 {
		t.Fatalf("free edit failed: %s", text)
	}
	if got := f.pages["doc1/page2"].Content; got != "hello world" {
		t.Fatalf("content = %q", got)
	}

	// preview=true still asks.
	if text, _ := call(t, handleEditPage, with(edit, "preview", true)); !strings.Contains(text, "CONFIRMATION REQUIRED") {
		t.Fatalf("preview=true did not preview:\n%s", text)
	}

	// A page someone else adds to our Doc is not covered by the grant.
	f.mu.Lock()
	f.pages["doc1/otherpage"] = &fakePage{Name: "Theirs", Content: "x"}
	f.mu.Unlock()
	if text, _ := call(t, handleEditPage, map[string]any{"doc": "doc1", "page": "otherpage", "content": "y"}); !strings.Contains(text, "CONFIRMATION REQUIRED") {
		t.Fatalf("foreign page in own doc edited freely:\n%s", text)
	}

	// Revoke takes effect immediately.
	if _, isErr := call(t, handleDocAlwaysEdit, map[string]any{"action": "revoke", "doc": "doc1"}); isErr {
		t.Fatal("revoke failed")
	}
	if text, _ := call(t, handleEditPage, edit); !strings.Contains(text, "CONFIRMATION REQUIRED") {
		t.Fatalf("edit after revoke not confirmed:\n%s", text)
	}
}

func TestConfirmTokenExpires(t *testing.T) {
	req := alwaysEditRequest{DocID: "d"}
	token := issueConfirmToken("t", req, "")
	orig := nowFunc
	nowFunc = func() time.Time { return orig().Add(confirmTTL + time.Minute) }
	defer func() { nowFunc = orig }()
	if _, err := consumeConfirmToken(token, "t", req); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired token accepted: %v", err)
	}
}

func TestParseDocRef(t *testing.T) {
	cases := []struct{ in, doc, page string }{
		{"8cjabc-123", "8cjabc-123", ""},
		{"https://app.clickup.com/9000/v/dc/8cjabc-123", "8cjabc-123", ""},
		{"https://app.clickup.com/9000/v/dc/8cjabc-123/8cjabc-456", "8cjabc-123", "8cjabc-456"},
	}
	for _, c := range cases {
		doc, page, err := parseDocRef(c.in)
		if err != nil || doc != c.doc || page != c.page {
			t.Errorf("parseDocRef(%q) = %q, %q, %v", c.in, doc, page, err)
		}
	}
	if _, _, err := parseDocRef("https://app.clickup.com/t/abc"); err == nil {
		t.Error("task URL accepted as a Doc")
	}
}

func TestUnifiedDiff(t *testing.T) {
	got := unifiedDiff("a\nb\nc\nd\ne\nf\ng\nh\ni\n", "a\nb\nc\nd\nE\nf\ng\nh\ni\n")
	want := "--- current\n+++ after edit\n@@ -2,7 +2,7 @@\n b\n c\n d\n-e\n+E\n f\n g\n h\n"
	if got != want {
		t.Fatalf("diff:\n%s\nwant:\n%s", got, want)
	}
	// ClickUp stores "- item" as "*   item": marker style alone is not a change.
	got = unifiedDiff("intro\n*   one\n*   two\n", "intro\n- one\n- 2\n")
	if strings.Contains(got, "-*   one") || !strings.Contains(got, "-*   two\n+- 2") {
		t.Fatalf("bullet diff:\n%s", got)
	}
	if got := unifiedDiff("*   a\n", "- a\n"); got != "(no content change)" {
		t.Fatalf("marker-only change shown: %q", got)
	}
	if got := unifiedDiff("same\n", "same"); got != "(no content change)" {
		t.Fatalf("got %q", got)
	}
}

func TestSoftArchive(t *testing.T) {
	f := setupDocs(t)
	f.mu.Lock()
	f.pages["theirdoc/sub"] = &fakePage{Name: "Intro details"}
	f.pages["theirdoc/other"] = &fakePage{Name: "Other"}
	f.listing = map[string]any{"theirdoc": []any{
		map[string]any{"id": "theirpage", "name": "Intro", "pages": []any{
			map[string]any{"id": "sub", "name": "Intro details"},
		}},
		map[string]any{"id": "other", "name": "Other"},
	}}
	f.mu.Unlock()

	args := map[string]any{"doc": "theirdoc", "page": "theirpage"}
	text, isErr := call(t, handleSoftArchive, args)
	if isErr || !strings.Contains(text, `"Intro" -> "[Archived] Intro"`) || !strings.Contains(text, `"Intro details" -> "[Archived] Intro details"`) ||
		strings.Contains(text, `"Other"`) || !strings.Contains(text, "NOT a real archive") && !strings.Contains(text, "cannot archive") {
		t.Fatalf("preview wrong:\n%s", text)
	}
	if len(f.writes) != 0 {
		t.Fatalf("preview wrote: %v", f.writes)
	}
	if text, isErr := call(t, handleSoftArchive, with(args, "confirm_token", tokenFrom(t, text))); isErr || !strings.Contains(text, "Renamed 2 of 2") {
		t.Fatalf("archive failed: %s", text)
	}
	if f.pages["theirdoc/theirpage"].Name != "[Archived] Intro" || f.pages["theirdoc/sub"].Name != "[Archived] Intro details" || f.pages["theirdoc/other"].Name != "Other" {
		t.Fatalf("names: %q %q %q", f.pages["theirdoc/theirpage"].Name, f.pages["theirdoc/sub"].Name, f.pages["theirdoc/other"].Name)
	}
	if f.pages["theirdoc/theirpage"].Content != "line 1\nline 2\nline 3\n" {
		t.Fatal("content changed")
	}

	// Listing now reports the new names; archiving again is a no-op.
	f.mu.Lock()
	f.listing["theirdoc"] = []any{
		map[string]any{"id": "theirpage", "name": "[Archived] Intro", "pages": []any{map[string]any{"id": "sub", "name": "[Archived] Intro details"}}},
		map[string]any{"id": "other", "name": "Other"},
	}
	f.mu.Unlock()
	if text, _ := call(t, handleSoftArchive, args); !strings.Contains(text, "Nothing to do") {
		t.Fatalf("re-archive not a no-op: %s", text)
	}

	// Unarchive only this page, not its subpage.
	un := map[string]any{"doc": "theirdoc", "page": "theirpage", "action": "unarchive", "include_subpages": false}
	text, _ = call(t, handleSoftArchive, un)
	if text, isErr := call(t, handleSoftArchive, with(un, "confirm_token", tokenFrom(t, text))); isErr || !strings.Contains(text, "Renamed 1 of 1") {
		t.Fatalf("unarchive failed: %s", text)
	}
	if f.pages["theirdoc/theirpage"].Name != "Intro" || f.pages["theirdoc/sub"].Name != "[Archived] Intro details" {
		t.Fatalf("names after unarchive: %q %q", f.pages["theirdoc/theirpage"].Name, f.pages["theirdoc/sub"].Name)
	}
}

func TestSoftArchiveFreeOnOwnDocWithAlwaysEdit(t *testing.T) {
	f := setupDocs(t)
	create := map[string]any{"name": "Mine"}
	text, _ := call(t, handleCreateDoc, create)
	if _, isErr := call(t, handleCreateDoc, with(create, "confirm_token", tokenFrom(t, text))); isErr {
		t.Fatal("create failed")
	}
	grant := map[string]any{"action": "grant", "doc": "doc1"}
	text, _ = call(t, handleDocAlwaysEdit, grant)
	if _, isErr := call(t, handleDocAlwaysEdit, with(grant, "confirm_token", tokenFrom(t, text))); isErr {
		t.Fatal("grant failed")
	}
	text, isErr := call(t, handleSoftArchive, map[string]any{"doc": "doc1"})
	if isErr || !strings.Contains(text, "Applied without asking") || f.pages["doc1/page2"].Name != "[Archived] Mine" {
		t.Fatalf("free soft archive failed: %s", text)
	}
}
