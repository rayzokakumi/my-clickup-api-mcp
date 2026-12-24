package clickup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"my-clickup-api-mcp/internal/cache"
)

type Client struct {
	token      string
	baseURL    string // ClickUp API v2
	v3BaseURL  string // ClickUp API v3 (Docs)
	httpClient *http.Client
}

const (
	defaultV2BaseURL = "https://api.clickup.com/api/v2"
	defaultV3BaseURL = "https://api.clickup.com/api/v3"
)

const TokenMissingHelp = `ClickUp Personal API Token is not found!

Please provide your ClickUp API Token using one of the following methods:

1. Set the CLICKUP_TOKEN_DEVELOPMENT environment variable:
   - PowerShell (User Level):
     [System.Environment]::SetEnvironmentVariable('CLICKUP_TOKEN_DEVELOPMENT', 'pk_your_token_here', 'User')
   - PowerShell (Current Session):
     $env:CLICKUP_TOKEN_DEVELOPMENT = "pk_your_token_here"
   - CMD:
     setx CLICKUP_TOKEN_DEVELOPMENT "pk_your_token_here"
   - Linux/macOS:
     export CLICKUP_TOKEN_DEVELOPMENT="pk_your_token_here"

2. Or ask the agent to set it directly using the tool:
   clickup_set_token(token="pk_your_token_here")
   (This saves your token securely to ~/.clickup-mcp/config.json).

You can generate a personal token in ClickUp:
Settings -> Apps -> API Token -> Generate.
`

func NewClient(token string) (*Client, error) {
	if token == "" {
		token = os.Getenv("CLICKUP_TOKEN_DEVELOPMENT")
	}
	if token == "" {
		token = os.Getenv("CLICKUP_TOKEN")
	}
	if token == "" {
		token = cache.LoadConfigToken()
	}
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("%s", TokenMissingHelp)
	}

	return NewClientWithBaseURLs(token, defaultV2BaseURL, defaultV3BaseURL), nil
}

// NewClientWithBaseURLs builds a client against custom API roots (used by tests).
func NewClientWithBaseURLs(token, v2BaseURL, v3BaseURL string) *Client {
	return &Client{
		token:     strings.TrimSpace(token),
		baseURL:   strings.TrimRight(v2BaseURL, "/"),
		v3BaseURL: strings.TrimRight(v3BaseURL, "/"),
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (c *Client) SetToken(token string) {
	c.token = strings.TrimSpace(token)
}

func (c *Client) request(ctx context.Context, method, endpoint string, body any) ([]byte, error) {
	return c.do(ctx, method, c.baseURL+endpoint, body)
}

func (c *Client) requestV3(ctx context.Context, method, endpoint string, body any) ([]byte, error) {
	return c.do(ctx, method, c.v3BaseURL+endpoint, body)
}

func (c *Client) do(ctx context.Context, method, reqURL string, body any) ([]byte, error) {
	var bodyReader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal request body: %w", err)
		}
		bodyReader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, reqURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP request: %w", err)
	}

	req.Header.Set("Authorization", c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ClickUp API error (status %d): %s", resp.StatusCode, string(respData))
	}

	return respData, nil
}

// Data structures for ClickUp API

type TeamsResponse struct {
	Teams []Team `json:"teams"`
}

type Team struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Members []TeamMember `json:"members"`
}

type TeamMember struct {
	User User `json:"user"`
}

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
}

type SpacesResponse struct {
	Spaces []Space `json:"spaces"`
}

type Space struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type FoldersResponse struct {
	Folders []Folder `json:"folders"`
}

type Folder struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Lists []List `json:"lists"`
}

type ListsResponse struct {
	Lists []List `json:"lists"`
}

type List struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type TagsResponse struct {
	Tags []Tag `json:"tags"`
}

type Tag struct {
	Name    string `json:"name"`
	TagFg   string `json:"tag_fg,omitempty"`
	TagBg   string `json:"tag_bg,omitempty"`
	Creator int64  `json:"creator,omitempty"`
}

type CreateTaskPayload struct {
	Name                string   `json:"name"`
	MarkdownDescription string   `json:"markdown_description,omitempty"`
	Assignees           []int64  `json:"assignees,omitempty"`
	Priority            *int     `json:"priority,omitempty"`
	DueDate             *int64   `json:"due_date,omitempty"`
	DueDateTime         *bool    `json:"due_date_time,omitempty"`
	Status              string   `json:"status,omitempty"`
	Tags                []string `json:"tags,omitempty"`
	Parent              string   `json:"parent,omitempty"`
}

type AddCommentPayload struct {
	CommentText string `json:"comment_text"`
	NotifyAll   bool   `json:"notify_all"`
}

func (c *Client) GetTeams(ctx context.Context) ([]Team, error) {
	data, err := c.request(ctx, http.MethodGet, "/team", nil)
	if err != nil {
		return nil, err
	}
	var res TeamsResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res.Teams, nil
}

func (c *Client) GetSpaces(ctx context.Context, teamID string) ([]Space, error) {
	data, err := c.request(ctx, http.MethodGet, fmt.Sprintf("/team/%s/space", teamID), nil)
	if err != nil {
		return nil, err
	}
	var res SpacesResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res.Spaces, nil
}

func (c *Client) GetFolders(ctx context.Context, spaceID string) ([]Folder, error) {
	data, err := c.request(ctx, http.MethodGet, fmt.Sprintf("/space/%s/folder", spaceID), nil)
	if err != nil {
		return nil, err
	}
	var res FoldersResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res.Folders, nil
}

func (c *Client) GetFolderlessLists(ctx context.Context, spaceID string) ([]List, error) {
	data, err := c.request(ctx, http.MethodGet, fmt.Sprintf("/space/%s/list", spaceID), nil)
	if err != nil {
		return nil, err
	}
	var res ListsResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res.Lists, nil
}

func (c *Client) GetSpaceTags(ctx context.Context, spaceID string) ([]Tag, error) {
	data, err := c.request(ctx, http.MethodGet, fmt.Sprintf("/space/%s/tag", spaceID), nil)
	if err != nil {
		return nil, err
	}
	var res TagsResponse
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res.Tags, nil
}

func (c *Client) CreateTask(ctx context.Context, listID string, payload CreateTaskPayload) (map[string]any, error) {
	data, err := c.request(ctx, http.MethodPost, fmt.Sprintf("/list/%s/task", listID), payload)
	if err != nil {
		return nil, err
	}
	var res map[string]any
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res, nil
}

func (c *Client) GetTask(ctx context.Context, taskID string, includeSubtasks bool) (map[string]any, error) {
	taskID = strings.TrimPrefix(taskID, "CU-")
	endpoint := fmt.Sprintf("/task/%s?include_subtasks=%t", taskID, includeSubtasks)
	data, err := c.request(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	var res map[string]any
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res, nil
}

func (c *Client) ListTasks(ctx context.Context, listID string, statuses []string, page int) (map[string]any, error) {
	params := url.Values{}
	params.Set("page", fmt.Sprintf("%d", page))
	for _, s := range statuses {
		params.Add("statuses[]", s)
	}

	endpoint := fmt.Sprintf("/list/%s/task?%s", listID, params.Encode())
	data, err := c.request(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	var res map[string]any
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res, nil
}

// RawRequest calls any ClickUp v2 endpoint (path relative to /api/v2, query string included)
// and returns the raw response body. Callers are responsible for guarding which calls are allowed.
func (c *Client) RawRequest(ctx context.Context, method, endpoint string, body json.RawMessage) ([]byte, error) {
	var payload any
	if len(body) > 0 {
		payload = body
	}
	return c.request(ctx, method, endpoint, payload)
}

func (c *Client) AddComment(ctx context.Context, taskID, commentText string, notifyAll bool) (map[string]any, error) {
	taskID = strings.TrimPrefix(taskID, "CU-")
	payload := AddCommentPayload{
		CommentText: commentText,
		NotifyAll:   notifyAll,
	}
	data, err := c.request(ctx, http.MethodPost, fmt.Sprintf("/task/%s/comment", taskID), payload)
	if err != nil {
		return nil, err
	}
	var res map[string]any
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return res, nil
}
