# Blueprint: Standalone Local ClickUp MCP Server

A lightweight, portable Model Context Protocol (MCP) server that connects AI coding agents to ClickUp via a Personal API Token.

---

## 1. Key Objectives & Features

1. **Standalone & Portable**: Runs anywhere via `stdio` using Go (compiled native binary `clickup-mcp.exe` or go run). No dependencies on `dom` or any single codebase.
2. **Personal Token Auth**: Reads token from environment (`CLICKUP_TOKEN_DEVELOPMENT` or `CLICKUP_TOKEN`), or local config (`~/.clickup-mcp/config.json`), avoiding OAuth and third-party hosted limits.
3. **Workspace & List Knowledge Caching**:
   - Automatically caches hierarchy (`Space -> Folder -> List`) and members (`User Name -> ID`) into a local JSON cache file (e.g. `~/.clickup-mcp/cache.json`).
   - Allows agents to reference lists and users by friendly names (e.g. "Development" list, "Alex Smith" assignee) without manual ID lookups.
   - Includes a `clickup_sync_cache` tool to refresh the cache on demand when lists or members change.
4. **Focused Toolset**:
   - `clickup_create_task`: Create tasks with Markdown description, assignees, priorities, and list selection by name or ID.
   - `clickup_get_task`: Read task details, checklists, status, and subtasks.
   - `clickup_list_tasks`: Query tasks by list name/ID or status.
   - `clickup_add_comment`: Post comments or reference links to tasks.
   - `clickup_sync_cache`: Discover and cache spaces, folders, lists, and team members.
   - `clickup_check_auth`: Inspect token source and test connection.
   - `clickup_set_token`: Save personal API token to config file interactively.
   - `clickup_cache_status`: Inspect cached lists and members offline.

---

## 2. Directory Structure for the Go Project

```
my-clickup-api-mcp/
├── clickup-mcp.exe           # Compiled high-performance single binary
├── cmd/
│   └── server/
│       └── main.go           # MCP server setup & tool handlers
├── internal/
│   ├── cache/
│   │   └── cache.go          # Local cache & config manager (~/.clickup-mcp/)
│   └── clickup/
│       └── client.go         # ClickUp v2 REST API client
├── go.mod
├── go.sum
├── clickup_local_mcp_plan.md # Architectural plan & spec
└── README.md                 # Setup & configuration instructions
```

---

## 3. Environment Variable Setup

The server prioritizes `CLICKUP_TOKEN_DEVELOPMENT`:

### PowerShell (Permanent User Level)
```powershell
[System.Environment]::SetEnvironmentVariable('CLICKUP_TOKEN_DEVELOPMENT', 'pk_your_token_here', 'User')
```

### PowerShell (Current Session)
```powershell
$env:CLICKUP_TOKEN_DEVELOPMENT = "pk_your_token_here"
```

### Command Prompt
```cmd
setx CLICKUP_TOKEN_DEVELOPMENT "pk_your_token_here"
```

---

## 4. Universal IDE/Agent Configuration

### Antigravity / Claude Desktop / Codex / Cursor

In your IDE or agent MCP config (`mcp_config.json`, `~/.claude.json`, or Codex config):

```json
{
  "mcpServers": {
    "my-clickup": {
      "command": "C:\\Users\\<username>\\go\\bin\\clickup-mcp.exe"
    }
  }
}
```

---

## 5. How This Solves Goals Across Projects

1. **Zero Dom Coupling**: It lives entirely in its own independent repo.
2. **Multi-Project Ready**: Whenever you open any project, the agent can call `clickup_create_task` or `clickup_get_task`.
3. **Knows Workspace Structure Automatically**: Stores the `Development` list ID and team members (`Alex Smith`, `Jane Doe`, etc.) in `~/.clickup-mcp/cache.json`.
4. **Resilient**: If ClickUp lists change, running `clickup_sync_cache` immediately updates the local knowledge without touching code.
