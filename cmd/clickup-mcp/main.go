package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"my-clickup-api-mcp/internal/cache"
	"my-clickup-api-mcp/internal/clickup"
)

var (
	clientMu     sync.Mutex
	cachedClient *clickup.Client
)

func getClient() (*clickup.Client, error) {
	clientMu.Lock()
	defer clientMu.Unlock()
	if cachedClient != nil {
		return cachedClient, nil
	}
	c, err := clickup.NewClient("")
	if err != nil {
		return nil, err
	}
	cachedClient = c
	return cachedClient, nil
}

func setClientToken(token string) error {
	clientMu.Lock()
	defer clientMu.Unlock()
	c, err := clickup.NewClient(token)
	if err != nil {
		return err
	}
	cachedClient = c
	return cache.SaveConfigToken(token)
}

func main() {
	s := server.NewMCPServer(
		"clickup-mcp-go",
		"1.5.0",
		server.WithToolCapabilities(true),
		server.WithInstructions(serverInstructions),
	)

	// Tool 1: clickup_set_token
	setTokenTool := mcp.NewTool("clickup_set_token",
		mcp.WithDescription("Set or update the ClickUp Personal API Token. Saves token locally in ~/.clickup-mcp/config.json if CLICKUP_TOKEN_DEVELOPMENT is not set in environment."),
		mcp.WithString("token", mcp.Required(), mcp.Description("Your ClickUp personal API token starting with 'pk_'")),
	)
	s.AddTool(setTokenTool, handleSetToken)

	// Tool 2: clickup_check_auth
	checkAuthTool := mcp.NewTool("clickup_check_auth",
		mcp.WithDescription("Check whether ClickUp Personal API Token is configured and valid, and show environment variable instructions."),
	)
	s.AddTool(checkAuthTool, handleCheckAuth)

	// Tool 3: clickup_sync_cache
	syncCacheTool := mcp.NewTool("clickup_sync_cache",
		mcp.WithDescription("Synchronize and cache workspace hierarchy (Teams, Spaces, Folders, Lists, Members, Tags) into ~/.clickup-mcp/cache.json. Enables fast name-to-ID resolution for lists and assignees across projects."),
	)
	s.AddTool(syncCacheTool, handleSyncCache)

	// Tool 4: clickup_create_task
	createTaskTool := mcp.NewTool("clickup_create_task",
		mcp.WithDescription("Create a task or subtask in ClickUp. Can resolve list and assignees by name from local cache (e.g. 'Alex Smith'). If 'parent' is specified without 'list', the list is automatically resolved from the parent task."),
		mcp.WithString("name", mcp.Required(), mcp.Description("Task title")),
		mcp.WithString("list", mcp.Description("List name (e.g. 'Development') or List numeric ID. Optional if 'parent' is specified.")),
		mcp.WithString("parent", mcp.Description("Parent task ID (e.g. 'z8tj1he3cp' or 'CU-z8tj1he3cp') to create this as a subtask (optional)")),
		mcp.WithString("markdown_description", mcp.Description("Full markdown task description with Acceptance criteria")),
		mcp.WithInteger("priority", mcp.Description("Priority level: 1 (Urgent), 2 (High), 3 (Normal), 4 (Low)")),
		mcp.WithString("due_date", mcp.Description("Due date for the task. Accepts YYYY-MM-DD, ISO-8601 (e.g. '2026-10-15T18:00:00Z'), or Unix timestamp in milliseconds (optional)")),
		mcp.WithString("assignee_names", mcp.Description("Comma-separated assignee names or emails (e.g. 'Alex Smith, Jane Doe')")),
		mcp.WithString("status", mcp.Description("Target status name (optional)")),
		mcp.WithString("tags", mcp.Description("Comma-separated list of tags (optional)")),
	)
	s.AddTool(createTaskTool, handleCreateTask)

	// Tool 5: clickup_get_task
	getTaskTool := mcp.NewTool("clickup_get_task",
		mcp.WithDescription("Retrieve full details of a ClickUp task including description, checklists, status, assignees, and comments."),
		mcp.WithString("task_id", mcp.Required(), mcp.Description("Task ID (e.g. 'z8tj1he3cp' or 'CU-z8tj1he3cp')")),
		mcp.WithBoolean("include_subtasks", mcp.Description("Whether to include subtasks (default false)")),
	)
	s.AddTool(getTaskTool, handleGetTask)

	// Tool 6: clickup_list_tasks
	listTasksTool := mcp.NewTool("clickup_list_tasks",
		mcp.WithDescription("List tasks in a specific ClickUp list, optionally filtered by status."),
		mcp.WithString("list", mcp.Required(), mcp.Description("List name or List ID")),
		mcp.WithString("statuses", mcp.Description("Comma-separated status names (optional)")),
		mcp.WithInteger("page", mcp.Description("Page number (0-indexed, default 0)")),
	)
	s.AddTool(listTasksTool, handleListTasks)

	// Tool 7: clickup_add_comment
	addCommentTool := mcp.NewTool("clickup_add_comment",
		mcp.WithDescription("Post a comment to a ClickUp task."),
		mcp.WithString("task_id", mcp.Required(), mcp.Description("Task ID (e.g. 'z8tj1he3cp' or 'CU-z8tj1he3cp')")),
		mcp.WithString("comment_text", mcp.Required(), mcp.Description("Comment content in plain text or markdown")),
		mcp.WithBoolean("notify_all", mcp.Description("Notify all assignees and watchers")),
	)
	s.AddTool(addCommentTool, handleAddComment)

	// Tool 8: clickup_cache_status
	cacheStatusTool := mcp.NewTool("clickup_cache_status",
		mcp.WithDescription("Inspect currently cached lists, spaces, members, and tags without calling ClickUp API."),
	)
	s.AddTool(cacheStatusTool, handleCacheStatus)

	// Tool 9: clickup_list_tags
	listTagsTool := mcp.NewTool("clickup_list_tags",
		mcp.WithDescription("List available tags across spaces from local cache or live ClickUp API. Can filter by space name or ID."),
		mcp.WithString("space", mcp.Description("Space name or Space ID to filter tags by (optional, default lists all)")),
	)
	s.AddTool(listTagsTool, handleListTags)

	// Tool 10: clickup_api_request
	apiRequestTool := mcp.NewTool("clickup_api_request",
		mcp.WithDescription(apiRequestDescription),
		mcp.WithString("method", mcp.Required(), mcp.Enum("GET", "POST", "PUT", "DELETE"), mcp.Description("HTTP method")),
		mcp.WithString("endpoint", mcp.Required(), mcp.Description("Path relative to /api/v2, e.g. '/task/abc123' or '/list/901234/task?archived=false'")),
		mcp.WithObject("query_params", mcp.Description("Query parameters as key/value pairs; values may be strings, numbers, booleans or arrays (optional)")),
		mcp.WithObject("body", mcp.Description("JSON request body for POST/PUT (optional)")),
		mcp.WithBoolean("confirm_destructive", mcp.Description("Must be true to delete a task (optional)")),
	)
	s.AddTool(apiRequestTool, handleAPIRequest)

	// Tools 11-16: ClickUp Docs (API v3)
	registerDocTools(s)
	registerSoftArchiveTool(s)

	if err := server.ServeStdio(s); err != nil {
		fmt.Fprintf(os.Stderr, "MCP server failed: %v\n", err)
		os.Exit(1)
	}
}

func handleSetToken(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	token := request.GetString("token", "")
	if strings.TrimSpace(token) == "" {
		return mcp.NewToolResultError("Token parameter cannot be empty"), nil
	}

	if err := setClientToken(token); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to set token: %v", err)), nil
	}

	return mcp.NewToolResultText("ClickUp token saved successfully in ~/.clickup-mcp/config.json!\nYou can now use ClickUp tools or run clickup_sync_cache."), nil
}

func handleCheckAuth(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	c, err := getClient()
	if err != nil {
		return mcp.NewToolResultText(clickup.TokenMissingHelp), nil
	}

	teams, err := c.GetTeams(ctx)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Token found, but authentication test failed with ClickUp: %v\n\n%s", err, clickup.TokenMissingHelp)), nil
	}

	teamName := "Unknown"
	teamID := ""
	if len(teams) > 0 {
		teamName = teams[0].Name
		teamID = teams[0].ID
	}

	source := "environment (CLICKUP_TOKEN_DEVELOPMENT / CLICKUP_TOKEN)"
	if os.Getenv("CLICKUP_TOKEN_DEVELOPMENT") == "" && os.Getenv("CLICKUP_TOKEN") == "" {
		source = "local config (~/.clickup-mcp/config.json)"
	}

	msg := fmt.Sprintf("Authentication Successful!\n- Source: %s\n- Workspace: %s (ID: %s)\n- Total Teams accessible: %d",
		source, teamName, teamID, len(teams))

	return mcp.NewToolResultText(msg), nil
}

func handleSyncCache(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	c, err := getClient()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to initialize ClickUp client: %v", err)), nil
	}

	wsCache, err := syncWorkspaceCache(ctx, c)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	team := wsCache.Teams[0]
	resText := fmt.Sprintf("Cache updated successfully!\n- Workspace: %s (ID: %s)\n- Spaces: %d\n- Lists: %d\n- Members: %d\n- Tags: %d\nSaved to ~/.clickup-mcp/cache.json",
		team.Name, team.ID, len(wsCache.Spaces), len(wsCache.Lists), len(wsCache.Members), len(wsCache.Tags))

	return mcp.NewToolResultText(resText), nil
}

// syncWorkspaceCache fetches the workspace hierarchy from ClickUp and saves it to the local cache.
func syncWorkspaceCache(ctx context.Context, c *clickup.Client) (*cache.WorkspaceCache, error) {
	teams, err := c.GetTeams(ctx)
	if err != nil {
		return nil, fmt.Errorf("Failed to fetch teams: %v", err)
	}
	if len(teams) == 0 {
		return nil, fmt.Errorf("No teams/workspaces found for this token")
	}

	team := teams[0]
	spaces, err := c.GetSpaces(ctx, team.ID)
	if err != nil {
		return nil, fmt.Errorf("Failed to fetch spaces: %v", err)
	}

	var members []cache.MemberInfo
	for _, m := range team.Members {
		members = append(members, cache.MemberInfo{
			ID:       m.User.ID,
			Username: m.User.Username,
			Email:    m.User.Email,
		})
	}

	var spacesList []cache.SpaceInfo
	var lists []cache.ListInfo
	var tagsList []cache.TagInfo

	for _, sp := range spaces {
		spacesList = append(spacesList, cache.SpaceInfo{
			ID:   sp.ID,
			Name: sp.Name,
		})

		// Fetch space tags
		tags, err := c.GetSpaceTags(ctx, sp.ID)
		if err == nil {
			for _, t := range tags {
				tagsList = append(tagsList, cache.TagInfo{
					Name:      t.Name,
					SpaceID:   sp.ID,
					SpaceName: sp.Name,
					TagFg:     t.TagFg,
					TagBg:     t.TagBg,
				})
			}
		}

		folders, err := c.GetFolders(ctx, sp.ID)
		if err == nil {
			for _, f := range folders {
				for _, l := range f.Lists {
					lists = append(lists, cache.ListInfo{
						ID:         l.ID,
						Name:       l.Name,
						FolderName: f.Name,
						FolderID:   f.ID,
						SpaceName:  sp.Name,
						SpaceID:    sp.ID,
					})
				}
			}
		}

		folderless, err := c.GetFolderlessLists(ctx, sp.ID)
		if err == nil {
			for _, l := range folderless {
				lists = append(lists, cache.ListInfo{
					ID:        l.ID,
					Name:      l.Name,
					SpaceName: sp.Name,
					SpaceID:   sp.ID,
				})
			}
		}
	}

	wsCache := &cache.WorkspaceCache{
		LastUpdated: time.Now(),
		Teams: []cache.TeamInfo{
			{ID: team.ID, Name: team.Name},
		},
		Members: members,
		Spaces:  spacesList,
		Lists:   lists,
		Tags:    tagsList,
	}

	if err := cache.SaveCache(wsCache); err != nil {
		return nil, fmt.Errorf("Failed to save cache: %v", err)
	}

	return wsCache, nil
}

// nameResolver resolves list and assignee names from the local cache, re-syncing the
// cache from ClickUp at most once per tool call when a name is not found.
type nameResolver struct {
	ctx    context.Context
	c      *clickup.Client
	cache  *cache.WorkspaceCache
	synced bool
}

func newNameResolver(ctx context.Context, c *clickup.Client) *nameResolver {
	wsCache, _ := cache.LoadCache()
	return &nameResolver{ctx: ctx, c: c, cache: wsCache}
}

func (r *nameResolver) resync() bool {
	if r.synced {
		return false
	}
	r.synced = true
	wsCache, err := syncWorkspaceCache(r.ctx, r.c)
	if err != nil {
		return false
	}
	r.cache = wsCache
	return true
}

func (r *nameResolver) listID(input string) (string, error) {
	id, err := cache.ResolveListID(r.cache, input)
	var resolveErr *cache.ListResolveError
	if errors.As(err, &resolveErr) && resolveErr.NotFound() && r.resync() {
		id, err = cache.ResolveListID(r.cache, input)
		if errors.As(err, &resolveErr) && resolveErr.NotFound() {
			err = fmt.Errorf("%w (the cache was just refreshed from ClickUp)", err)
		}
	}
	return id, err
}

func (r *nameResolver) assigneeIDs(names []string) ([]int64, []string, error) {
	ids, notFound, ambiguous := cache.ResolveAssigneeIDs(r.cache, names)
	if len(notFound) > 0 && r.resync() {
		ids, notFound, ambiguous = cache.ResolveAssigneeIDs(r.cache, names)
	}
	if len(ambiguous) > 0 {
		return nil, nil, cache.AmbiguousAssigneesError(ambiguous)
	}
	return ids, notFound, nil
}

func parseDueDate(input string) (*int64, *bool, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, nil, nil
	}

	// 1. Try numeric Unix timestamp (seconds or milliseconds)
	if ts, err := strconv.ParseInt(input, 10, 64); err == nil {
		hasTime := true
		if ts < 10000000000 {
			ts *= 1000
		}
		return &ts, &hasTime, nil
	}

	// 2. Try date-time layouts
	layoutsWithTime := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	}
	for _, layout := range layoutsWithTime {
		if t, err := time.ParseInLocation(layout, input, time.Local); err == nil {
			ms := t.UnixMilli()
			hasTime := true
			return &ms, &hasTime, nil
		}
	}

	// 3. Try date-only layout (YYYY-MM-DD)
	if t, err := time.ParseInLocation("2006-01-02", input, time.Local); err == nil {
		ms := t.UnixMilli()
		hasTime := false
		return &ms, &hasTime, nil
	}

	return nil, nil, fmt.Errorf("unrecognized date format '%s'. Please use YYYY-MM-DD, ISO-8601 (e.g. '2026-10-15T18:00:00Z'), or Unix timestamp in milliseconds", input)
}

func handleCreateTask(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	c, err := getClient()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to initialize ClickUp client: %v", err)), nil
	}

	listInput := strings.TrimSpace(request.GetString("list", ""))
	taskName := strings.TrimSpace(request.GetString("name", ""))
	parentInput := strings.TrimSpace(request.GetString("parent", ""))

	if taskName == "" {
		return mcp.NewToolResultError("Parameter 'name' is required"), nil
	}
	if listInput == "" && parentInput == "" {
		return mcp.NewToolResultError("Either 'list' or 'parent' is required"), nil
	}

	markdownDesc := request.GetString("markdown_description", "")
	priorityNum := request.GetInt("priority", 0)
	dueDateStr := strings.TrimSpace(request.GetString("due_date", ""))
	assigneeNamesStr := request.GetString("assignee_names", "")
	status := request.GetString("status", "")
	tagsStr := request.GetString("tags", "")

	cleanParentID := strings.TrimPrefix(parentInput, "CU-")

	// Resolve friendly names via the local cache
	resolver := newNameResolver(ctx, c)
	var targetListID string

	if listInput != "" {
		targetListID, err = resolver.listID(listInput)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	} else {
		// Auto-resolve list from parent task
		parentTask, err := c.GetTask(ctx, cleanParentID, false)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to fetch parent task '%s' to resolve its list: %v", parentInput, err)), nil
		}
		if listObj, ok := parentTask["list"].(map[string]any); ok {
			if idStr, ok := listObj["id"].(string); ok && idStr != "" {
				targetListID = idStr
			}
		}
		if targetListID == "" {
			return mcp.NewToolResultError(fmt.Sprintf("Could not determine list ID from parent task '%s'", parentInput)), nil
		}
	}

	var assigneeIDs []int64
	var notFoundAssignees []string
	if assigneeNamesStr != "" {
		var names []string
		for _, part := range strings.Split(assigneeNamesStr, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				names = append(names, trimmed)
			}
		}
		assigneeIDs, notFoundAssignees, err = resolver.assigneeIDs(names)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}

	payload := clickup.CreateTaskPayload{
		Name:                taskName,
		MarkdownDescription: markdownDesc,
		Assignees:           assigneeIDs,
		Status:              status,
		Parent:              cleanParentID,
	}

	if priorityNum > 0 {
		p := priorityNum
		payload.Priority = &p
	}

	if dueDateStr != "" {
		dueMs, dueTime, err := parseDueDate(dueDateStr)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Invalid 'due_date': %v", err)), nil
		}
		payload.DueDate = dueMs
		payload.DueDateTime = dueTime
	}

	if tagsStr != "" {
		for _, t := range strings.Split(tagsStr, ",") {
			tr := strings.TrimSpace(t)
			if tr != "" {
				payload.Tags = append(payload.Tags, tr)
			}
		}
	}

	res, err := c.CreateTask(ctx, targetListID, payload)
	if err != nil {
		targetDesc := listInput
		if targetDesc == "" {
			targetDesc = fmt.Sprintf("parent task %s", cleanParentID)
		}
		return mcp.NewToolResultError(fmt.Sprintf("Failed to create task in %s (resolved list ID: %s): %v", targetDesc, targetListID, err)), nil
	}

	outJSON, _ := json.MarshalIndent(res, "", "  ")

	var note string
	if len(notFoundAssignees) > 0 {
		note = fmt.Sprintf("\n[Notice: Assignees %v were not found in the workspace, even after refreshing the cache. Check clickup_cache_status for member names.]", notFoundAssignees)
	}

	return mcp.NewToolResultText(string(outJSON) + note), nil
}

func handleGetTask(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	c, err := getClient()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to initialize ClickUp client: %v", err)), nil
	}

	taskID := request.GetString("task_id", "")
	if taskID == "" {
		return mcp.NewToolResultError("Parameter 'task_id' is required"), nil
	}
	includeSubtasks := request.GetBool("include_subtasks", false)

	res, err := c.GetTask(ctx, taskID, includeSubtasks)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to get task '%s': %v", taskID, err)), nil
	}

	outJSON, _ := json.MarshalIndent(res, "", "  ")
	return mcp.NewToolResultText(string(outJSON)), nil
}

func handleListTasks(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	c, err := getClient()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to initialize ClickUp client: %v", err)), nil
	}

	listInput := request.GetString("list", "")
	if listInput == "" {
		return mcp.NewToolResultError("Parameter 'list' is required"), nil
	}
	statusesStr := request.GetString("statuses", "")
	page := request.GetInt("page", 0)

	targetListID, err := newNameResolver(ctx, c).listID(listInput)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	var statuses []string
	if statusesStr != "" {
		for _, s := range strings.Split(statusesStr, ",") {
			tr := strings.TrimSpace(s)
			if tr != "" {
				statuses = append(statuses, tr)
			}
		}
	}

	res, err := c.ListTasks(ctx, targetListID, statuses, page)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to list tasks for list '%s' (ID: %s): %v", listInput, targetListID, err)), nil
	}

	outJSON, _ := json.MarshalIndent(res, "", "  ")
	return mcp.NewToolResultText(string(outJSON)), nil
}

func handleAddComment(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	c, err := getClient()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to initialize ClickUp client: %v", err)), nil
	}

	taskID := request.GetString("task_id", "")
	commentText := request.GetString("comment_text", "")
	notifyAll := request.GetBool("notify_all", false)

	if taskID == "" || commentText == "" {
		return mcp.NewToolResultError("Parameters 'task_id' and 'comment_text' are required"), nil
	}

	res, err := c.AddComment(ctx, taskID, commentText, notifyAll)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to add comment to task '%s': %v", taskID, err)), nil
	}

	outJSON, _ := json.MarshalIndent(res, "", "  ")
	return mcp.NewToolResultText(string(outJSON)), nil
}

func handleCacheStatus(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	wsCache, err := cache.LoadCache()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to load cache: %v", err)), nil
	}
	if wsCache == nil {
		return mcp.NewToolResultText("Cache is empty. Please run clickup_sync_cache first."), nil
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# ClickUp Workspace Cache\nLast updated: %s\n\n", wsCache.LastUpdated.Format(time.RFC1123)))

	if len(wsCache.Teams) > 0 {
		sb.WriteString(fmt.Sprintf("## Team / Workspace\n- %s (ID: %s)\n\n", wsCache.Teams[0].Name, wsCache.Teams[0].ID))
	}

	sb.WriteString(fmt.Sprintf("## Members (%d)\n", len(wsCache.Members)))
	for _, m := range wsCache.Members {
		sb.WriteString(fmt.Sprintf("- %s (%s) -> ID: %d\n", m.Username, m.Email, m.ID))
	}
	sb.WriteString("\n")

	sb.WriteString(fmt.Sprintf("## Lists (%d)\n", len(wsCache.Lists)))
	for _, l := range wsCache.Lists {
		loc := ""
		if l.SpaceName != "" {
			loc = fmt.Sprintf("[%s", l.SpaceName)
			if l.FolderName != "" {
				loc += fmt.Sprintf(" / %s", l.FolderName)
			}
			loc += "] "
		}
		sb.WriteString(fmt.Sprintf("- %s%s -> ID: %s\n", loc, l.Name, l.ID))
	}
	sb.WriteString("\n")

	if len(wsCache.Tags) > 0 {
		sb.WriteString(fmt.Sprintf("## Tags (%d)\n", len(wsCache.Tags)))
		for _, t := range wsCache.Tags {
			sb.WriteString(fmt.Sprintf("- [%s] %s\n", t.SpaceName, t.Name))
		}
	}

	return mcp.NewToolResultText(sb.String()), nil
}

func handleListTags(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	spaceFilter := strings.ToLower(strings.TrimSpace(request.GetString("space", "")))

	wsCache, _ := cache.LoadCache()
	if wsCache != nil && len(wsCache.Tags) > 0 {
		var filtered []cache.TagInfo
		for _, t := range wsCache.Tags {
			if spaceFilter != "" {
				if strings.ToLower(t.SpaceID) != spaceFilter && !strings.Contains(strings.ToLower(t.SpaceName), spaceFilter) {
					continue
				}
			}
			filtered = append(filtered, t)
		}
		outJSON, _ := json.MarshalIndent(filtered, "", "  ")
		return mcp.NewToolResultText(string(outJSON)), nil
	}

	// Fallback to live API if cache is not populated
	c, err := getClient()
	if err != nil {
		return mcp.NewToolResultError("Cache has no tags and ClickUp client could not be initialized: " + err.Error()), nil
	}

	teams, err := c.GetTeams(ctx)
	if err != nil || len(teams) == 0 {
		return mcp.NewToolResultError("Failed to fetch teams: " + fmt.Sprint(err)), nil
	}

	spaces, err := c.GetSpaces(ctx, teams[0].ID)
	if err != nil {
		return mcp.NewToolResultError("Failed to fetch spaces: " + err.Error()), nil
	}

	var liveTags []cache.TagInfo
	for _, sp := range spaces {
		if spaceFilter != "" && strings.ToLower(sp.ID) != spaceFilter && !strings.Contains(strings.ToLower(sp.Name), spaceFilter) {
			continue
		}
		tags, err := c.GetSpaceTags(ctx, sp.ID)
		if err == nil {
			for _, t := range tags {
				liveTags = append(liveTags, cache.TagInfo{
					Name:      t.Name,
					SpaceID:   sp.ID,
					SpaceName: sp.Name,
					TagFg:     t.TagFg,
					TagBg:     t.TagBg,
				})
			}
		}
	}

	outJSON, _ := json.MarshalIndent(liveTags, "", "  ")
	return mcp.NewToolResultText(string(outJSON)), nil
}
