# ClickUp Local MCP Server (Go)

High-performance, standalone, single-binary Model Context Protocol (MCP) server for ClickUp built with Go.

---

## 1. Authentication & Environment Setup

This server expects your ClickUp Personal API Token. It resolves the token in the following priority:

1. **`CLICKUP_TOKEN_DEVELOPMENT`** (Recommended environment variable for developers)
2. **`CLICKUP_TOKEN`** (Standard environment variable fallback)
3. **`~/.clickup-mcp/config.json`** (Config file set interactively via the agent or tool)

### Setting the Environment Variable

#### Windows (PowerShell - Permanent User Level)
```powershell
[System.Environment]::SetEnvironmentVariable('CLICKUP_TOKEN_DEVELOPMENT', 'pk_your_token_here', 'User')
```

#### Windows (PowerShell - Current Session Only)
```powershell
$env:CLICKUP_TOKEN_DEVELOPMENT = "pk_your_token_here"
```

#### Windows (Command Prompt - Permanent)
```cmd
setx CLICKUP_TOKEN_DEVELOPMENT "pk_your_token_here"
```

#### Linux / macOS / Bash
```bash
export CLICKUP_TOKEN_DEVELOPMENT="pk_your_token_here"
# Add to ~/.bashrc or ~/.zshrc for persistence
```

> **Where to get your token**: In ClickUp, go to:
> **Settings ➔ Apps ➔ API Token ➔ Generate** (starts with `pk_...`).

---

## 2. Interactive Token Setup via Agent / MCP

If the user has not set the environment variable, any tool call will prompt with clear setup instructions. Alternatively, the agent can directly ask the user for their token and save it using:

```
clickup_set_token(token="pk_your_token_here")
```

This persists the token securely into `~/.clickup-mcp/config.json`, allowing the MCP server to authenticate across sessions without requiring a shell restart.

You can verify connection status at any time with:
```
clickup_check_auth()
```

---

## 3. Build, Install & Release

### Local Build & Install
```bash
# Recommended: Installs directly to %GOPATH%/bin (bypasses Windows App Control policy on D:)
go install ./cmd/clickup-mcp
```

### Create a Release (Conventional CLI)
Run the automated release script (builds optimized binary, generates `.zip`, tags git, and creates a GitHub Release with attached assets):

```powershell
# Releases next patch version (e.g. v1.0.0 -> v1.0.1)
.\scripts\release.ps1

# Or specify a custom version
.\scripts\release.ps1 -Version v1.0.0
```

> **Automated GitHub Actions CI/CD**: Whenever any git tag matching `v*` is pushed (`git push origin v1.0.0`), GitHub Actions will also build cross-platform binaries (Windows, Linux, macOS) and attach them directly to the GitHub Release.

---

## 4. Tools Exposed

1. **`clickup_set_token`**:
   Saves or updates the personal API token into `~/.clickup-mcp/config.json`.
2. **`clickup_check_auth`**:
   Tests authentication against the ClickUp API, displays active workspace info, and indicates the token source.
3. **`clickup_sync_cache`**:
   Discovers and caches workspace hierarchy (spaces, folders, lists), team members, and space tags locally in `~/.clickup-mcp/cache.json`. Run this on initial setup. Afterwards the cache refreshes itself: if a list or assignee name isn't found, the server re-syncs once and retries before failing.
4. **`clickup_create_task`**:
   Creates a task or subtask with `name`, `list` (friendly name like `"Development"` or numeric ID; optional if `parent` is provided), `parent` (optional parent task ID to create as a subtask), `due_date` (optional: YYYY-MM-DD, ISO-8601, or Unix timestamp in milliseconds), `markdown_description`, `priority` (1: Urgent, 2: High, 3: Normal, 4: Low), `assignee_names` (comma-separated, e.g. `"Alex Smith, Jane Doe"`), `status`, and `tags`.
5. **`clickup_get_task`**:
   Fetches full task details, descriptions, checklists, and subtasks by task ID (`CU-z8tj1he3cp` or `z8tj1he3cp`).
6. **`clickup_list_tasks`**:
   Lists tasks in a list (by name or ID) with status filter and pagination.
7. **`clickup_add_comment`**:
   Adds comments to a ClickUp task.
8. **`clickup_cache_status`**:
   Inspects the local cache content (lists, members, spaces, tags) without calling the ClickUp API.
9. **`clickup_list_tags`**:
   Lists available tags across spaces from cache or live API, with optional space filter.
10. **`clickup_api_request`**:
    Generic escape hatch for any ClickUp API v2 endpoint not covered above (updating tasks, checklists, custom fields, dependencies, time tracking, views…). Takes `method` (`GET`/`POST`/`PUT`/`DELETE`), `endpoint` relative to `/api/v2` (e.g. `/task/abc123`), optional `query_params` and `body` objects, and `confirm_destructive`.

    Guardrails:
    | Action | Rule |
    | :--- | :--- |
    | `DELETE /space/{id}`, `/folder/{id}`, `/list/{id}` | Blocked |
    | Changes to workspace users, guests, or user groups | Blocked (reading is allowed) |
    | Creating, editing, or deleting webhooks | Blocked (listing with `GET` is allowed) |
    | `DELETE /task/{id}` | Requires `confirm_destructive: true` |
    | Everything else | Allowed |

11. **`clickup_search_docs`**, **`clickup_get_doc`**, **`clickup_get_page`** (read-only):
    List Docs (filter by location or creator), get a Doc with its page tree, or read a page's Markdown content. `doc` accepts a Doc ID or a Doc URL (`https://app.clickup.com/<workspace>/v/dc/<doc_id>/<page_id>`).
12. **`clickup_create_doc`**:
    Creates a Doc in the workspace, a space, a folder or a list (`parent_type` + `parent` name or ID), with a first page (`page_name`, `page_sub_title`, Markdown `content`). Visibility is always ClickUp's default for the location; previews and results state it.
13. **`clickup_create_page`**:
    Adds a page or subpage (`parent_page`) to an existing Doc.
14. **`clickup_edit_page`**:
    Renames a page, changes its subtitle, or replaces, appends to or prepends to its content (`content_edit_mode`).
15. **`clickup_soft_archive`**:
    Marks pages as archived (or unmarks them) by adding or removing an `[Archived] ` prefix on their names: one page with or without its subpages, or every page of a Doc. **Not a real archive**: ClickUp's API cannot archive or delete Docs or pages, so they stay in place and in search. Content and visibility are untouched. Same confirmation rule as editing a page.
16. **`clickup_doc_always_edit`**:
    `grant`, `revoke` or `list` "always edit" for Docs and pages this server created.

### Docs vs pages

A **Doc** is a container placed in the workspace, a space, a folder or a list, with its own sharing settings. Its text lives in **pages**; a Doc can have many pages and nested subpages. The ClickUp API (v3) can create Docs and create, read and edit pages, but cannot rename, archive or delete a Doc, or archive or delete a page; do that by hand in ClickUp.

### Visibility

This server never sets visibility: a Doc gets ClickUp's default for its location, and pages follow their Doc. Every create and edit preview and result says what the visibility is (ClickUp reports it as a `public` true/false flag). Setting `PRIVATE` on a Doc inside a space was refused by ClickUp with a 403 in testing, which is one reason the option was removed.

### Confirmation rules for Docs

Writes to Docs are two-step, enforced by the server:

1. Call the tool **without** `confirm_token`. Nothing is written; the tool returns a preview (for an edit, a diff of the change) and a one-time token.
2. The agent shows the preview, asks the user, and calls again with the **same arguments** plus `confirm_token` only after the user says yes.

A token is single-use, expires after 30 minutes, and is bound to the exact request: changing anything (content, location, mode) invalidates it. An approved edit is also refused if the page changed in ClickUp after the preview, so it can't overwrite newer text.

| Action | Rule |
| :--- | :--- |
| Create a Doc | Always confirm |
| Add a page | Always confirm, except in a Doc this server created with "always edit" on |
| Edit a page | Always confirm, except a page this server created with "always edit" on for it or its Doc |
| Soft-archive or unarchive pages | Same as editing a page |
| Turn "always edit" on | Confirm; refused for Docs and pages this server did not create |
| Turn "always edit" off | Immediate |

Edit diffs treat list markers as equal (`- item` and ClickUp's stored `*   item`), so only real text changes show.

`preview: true` forces a preview even where "always edit" would allow writing directly. Pages that other people add to a Doc this server created are never covered by "always edit". The record of what this server created is kept in `~/.clickup-mcp/docs.json`. The same rules are sent to every MCP client as server instructions.

### Name resolution

Tools that take a `list` accept an exact list name, a numeric list ID, or a partial name. A partial name is only used when it matches exactly one list; if it matches several (e.g. `"Dev"` matching both `Development` and `DevOps`, or the same list name in two spaces), the tool returns an error listing the candidates instead of guessing.

`assignee_names` work the same way: an exact username or email always wins, and a partial name (e.g. `"Al"`) is only used when it matches exactly one member. Ambiguous names fail before the task is created, listing the matching members.

---

## 5. Configuration in AI IDEs & Agents

### Antigravity / Claude Desktop / Codex / Cursor

Add to your `mcp_config.json` or `~/.claude.json`:

```json
{
  "mcpServers": {
    "my-clickup": {
      "command": "C:\\Users\\<username>\\go\\bin\\clickup-mcp.exe"
    }
  }
}
```

Or pass `CLICKUP_TOKEN_DEVELOPMENT` explicitly in `env`:

```json
{
  "mcpServers": {
    "my-clickup": {
      "command": "C:\\Users\\<username>\\go\\bin\\clickup-mcp.exe",
      "env": {
        "CLICKUP_TOKEN_DEVELOPMENT": "pk_your_token_here"
      }
    }
  }
}
```

---

## 6. Typical Agent Interaction Flow

1. **Agent checks auth**:
   Agent calls `clickup_check_auth()`.
2. **If missing**:
   Agent prompts user: *"Please provide your ClickUp API Token (from Settings ➔ Apps ➔ API Token)"* or tells them to run:
   ```powershell
   [System.Environment]::SetEnvironmentVariable('CLICKUP_TOKEN_DEVELOPMENT', '<token>', 'User')
   ```
3. **If user pastes it into chat**:
   Agent calls `clickup_set_token(token="...")`.
4. **Agent syncs cache once**:
   Agent calls `clickup_sync_cache()`.
5. **Agent creates tasks seamlessly**:
   Agent calls `clickup_create_task(list="Development", name="...", assignee_names="Alex Smith")`.
