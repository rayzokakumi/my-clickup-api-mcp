package clickup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// ClickUp API v3 Docs. A Doc is a container that lives in a workspace, space, folder or list;
// its text lives in pages (which can nest). The API has no endpoints to rename, archive or delete
// a Doc or to archive or delete a page. This server never sets a Doc's visibility.

// Doc parent types used by the v3 API.
const (
	DocParentSpace      = 4
	DocParentFolder     = 5
	DocParentList       = 6
	DocParentEverything = 7
	DocParentWorkspace  = 12
)

type DocParent struct {
	ID   string `json:"id"`
	Type int    `json:"type"`
}

type CreateDocPayload struct {
	Name       string     `json:"name"`
	Parent     *DocParent `json:"parent,omitempty"`
	CreatePage bool       `json:"create_page"`
}

type CreatePagePayload struct {
	ParentPageID  string `json:"parent_page_id,omitempty"`
	Name          string `json:"name,omitempty"`
	SubTitle      string `json:"sub_title,omitempty"`
	Content       string `json:"content,omitempty"`
	ContentFormat string `json:"content_format,omitempty"`
}

// EditPagePayload uses pointers so that only the fields being changed are sent.
type EditPagePayload struct {
	Name            *string `json:"name,omitempty"`
	SubTitle        *string `json:"sub_title,omitempty"`
	Content         *string `json:"content,omitempty"`
	ContentEditMode string  `json:"content_edit_mode,omitempty"`
	ContentFormat   string  `json:"content_format,omitempty"`
}

func decodeObject(data []byte) (map[string]any, error) {
	if len(data) == 0 {
		return map[string]any{}, nil
	}
	var res map[string]any
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("unexpected response from ClickUp: %w", err)
	}
	return res, nil
}

func docsPath(workspaceID string, parts ...string) string {
	p := "/workspaces/" + url.PathEscape(workspaceID) + "/docs"
	for _, s := range parts {
		p += "/" + url.PathEscape(s)
	}
	return p
}

// SearchDocs lists Docs in a workspace. query holds optional filters
// (id, creator, deleted, archived, parent_id, parent_type, limit, cursor).
func (c *Client) SearchDocs(ctx context.Context, workspaceID string, query url.Values) (map[string]any, error) {
	endpoint := docsPath(workspaceID)
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	data, err := c.requestV3(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	return decodeObject(data)
}

func (c *Client) GetDoc(ctx context.Context, workspaceID, docID string) (map[string]any, error) {
	data, err := c.requestV3(ctx, http.MethodGet, docsPath(workspaceID, docID), nil)
	if err != nil {
		return nil, err
	}
	return decodeObject(data)
}

// GetDocPageListing returns the page tree of a Doc (names and IDs, no content).
func (c *Client) GetDocPageListing(ctx context.Context, workspaceID, docID string) (any, error) {
	data, err := c.requestV3(ctx, http.MethodGet, docsPath(workspaceID, docID, "page_listing")+"?max_page_depth=-1", nil)
	if err != nil {
		return nil, err
	}
	var res any
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, fmt.Errorf("unexpected response from ClickUp: %w", err)
	}
	return res, nil
}

// GetPage returns one page, with content in the given format (text/md or text/plain).
func (c *Client) GetPage(ctx context.Context, workspaceID, docID, pageID, contentFormat string) (map[string]any, error) {
	if contentFormat == "" {
		contentFormat = "text/md"
	}
	endpoint := docsPath(workspaceID, docID, "pages", pageID) + "?content_format=" + url.QueryEscape(contentFormat)
	data, err := c.requestV3(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	return decodeObject(data)
}

func (c *Client) CreateDoc(ctx context.Context, workspaceID string, payload CreateDocPayload) (map[string]any, error) {
	data, err := c.requestV3(ctx, http.MethodPost, docsPath(workspaceID), payload)
	if err != nil {
		return nil, err
	}
	return decodeObject(data)
}

func (c *Client) CreatePage(ctx context.Context, workspaceID, docID string, payload CreatePagePayload) (map[string]any, error) {
	data, err := c.requestV3(ctx, http.MethodPost, docsPath(workspaceID, docID, "pages"), payload)
	if err != nil {
		return nil, err
	}
	return decodeObject(data)
}

func (c *Client) EditPage(ctx context.Context, workspaceID, docID, pageID string, payload EditPagePayload) (map[string]any, error) {
	data, err := c.requestV3(ctx, http.MethodPut, docsPath(workspaceID, docID, "pages", pageID), payload)
	if err != nil {
		return nil, err
	}
	return decodeObject(data)
}
