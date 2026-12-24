package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"my-clickup-api-mcp/internal/clickup"
	"my-clickup-api-mcp/internal/docstore"
)

// ClickUp's API cannot archive or delete Docs or pages. A soft archive marks pages instead by
// prefixing their names; page content is never touched, so unarchiving is exact.
const archivedPrefix = "[Archived] "

const maxSoftArchivePages = 100

func registerSoftArchiveTool(s *server.MCPServer) {
	s.AddTool(mcp.NewTool("clickup_soft_archive",
		mcp.WithDescription("Mark ClickUp Doc pages as archived, or unmark them, by adding or removing an \"[Archived] \" prefix on page names. This is NOT a real archive: ClickUp's API cannot archive or delete Docs or pages, so the pages stay where they are and still show in search. Use it when the user wants an API-only marker; for a real archive or delete, the user (or a browser agent, with their OK) does it in the ClickUp web app. Page content and visibility are not changed. Same confirmation rule as clickup_edit_page: preview first, confirm_token only after the user's yes, unless every affected page was created by this server with 'always edit' on (preview=true asks anyway)."),
		mcp.WithString("doc", mcp.Required(), mcp.Description("Doc ID or Doc URL")),
		mcp.WithString("page", mcp.Description("Page ID to mark (optional if the Doc URL includes it). Empty: every page of the Doc.")),
		mcp.WithString("action", mcp.Enum("archive", "unarchive"), mcp.Description("archive (default) adds the prefix, unarchive removes it")),
		mcp.WithBoolean("include_subpages", mcp.Description("Also mark the page's subpages (default true)")),
		mcp.WithBoolean("preview", mcp.Description("Always return a preview and ask, even where 'always edit' would allow writing directly")),
		mcp.WithString("confirm_token", mcp.Description(confirmTokenDesc)),
	), handleSoftArchive)
}

type listedPage struct {
	ID    string
	Name  string
	Depth int
}

// flattenPageListing walks ClickUp's page listing (nested page objects) depth-first.
// Children are taken from any field holding a list of objects with an "id".
func flattenPageListing(v any, depth int, out *[]listedPage) {
	switch t := v.(type) {
	case []any:
		for _, item := range t {
			flattenPageListing(item, depth, out)
		}
	case map[string]any:
		if id := str(t, "id"); id != "" {
			*out = append(*out, listedPage{ID: id, Name: str(t, "name"), Depth: depth})
			depth++
		}
		for _, child := range t {
			if list, ok := child.([]any); ok && len(list) > 0 {
				if m, ok := list[0].(map[string]any); ok && str(m, "id") != "" {
					flattenPageListing(list, depth, out)
				}
			}
		}
	}
}

// selectPages returns the page with the given ID and, if subpages is set, the pages nested
// under it. An empty pageID selects every page.
func selectPages(all []listedPage, pageID string, subpages bool) ([]listedPage, error) {
	if pageID == "" {
		return all, nil
	}
	for i, p := range all {
		if p.ID != pageID {
			continue
		}
		sel := []listedPage{p}
		if subpages {
			for _, q := range all[i+1:] {
				if q.Depth <= p.Depth {
					break
				}
				sel = append(sel, q)
			}
		}
		return sel, nil
	}
	return nil, fmt.Errorf("page %s is not in this Doc's page listing", pageID)
}

type softArchiveChange struct {
	PageID  string `json:"page_id"`
	OldName string `json:"old_name"`
	NewName string `json:"new_name"`
}

type softArchiveRequest struct {
	Workspace string              `json:"workspace"`
	DocID     string              `json:"doc_id"`
	Action    string              `json:"action"`
	Changes   []softArchiveChange `json:"changes"`
}

func softArchiveName(name, action string) string {
	if action == "unarchive" {
		return strings.TrimPrefix(name, archivedPrefix)
	}
	if strings.HasPrefix(name, archivedPrefix) {
		return name
	}
	return archivedPrefix + name
}

func handleSoftArchive(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	const tool = "clickup_soft_archive"
	docID, pageID, err := docAndPage(request, false)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	action := strings.ToLower(strings.TrimSpace(request.GetString("action", "archive")))
	if action == "" {
		action = "archive"
	}
	if action != "archive" && action != "unarchive" {
		return mcp.NewToolResultError("action must be archive or unarchive"), nil
	}

	c, err := getClient()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to initialize ClickUp client: %v", err)), nil
	}
	ws, err := workspaceID(ctx, c)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	listing, err := c.GetDocPageListing(ctx, ws, docID)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to list the pages of Doc %s: %v", docID, err)), nil
	}
	var all []listedPage
	flattenPageListing(listing, 0, &all)
	targets, err := selectPages(all, pageID, request.GetBool("include_subpages", true))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if len(targets) > maxSoftArchivePages {
		return mcp.NewToolResultError(fmt.Sprintf("%d pages selected; at most %d can be marked in one call. Pick a page instead of the whole Doc.", len(targets), maxSoftArchivePages)), nil
	}

	req := softArchiveRequest{Workspace: ws, DocID: docID, Action: action}
	var unchanged []listedPage
	free := true
	for _, p := range targets {
		name := p.Name
		if name == "" { // the listing normally has names; fall back to the page itself
			page, err := c.GetPage(ctx, ws, docID, p.ID, "text/plain")
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed to read page %s: %v", p.ID, err)), nil
			}
			name = str(page, "name")
		}
		newName := softArchiveName(name, action)
		if newName == name {
			unchanged = append(unchanged, listedPage{ID: p.ID, Name: name})
			continue
		}
		req.Changes = append(req.Changes, softArchiveChange{PageID: p.ID, OldName: name, NewName: newName})
		ok, err := docstore.CanEditPageFreely(docID, p.ID)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Could not read the local Doc record: %v", err)), nil
		}
		free = free && ok
	}
	if len(req.Changes) == 0 {
		state := "already marked as archived"
		if action == "unarchive" {
			state = "not marked as archived"
		}
		return mcp.NewToolResultText(fmt.Sprintf("Nothing to do: the selected page(s) are %s.", state)), nil
	}

	visibility := fetchDocVisibility(ctx, c, ws, docID)
	token := strings.TrimSpace(request.GetString("confirm_token", ""))
	if token == "" && (!free || request.GetBool("preview", false)) {
		var sb strings.Builder
		verb := "Mark as archived (soft archive)"
		if action == "unarchive" {
			verb = "Remove the archived mark"
		}
		fmt.Fprintf(&sb, "# Preview: %s\n\n", verb)
		fmt.Fprintf(&sb, "- Doc: %s\n- Pages to rename (%d):\n", docURL(ws, docID, ""), len(req.Changes))
		for _, ch := range req.Changes {
			fmt.Fprintf(&sb, "  - %q -> %q (%s)\n", ch.OldName, ch.NewName, ch.PageID)
		}
		if len(unchanged) > 0 {
			fmt.Fprintf(&sb, "- Already in the requested state, left alone: %d page(s)\n", len(unchanged))
		}
		sb.WriteString("- Content: unchanged.\n")
		sb.WriteString("- Visibility: unchanged; the pages follow their Doc, which is " + visibility + "\n")
		if action == "archive" {
			sb.WriteString("- Note: this only renames pages. ClickUp's API cannot archive or delete, so the pages stay where they are and still show up in search. For a real archive, do it in the ClickUp web app.\n")
		}
		return mcp.NewToolResultText(confirmationResult(tool, sb.String(), issueConfirmToken(tool, req, ""))), nil
	}
	if token != "" {
		if _, err := consumeConfirmToken(token, tool, req); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}

	var sb strings.Builder
	var failed int
	for _, ch := range req.Changes {
		name := ch.NewName
		if _, err := c.EditPage(ctx, ws, docID, ch.PageID, clickup.EditPagePayload{Name: &name}); err != nil {
			failed++
			fmt.Fprintf(&sb, "- FAILED %q (%s): %v\n", ch.OldName, ch.PageID, err)
			continue
		}
		fmt.Fprintf(&sb, "- %q -> %q\n", ch.OldName, ch.NewName)
	}
	head := fmt.Sprintf("Renamed %d of %d page(s) in %s.\n", len(req.Changes)-failed, len(req.Changes), docURL(ws, docID, ""))
	if token == "" {
		head += "Applied without asking because every page was created by this server and 'always edit' is on.\n"
	}
	tail := "- Content unchanged. Visibility unchanged: the pages follow their Doc, which is " + visibility + "\n"
	if action == "archive" {
		tail += "This is a soft archive (name prefix only); the pages are not archived in ClickUp.\n"
	}
	res := mcp.NewToolResultText(head + sb.String() + tail)
	res.IsError = failed > 0
	return res, nil
}
