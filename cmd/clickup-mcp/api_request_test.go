package main

import (
	"net/url"
	"testing"
)

func TestGuardrails(t *testing.T) {
	cases := []struct {
		method   string
		endpoint string
		confirm  bool
		allowed  bool
	}{
		// Webhooks: list only
		{"GET", "/team/123/webhook", false, true},
		{"POST", "/team/123/webhook", false, false},
		{"PUT", "/webhook/abc", false, false},
		{"DELETE", "/webhook/abc", true, false},

		// Users, guests and groups
		{"GET", "/team/123/user/456", false, true},
		{"POST", "/team/123/user", false, false},
		{"DELETE", "/team/123/user/456", true, false},
		{"POST", "/task/abc/guest/9", false, false},
		{"PUT", "/group/xyz", false, false},

		// Hierarchy deletion
		{"DELETE", "/space/1", true, false},
		{"DELETE", "/folder/1", true, false},
		{"DELETE", "/list/1", true, false},
		{"DELETE", "/api/v2/LIST/1", true, false},
		{"DELETE", "https://api.clickup.com/api/v2/list/1", true, false},
		{"DELETE", "//list//1/", true, false},
		{"DELETE", "/list/1/task/abc", false, true}, // remove task from an extra list

		// Task deletion needs confirmation
		{"DELETE", "/task/abc", false, false},
		{"DELETE", "/task/CU-abc", false, false},
		{"DELETE", "/task/abc", true, true},

		// Everyday operations
		{"PUT", "/task/abc", false, true},
		{"POST", "/list/1/task", false, true},
		{"POST", "/task/abc/checklist", false, true},
		{"DELETE", "/comment/1", false, true},
		{"GET", "/team/123/space", false, true},
	}

	for _, tc := range cases {
		ep, err := parseEndpoint(tc.endpoint)
		if err != nil {
			t.Errorf("%s %s: unexpected parse error: %v", tc.method, tc.endpoint, err)
			continue
		}
		err = checkGuardrails(tc.method, ep, tc.confirm)
		if allowed := err == nil; allowed != tc.allowed {
			t.Errorf("%s %s (confirm=%v): allowed=%v, want %v (err: %v)", tc.method, tc.endpoint, tc.confirm, allowed, tc.allowed, err)
		}
	}
}

func TestParseEndpointRejects(t *testing.T) {
	for _, raw := range []string{
		"",
		"/",
		"/api/v2",
		"https://evil.example.com/task/1",
		"/task/../list/1",
		"/task/%2e%2e/list/1",
		"/list%2F1",
		"/task\\1",
	} {
		if _, err := parseEndpoint(raw); err == nil {
			t.Errorf("parseEndpoint(%q) = nil error, want rejection", raw)
		}
	}
}

func TestParseEndpointString(t *testing.T) {
	ep, err := parseEndpoint("api/v2/task/CU-abc123?include_subtasks=true")
	if err != nil {
		t.Fatal(err)
	}
	if err := addQueryParams(ep.query, map[string]any{"statuses[]": []any{"open", "in progress"}, "page": float64(2)}); err != nil {
		t.Fatal(err)
	}
	got := ep.String()
	want := "/task/abc123?" + url.Values{
		"include_subtasks": {"true"},
		"statuses[]":       {"open", "in progress"},
		"page":             {"2"},
	}.Encode()
	if got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}
