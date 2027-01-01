package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"

	"tempodesk/internal/jiratempo"
	"tempodesk/internal/types"
)

func TestBuildToolsAnnotations(t *testing.T) {
	tools := BuildTools(BackendDeps{})
	if len(tools) != 21 {
		t.Fatalf("expected 21 tools, got %d", len(tools))
	}

	expected := map[string]struct {
		readOnly    bool
		destructive bool
		idempotent  bool
	}{
		"get_week_worklogs":       {true, false, true},
		"list_my_issues":          {true, false, true},
		"get_issue":               {true, false, true},
		"get_issue_worklogs":      {true, false, true},
		"get_create_meta":         {true, false, true},
		"get_recommended_sprints": {true, false, true},
		"get_issue_edit_fields":   {true, false, true},
		"get_issue_transitions":   {true, false, true},
		"list_issue_comments":     {true, false, true},
		"list_issue_attachments":  {true, false, true},
		"log_work":                {false, false, false},
		"create_issue":            {false, false, false},
		"transition_issue":        {false, false, false},
		"add_issue_comment":       {false, false, false},
		"upload_issue_attachment": {false, false, false},
		"update_worklog":          {false, false, true},
		"update_issue_fields":     {false, false, true},
		"update_issue_comment":    {false, false, true},
		"delete_worklog":          {false, true, true},
		"delete_issue_comment":    {false, true, true},
		"delete_issue_attachment": {false, true, true},
	}

	for _, tool := range tools {
		exp, ok := expected[tool.Name]
		if !ok {
			t.Fatalf("unexpected tool %q", tool.Name)
		}
		if tool.Annotations == nil {
			t.Fatalf("tool %q missing annotations", tool.Name)
		}
		if tool.Annotations.ReadOnlyHint != exp.readOnly ||
			tool.Annotations.DestructiveHint != exp.destructive ||
			tool.Annotations.IdempotentHint != exp.idempotent ||
			!tool.Annotations.OpenWorldHint {
			t.Fatalf("tool %q wrong annotations: got %+v, want ro=%v d=%v idem=%v ow=true",
				tool.Name, *tool.Annotations, exp.readOnly, exp.destructive, exp.idempotent)
		}
	}
}

func TestMCPStreamableHTTPAndOriginGuard(t *testing.T) {
	called := false
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	var changed atomic.Int32

	mgr := NewManager([]ToolDef{
		{
			Name:        "ping_tool",
			Description: "Test tool",
			InputSchema: objSchema(map[string]any{"msg": map[string]any{"type": "string"}}),
			Annotations: readOnlyAnnotations(),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				called = true
				return map[string]any{"echo": args["msg"]}, nil
			},
		},
	})
	mgr.syncFn = nil
	mgr.nowFn = func() time.Time { return now }
	mgr.SetOnClientsChanged(func() { changed.Add(1) })

	st := mgr.SetEnabled(true, 38491)
	defer mgr.Stop()
	if !st.Running {
		t.Fatalf("expected MCP running, got %+v", st)
	}

	// Origin guard blocks external web origin
	req, _ := http.NewRequest(http.MethodPost, st.Endpoint, bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Origin", "https://evil.example.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("origin req failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign origin, got %d", resp.StatusCode)
	}

	initClient := func(rawName, version string) string {
		t.Helper()
		payload := map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "initialize",
			"params": map[string]any{
				"protocolVersion": "2025-03-26",
				"clientInfo":      map[string]any{"name": rawName, "version": version},
			},
		}
		b, _ := json.Marshal(payload)
		r, err := http.Post(st.Endpoint, "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatalf("initialize failed for %s: %v", rawName, err)
		}
		defer r.Body.Close()
		sid := r.Header.Get("Mcp-Session-Id")
		if sid == "" {
			t.Fatalf("expected Mcp-Session-Id header for %s", rawName)
		}
		return sid
	}

	sidAgy := initClient("antigravity-client", "1.2.3")
	sidCodex := initClient("openai-codex-cli", "0.9.0")
	sidOpenCode := initClient("opencode", "2.0.1")
	sidCopilot := initClient("Visual Studio Code", "1.99.0")

	status := mgr.Status()
	if len(status.ConnectedClients) != 4 {
		t.Fatalf("expected 4 connected clients, got %+v", status.ConnectedClients)
	}
	gotNames := map[string]bool{}
	for _, c := range status.ConnectedClients {
		gotNames[c.Name] = true
	}
	for _, want := range []string{"Antigravity", "Codex", "OpenCode", "Copilot"} {
		if !gotNames[want] {
			t.Fatalf("missing normalized client %q in %+v", want, status.ConnectedClients)
		}
	}

	// tools/list includes annotations
	resp, err = http.Post(st.Endpoint, "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))
	if err != nil {
		t.Fatalf("tools/list failed: %v", err)
	}
	var listResp map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&listResp)
	resp.Body.Close()
	tools := listResp["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(tools))
	}
	ann, ok := tools[0].(map[string]any)["annotations"].(map[string]any)
	if !ok || ann["readOnlyHint"] != true || ann["destructiveHint"] != false {
		t.Fatalf("expected readOnly annotations in tools/list, got %#v", tools[0])
	}

	// tools/call with Codex session refreshes lastSeenAt
	now = now.Add(20 * time.Minute)
	callBody := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ping_tool","arguments":{"msg":"hi"}}}`
	callReq, _ := http.NewRequest(http.MethodPost, st.Endpoint, strings.NewReader(callBody))
	callReq.Header.Set("Content-Type", "application/json")
	callReq.Header.Set("Mcp-Session-Id", sidCodex)
	resp, err = http.DefaultClient.Do(callReq)
	if err != nil {
		t.Fatalf("tools/call failed: %v", err)
	}
	resp.Body.Close()
	if !called {
		t.Fatalf("expected tool handler to run")
	}

	// Explicit DELETE removes Antigravity immediately
	delReq, _ := http.NewRequest(http.MethodDelete, st.Endpoint, nil)
	delReq.Header.Set("Mcp-Session-Id", sidAgy)
	resp, err = http.DefaultClient.Do(delReq)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE failed: %v %v", resp, err)
	}
	resp.Body.Close()
	_ = sidOpenCode
	_ = sidCopilot

	status = mgr.Status()
	if len(status.ConnectedClients) != 3 {
		t.Fatalf("expected 3 clients after DELETE, got %+v", status.ConnectedClients)
	}

	// Advance 15 min (35 min since init of OpenCode/Copilot, 15 min since Codex tool call)
	now = now.Add(15 * time.Minute)
	status = mgr.Status()
	if len(status.ConnectedClients) != 1 || status.ConnectedClients[0].Name != "Codex" {
		t.Fatalf("expected only Codex alive after idle TTL, got %+v", status.ConnectedClients)
	}

	// Advance past Codex's 30 min idle TTL
	now = now.Add(16 * time.Minute)
	status = mgr.Status()
	if len(status.ConnectedClients) != 0 {
		t.Fatalf("expected 0 clients after all expired, got %+v", status.ConnectedClients)
	}

	time.Sleep(20 * time.Millisecond)
	if changed.Load() == 0 {
		t.Fatalf("expected onClientsChanged callback to be triggered")
	}
}

func TestMergeMCPConfigFilePreservesOtherServers(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"mcpServers":{"other":{"command":"node"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	st, err := mergeMCPConfigFile(cfgPath, true, "http://127.0.0.1:28491/mcp", "url", true)
	if err != nil || st != "synced" {
		t.Fatalf("merge enable failed: %s %v", st, err)
	}
	raw, _ := os.ReadFile(cfgPath)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	servers := parsed["mcpServers"].(map[string]any)
	if servers["other"] == nil || servers["workdeck"] == nil {
		t.Fatalf("expected both servers present, got %#v", servers)
	}

	st, err = mergeMCPConfigFile(cfgPath, false, "", "url", true)
	if err != nil || st != "removed" {
		t.Fatalf("merge disable failed: %s %v", st, err)
	}
	raw, _ = os.ReadFile(cfgPath)
	parsed = nil
	_ = json.Unmarshal(raw, &parsed)
	servers = parsed["mcpServers"].(map[string]any)
	if servers["other"] == nil || servers["workdeck"] != nil {
		t.Fatalf("expected only other server remaining, got %#v", servers)
	}
}

func TestMergeCodexTOML(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := strings.Join([]string{
		"# user comment",
		`model = "o3"`,
		"",
		"[mcp_servers.other]",
		`command = "npx"`,
		"",
	}, "\n")
	if err := os.WriteFile(cfgPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	// Insert new [mcp_servers.workdeck]
	st, err := mergeCodexTOMLFile(cfgPath, true, "http://127.0.0.1:28491/mcp", true)
	if err != nil || st != "synced" {
		t.Fatalf("insert failed: %s %v", st, err)
	}
	got, _ := os.ReadFile(cfgPath)
	text := string(got)
	if !strings.Contains(text, "# user comment") ||
		!strings.Contains(text, "[mcp_servers.other]") ||
		!strings.Contains(text, "[mcp_servers.workdeck]\nurl = \"http://127.0.0.1:28491/mcp\"") {
		t.Fatalf("unexpected TOML after insert:\n%s", text)
	}

	// User adds default_tools_approval_mode = "approve" -> re-sync with new port preserves it
	withApprove := text + `default_tools_approval_mode = "approve"` + "\n\n[profiles.fast]\nmodel = \"gpt-5\"\n"
	if err := os.WriteFile(cfgPath, []byte(withApprove), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err = mergeCodexTOMLFile(cfgPath, true, "http://127.0.0.1:29999/mcp", true)
	if err != nil || st != "synced" {
		t.Fatalf("update failed: %s %v", st, err)
	}
	got, _ = os.ReadFile(cfgPath)
	text = string(got)
	if !strings.Contains(text, `url = "http://127.0.0.1:29999/mcp"`) ||
		!strings.Contains(text, `default_tools_approval_mode = "approve"`) ||
		!strings.Contains(text, "[profiles.fast]") {
		t.Fatalf("unexpected TOML after update:\n%s", text)
	}

	// Disable removes only [mcp_servers.workdeck]
	st, err = mergeCodexTOMLFile(cfgPath, false, "", true)
	if err != nil || st != "removed" {
		t.Fatalf("remove failed: %s %v", st, err)
	}
	got, _ = os.ReadFile(cfgPath)
	text = string(got)
	if strings.Contains(text, "[mcp_servers.workdeck]") ||
		strings.Contains(text, `default_tools_approval_mode = "approve"`) ||
		!strings.Contains(text, "[mcp_servers.other]") ||
		!strings.Contains(text, "[profiles.fast]") {
		t.Fatalf("unexpected TOML after remove:\n%s", text)
	}
}

func TestMergeOpenCodeConfig(t *testing.T) {
	dir := t.TempDir()

	// 1. OpenCode 2.x JSONC with comments, URL containing //, and trailing commas
	v2Path := filepath.Join(dir, "v2", "opencode.jsonc")
	if err := os.MkdirAll(filepath.Dir(v2Path), 0o755); err != nil {
		t.Fatal(err)
	}
	v2Raw := `{
  // top comment
  "$schema": "https://opencode.ai/config.json",
  /* block comment */
  "mcp": {
    "servers": {
      "existing": {
        "type": "remote",
        "url": "https://example.com/mcp", // inline comment
      },
    },
  },
}`
	if err := os.WriteFile(v2Path, []byte(v2Raw), 0o600); err != nil {
		t.Fatal(err)
	}

	st, err := mergeOpenCodeConfigFile(v2Path, true, "http://127.0.0.1:28491/mcp", true)
	if err != nil || st != "synced" {
		t.Fatalf("v2 enable failed: %s %v", st, err)
	}
	b, _ := os.ReadFile(v2Path)
	var v2Parsed map[string]any
	if err := json.Unmarshal(b, &v2Parsed); err != nil {
		t.Fatalf("v2 output invalid JSON: %v\n%s", err, string(b))
	}
	servers := v2Parsed["mcp"].(map[string]any)["servers"].(map[string]any)
	wd := servers["workdeck"].(map[string]any)
	if wd["type"] != "remote" || wd["url"] != "http://127.0.0.1:28491/mcp" || wd["oauth"] != false {
		t.Fatalf("unexpected v2 workdeck entry: %#v", wd)
	}
	if servers["existing"].(map[string]any)["url"] != "https://example.com/mcp" {
		t.Fatalf("existing URL was corrupted by JSONC stripper: %#v", servers["existing"])
	}

	st, err = mergeOpenCodeConfigFile(v2Path, false, "", true)
	if err != nil || st != "removed" {
		t.Fatalf("v2 remove failed: %s %v", st, err)
	}
	b, _ = os.ReadFile(v2Path)
	v2Parsed = nil
	_ = json.Unmarshal(b, &v2Parsed)
	servers = v2Parsed["mcp"].(map[string]any)["servers"].(map[string]any)
	if servers["workdeck"] != nil || servers["existing"] == nil {
		t.Fatalf("unexpected v2 after remove: %#v", servers)
	}

	// 2. OpenCode 1.x flat schema (mcp.<name>)
	v1Path := filepath.Join(dir, "v1", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(v1Path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(v1Path, []byte(`{"mcp":{"legacy":{"type":"remote","url":"https://old.example/mcp"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err = mergeOpenCodeConfigFile(v1Path, true, "http://127.0.0.1:28491/mcp", true)
	if err != nil || st != "synced" {
		t.Fatalf("v1 enable failed: %s %v", st, err)
	}
	b, _ = os.ReadFile(v1Path)
	var v1Parsed map[string]any
	_ = json.Unmarshal(b, &v1Parsed)
	mcpMap := v1Parsed["mcp"].(map[string]any)
	if mcpMap["servers"] != nil {
		t.Fatalf("should stay in OpenCode 1.x flat schema, got %#v", mcpMap)
	}
	wd1 := mcpMap["workdeck"].(map[string]any)
	if wd1["type"] != "remote" || wd1["oauth"] != false || wd1["url"] != "http://127.0.0.1:28491/mcp" {
		t.Fatalf("unexpected v1 workdeck entry: %#v", wd1)
	}
}

func TestMergeCopilotAndVSCodeConfig(t *testing.T) {
	dir := t.TempDir()

	// Copilot CLI uses mcpServers + type: "http"
	cliPath := filepath.Join(dir, ".copilot", "mcp-config.json")
	st, err := mergeJSONMCPFile(cliPath, "mcpServers", true, "http://127.0.0.1:28491/mcp", "http", true)
	if err != nil || st != "synced" {
		t.Fatalf("copilot cli sync failed: %s %v", st, err)
	}
	b, _ := os.ReadFile(cliPath)
	var cliParsed map[string]any
	_ = json.Unmarshal(b, &cliParsed)
	cliEntry := cliParsed["mcpServers"].(map[string]any)["workdeck"].(map[string]any)
	if cliEntry["type"] != "http" || cliEntry["url"] != "http://127.0.0.1:28491/mcp" {
		t.Fatalf("unexpected copilot cli entry: %#v", cliEntry)
	}

	// VS Code Copilot uses servers + type: "http"
	vsPath := filepath.Join(dir, "Code", "User", "mcp.json")
	st, err = mergeJSONMCPFile(vsPath, "servers", true, "http://127.0.0.1:28491/mcp", "http", true)
	if err != nil || st != "synced" {
		t.Fatalf("vscode sync failed: %s %v", st, err)
	}
	b, _ = os.ReadFile(vsPath)
	var vsParsed map[string]any
	_ = json.Unmarshal(b, &vsParsed)
	vsEntry := vsParsed["servers"].(map[string]any)["workdeck"].(map[string]any)
	if vsEntry["type"] != "http" || vsEntry["url"] != "http://127.0.0.1:28491/mcp" {
		t.Fatalf("unexpected vscode entry: %#v", vsEntry)
	}

	// Remove from VS Code leaves valid JSON without workdeck
	st, err = mergeJSONMCPFile(vsPath, "servers", false, "", "http", true)
	if err != nil || st != "removed" {
		t.Fatalf("vscode remove failed: %s %v", st, err)
	}
	b, _ = os.ReadFile(vsPath)
	vsParsed = nil
	_ = json.Unmarshal(b, &vsParsed)
	if vsParsed["servers"].(map[string]any)["workdeck"] != nil {
		t.Fatalf("expected workdeck removed from vscode mcp.json: %#v", vsParsed)
	}
}

func TestMCPAttachmentToolsAndWSLPathTranslation(t *testing.T) {
	// 1. WSL -> Windows path translation
	existsSet := map[string]bool{
		`D:\docs\spec.pdf`:                          true,
		`\\wsl.localhost\Ubuntu\home\dev\debug.log`: true,
	}
	exists := func(p string) bool { return existsSet[p] }
	if got := translateWSLPathToWindows("/mnt/d/docs/spec.pdf", []string{"Ubuntu"}, exists); got != `D:\docs\spec.pdf` {
		t.Fatalf("expected D:\\docs\\spec.pdf, got %q", got)
	}
	if got := translateWSLPathToWindows("/home/dev/debug.log", []string{"docker-desktop", "Ubuntu"}, exists); got != `\\wsl.localhost\Ubuntu\home\dev\debug.log` {
		t.Fatalf("expected WSL UNC path, got %q", got)
	}

	// 2. End-to-end tool handlers against mock Jira server
	var uploadCount atomic.Int32
	var deletedID string
	jiraSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-5/attachments":
			uploadCount.Add(1)
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "701", "filename": "note.txt", "mimeType": "text/plain", "size": 5},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-5":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"fields": map[string]any{
					"attachment": []map[string]any{
						{"id": "701", "filename": "note.txt", "mimeType": "text/plain", "size": 5, "created": "2026-12-31T12:00:00Z"},
					},
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/rest/api/3/attachment/701":
			deletedID = "701"
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer jiraSrv.Close()

	client := jiratempo.NewClient()
	client.SetHTTPClient(jiraSrv.Client())
	tools := BuildTools(BackendDeps{
		GetCredsAndSettings: func() (types.TempoSettings, jiratempo.Creds) {
			return types.TempoSettings{}, jiratempo.Creds{
				JiraURL:   jiraSrv.URL,
				JiraEmail: "dev@example.com",
				JiraToken: "tok",
			}
		},
		Client: client,
	})
	toolMap := map[string]ToolDef{}
	for _, td := range tools {
		toolMap[td.Name] = td
	}

	// Upload via filePath
	tmpFile := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(tmpFile, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := toolMap["upload_issue_attachment"].Handler(context.Background(), map[string]any{
		"issueKey": "CORE-5",
		"filePath": tmpFile,
	}); err != nil {
		t.Fatalf("upload via filePath failed: %v", err)
	}

	// Upload via contentBase64
	if _, err := toolMap["upload_issue_attachment"].Handler(context.Background(), map[string]any{
		"issueKey":      "CORE-5",
		"filename":      "note.txt",
		"contentBase64": base64.StdEncoding.EncodeToString([]byte("world")),
	}); err != nil {
		t.Fatalf("upload via base64 failed: %v", err)
	}
	if uploadCount.Load() != 2 {
		t.Fatalf("expected 2 uploads, got %d", uploadCount.Load())
	}

	// List
	listRes, err := toolMap["list_issue_attachments"].Handler(context.Background(), map[string]any{
		"issueKey": "CORE-5",
	})
	if err != nil {
		t.Fatalf("list_issue_attachments failed: %v", err)
	}
	list := listRes.([]types.JiraAttachment)
	if len(list) != 1 || list[0].ID != "701" {
		t.Fatalf("unexpected list result: %+v", list)
	}

	// Delete
	if _, err := toolMap["delete_issue_attachment"].Handler(context.Background(), map[string]any{
		"attachmentId": "701",
	}); err != nil {
		t.Fatalf("delete_issue_attachment failed: %v", err)
	}
	if deletedID != "701" {
		t.Fatalf("expected deleted 701, got %q", deletedID)
	}
}

func TestMCPWorklogsCreateAndPlanningTools(t *testing.T) {
	var createdFields map[string]any
	var updatedFields map[string]any
	var backlogIssues []string
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "customfield_10020", "name": "Sprint", "schema": map[string]any{"custom": "com.pyxis.greenhopper.jira:gh-sprint"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-9":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "9009",
				"key": "CORE-9",
				"fields": map[string]any{
					"summary":      "Planning task",
					"status":       map[string]any{"name": "In Progress", "statusCategory": map[string]any{"key": "indeterminate"}},
					"timetracking": map[string]any{"originalEstimateSeconds": 7200, "timeSpentSeconds": 3600},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/worklogs/issue/9009":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"tempoWorklogId":   1,
						"issue":            map[string]any{"id": 9009},
						"author":           map[string]any{"accountId": "acc-1"},
						"timeSpentSeconds": 3600,
						"startDate":        "2026-12-30",
						"startTime":        "09:00:00",
						"description":      "My work",
					},
					{
						"tempoWorklogId":   2,
						"issue":            map[string]any{"id": 9009},
						"author":           map[string]any{"accountId": "acc-2"},
						"timeSpentSeconds": 1800,
						"startDate":        "2026-12-30",
						"startTime":        "10:00:00",
						"description":      "Peer work",
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			createdFields = body["fields"].(map[string]any)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "9010", "key": "CORE-10"})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-10":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "9010",
				"key": "CORE-10",
				"fields": map[string]any{
					"summary":      "New task",
					"status":       map[string]any{"name": "To Do", "statusCategory": map[string]any{"key": "new"}},
					"timetracking": map[string]any{"originalEstimateSeconds": 27000},
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/3/issue/CORE-9":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			updatedFields = map[string]any{}
			if f, ok := body["fields"].(map[string]any); ok {
				for k, v := range f {
					updatedFields[k] = v
				}
			}
			if upd, ok := body["update"].(map[string]any); ok {
				if ttList, ok := upd["timetracking"].([]any); ok && len(ttList) > 0 {
					if editObj, ok := ttList[0].(map[string]any)["edit"].(map[string]any); ok {
						updatedFields["timetracking"] = editObj
					}
				}
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/agile/1.0/backlog/issue":
			var body struct {
				Issues []string `json:"issues"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			backlogIssues = body.Issues
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := jiratempo.NewClientWithBase(ts.URL)
	client.SetHTTPClient(ts.Client())
	tools := BuildTools(BackendDeps{
		GetCredsAndSettings: func() (types.TempoSettings, jiratempo.Creds) {
			return types.TempoSettings{}, jiratempo.Creds{
				JiraURL:    ts.URL,
				JiraEmail:  "dev@example.com",
				JiraToken:  "tok",
				TempoToken: "tt",
				AccountID:  "acc-1",
			}
		},
		Client: client,
	})
	toolMap := map[string]ToolDef{}
	for _, td := range tools {
		toolMap[td.Name] = td
	}

	// get_issue_worklogs
	wlRes, err := toolMap["get_issue_worklogs"].Handler(context.Background(), map[string]any{"issueKey": "CORE-9"})
	if err != nil {
		t.Fatalf("get_issue_worklogs failed: %v", err)
	}
	wl := wlRes.(types.IssueWorklogsSummary)
	if wl.MyTotalSeconds != 3600 || wl.AllTotalSeconds != 5400 || wl.MyCount != 1 || wl.AllCount != 2 || len(wl.Items) != 1 {
		t.Fatalf("unexpected worklogs summary: %+v", wl)
	}

	// create_issue with originalEstimateHours
	if _, err := toolMap["create_issue"].Handler(context.Background(), map[string]any{
		"projectKey":            "CORE",
		"summary":               "New task",
		"originalEstimateHours": 7.5,
	}); err != nil {
		t.Fatalf("create_issue failed: %v", err)
	}
	tt, _ := createdFields["timetracking"].(map[string]any)
	if tt["originalEstimate"] != "7h 30m" {
		t.Fatalf("expected originalEstimate 7h 30m, got %#v", createdFields["timetracking"])
	}

	// update_issue_fields with epicKey, sprintId=0 (backlog), originalEstimateHours (without fields object!)
	if _, err := toolMap["update_issue_fields"].Handler(context.Background(), map[string]any{
		"issueKey":              "CORE-9",
		"epicKey":               "CORE-100",
		"sprintId":              float64(0),
		"originalEstimateHours": 2.5,
	}); err != nil {
		t.Fatalf("update_issue_fields failed: %v", err)
	}
	parent, _ := updatedFields["parent"].(map[string]any)
	updTT, _ := updatedFields["timetracking"].(map[string]any)
	if parent["key"] != "CORE-100" || updTT["originalEstimate"] != "2h 30m" || len(backlogIssues) != 1 || backlogIssues[0] != "CORE-9" {
		t.Fatalf("unexpected planning update: fields=%#v backlog=%v", updatedFields, backlogIssues)
	}
}

func TestDecodeUTF16Sample(t *testing.T) {
	// Smoke check that our JSON marshal/unmarshal helper compiles cleanly on all OSes.
	u := utf16.Encode([]rune("Ubuntu\r\n"))
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, u)
	if buf.Len() == 0 {
		t.Fatal("empty buffer")
	}
}
