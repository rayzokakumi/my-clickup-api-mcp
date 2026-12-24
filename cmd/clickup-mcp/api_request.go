package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
)

const apiRequestDescription = "Call any ClickUp API v2 endpoint not covered by the other tools (e.g. update a task, checklists, custom fields, dependencies, time tracking, views). " +
	"The endpoint is relative to https://api.clickup.com/api/v2, e.g. method 'PUT' with endpoint '/task/{task_id}'. " +
	"Guardrails: deleting spaces, folders or lists is blocked; managing users, guests and user groups is blocked; webhooks can only be listed (GET), not created, edited or deleted. " +
	"Deleting a task requires confirm_destructive=true; prefer closing or archiving it instead. " +
	"Use clickup_cache_status to look up team, space, list and member IDs without extra API calls."

var allowedMethods = map[string]bool{
	http.MethodGet:    true,
	http.MethodPost:   true,
	http.MethodPut:    true,
	http.MethodDelete: true,
}

// apiEndpoint is a validated ClickUp v2 path split into segments.
type apiEndpoint struct {
	segments []string // as given (case preserved), used to build the URL
	lower    []string // lowercased, used for guard matching
	query    url.Values
}

func (e apiEndpoint) String() string {
	escaped := make([]string, len(e.segments))
	for i, s := range e.segments {
		escaped[i] = url.PathEscape(s)
	}
	p := "/" + strings.Join(escaped, "/")
	if len(e.query) > 0 {
		p += "?" + e.query.Encode()
	}
	return p
}

// parseEndpoint validates an endpoint path relative to /api/v2. It accepts an optional
// "https://api.clickup.com" and "/api/v2" prefix and an inline query string.
func parseEndpoint(raw string) (apiEndpoint, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return apiEndpoint{}, fmt.Errorf("endpoint is required")
	}

	const host = "https://api.clickup.com"
	if len(p) >= len(host) && strings.EqualFold(p[:len(host)], host) {
		p = p[len(host):]
	} else if strings.Contains(p, "://") {
		return apiEndpoint{}, fmt.Errorf("endpoint must be a ClickUp API path like '/task/{task_id}', not a URL to another host")
	}
	if strings.ContainsAny(p, "\\#") {
		return apiEndpoint{}, fmt.Errorf("endpoint contains invalid characters")
	}

	rawQuery := ""
	if i := strings.Index(p, "?"); i >= 0 {
		p, rawQuery = p[:i], p[i+1:]
	}
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return apiEndpoint{}, fmt.Errorf("invalid query string: %v", err)
	}

	p = "/" + strings.TrimLeft(p, "/")
	if strings.HasPrefix(strings.ToLower(p), "/api/v2/") || strings.EqualFold(p, "/api/v2") {
		p = p[len("/api/v2"):]
	}

	ep := apiEndpoint{query: query}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" {
			continue
		}
		decoded, err := url.PathUnescape(seg)
		if err != nil {
			return apiEndpoint{}, fmt.Errorf("invalid path segment %q: %v", seg, err)
		}
		if decoded == "." || decoded == ".." || strings.ContainsAny(decoded, "/\\") {
			return apiEndpoint{}, fmt.Errorf("endpoint must not contain relative or encoded path segments")
		}
		ep.segments = append(ep.segments, decoded)
		ep.lower = append(ep.lower, strings.ToLower(decoded))
	}
	if len(ep.segments) == 0 {
		return apiEndpoint{}, fmt.Errorf("endpoint must name a resource, e.g. '/task/{task_id}'")
	}

	// Accept task IDs in the "CU-abc123" form shown in the ClickUp UI.
	if ep.lower[0] == "task" && len(ep.segments) > 1 && strings.HasPrefix(ep.lower[1], "cu-") {
		ep.segments[1] = ep.segments[1][3:]
		ep.lower[1] = ep.lower[1][3:]
	}

	return ep, nil
}

func hasSegment(segs []string, names ...string) bool {
	for _, s := range segs {
		for _, n := range names {
			if s == n {
				return true
			}
		}
	}
	return false
}

// checkGuardrails returns an error explaining why a call is refused, or nil if it may proceed.
func checkGuardrails(method string, ep apiEndpoint, confirmDestructive bool) error {
	segs := ep.lower
	readOnly := method == http.MethodGet

	if !readOnly && hasSegment(segs, "webhook") {
		return fmt.Errorf("blocked: webhooks can only be listed (GET). Creating, editing or deleting webhooks must be done manually in ClickUp")
	}
	if !readOnly && hasSegment(segs, "user", "guest", "group") {
		return fmt.Errorf("blocked: managing workspace users, guests and user groups is not allowed through this tool")
	}
	if method == http.MethodDelete && len(segs) == 2 && hasSegment(segs[:1], "space", "folder", "list") {
		return fmt.Errorf("blocked: deleting an entire %s is not allowed through this tool; do it manually in ClickUp", segs[0])
	}
	if method == http.MethodDelete && len(segs) == 2 && segs[0] == "task" && !confirmDestructive {
		return fmt.Errorf("refused: deleting a task requires confirm_destructive=true. Prefer closing it (PUT /task/{task_id} with a closed status) or archiving it (PUT /task/{task_id} with {\"archived\": true})")
	}
	return nil
}

// addQueryParams merges a JSON object of query parameters into q. Array values become repeated keys.
func addQueryParams(q url.Values, params map[string]any) error {
	for k, v := range params {
		values, ok := v.([]any)
		if !ok {
			values = []any{v}
		}
		for _, item := range values {
			switch item.(type) {
			case string, float64, bool, json.Number:
				q.Add(k, fmt.Sprint(item))
			default:
				return fmt.Errorf("query_params[%q] must be a string, number, boolean or array of those", k)
			}
		}
	}
	return nil
}

// requestBody converts the body argument (a JSON object/array, or a JSON string) into raw JSON.
func requestBody(v any) (json.RawMessage, error) {
	switch b := v.(type) {
	case nil:
		return nil, nil
	case string:
		b = strings.TrimSpace(b)
		if b == "" {
			return nil, nil
		}
		if !json.Valid([]byte(b)) {
			return nil, fmt.Errorf("body must be valid JSON")
		}
		return json.RawMessage(b), nil
	default:
		data, err := json.Marshal(b)
		if err != nil {
			return nil, fmt.Errorf("body could not be encoded as JSON: %v", err)
		}
		return data, nil
	}
}

func handleAPIRequest(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	method := strings.ToUpper(strings.TrimSpace(request.GetString("method", "")))
	if !allowedMethods[method] {
		return mcp.NewToolResultError("Parameter 'method' must be one of GET, POST, PUT, DELETE"), nil
	}

	ep, err := parseEndpoint(request.GetString("endpoint", ""))
	if err != nil {
		return mcp.NewToolResultError("Invalid 'endpoint': " + err.Error()), nil
	}

	args := request.GetArguments()
	if qp, ok := args["query_params"]; ok && qp != nil {
		params, ok := qp.(map[string]any)
		if !ok {
			return mcp.NewToolResultError("Parameter 'query_params' must be an object of key/value pairs"), nil
		}
		if err := addQueryParams(ep.query, params); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}

	body, err := requestBody(args["body"])
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if body != nil && method == http.MethodGet {
		return mcp.NewToolResultError("GET requests cannot have a body; use query_params instead"), nil
	}

	if err := checkGuardrails(method, ep, request.GetBool("confirm_destructive", false)); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	c, err := getClient()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to initialize ClickUp client: %v", err)), nil
	}

	endpoint := ep.String()
	data, err := c.RawRequest(ctx, method, endpoint, body)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("%s %s failed: %v", method, endpoint, err)), nil
	}

	if len(data) == 0 {
		return mcp.NewToolResultText(fmt.Sprintf("%s %s succeeded (empty response)", method, endpoint)), nil
	}
	var parsed any
	if json.Unmarshal(data, &parsed) == nil {
		if pretty, err := json.MarshalIndent(parsed, "", "  "); err == nil {
			data = pretty
		}
	}
	return mcp.NewToolResultText(string(data)), nil
}
