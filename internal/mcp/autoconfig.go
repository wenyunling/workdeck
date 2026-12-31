package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"tempodesk/internal/types"
)

type clientConfigTarget struct {
	name      string
	path      string
	format    string // "json-mcp" | "codex-toml" | "opencode-json"
	rootKey   string // for "json-mcp": "mcpServers" | "servers"
	entryType string // for "json-mcp": "url" | "http"
	alwaysNew bool
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// writeFileAtomic writes bytes to path via a temp sibling file when possible,
// falling back to direct write for UNC/WSL paths where rename may fail.
func writeFileAtomic(path string, buf []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".workdeck.tmp"
	if err := os.WriteFile(tmp, buf, 0o600); err == nil {
		if rErr := os.Rename(tmp, path); rErr == nil {
			return nil
		}
		_ = os.Remove(tmp)
	}
	return os.WriteFile(path, buf, 0o600)
}

func writeJSONAtomic(path string, data map[string]any) error {
	buf, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	buf = append(buf, '\n')
	return writeFileAtomic(path, buf)
}

// stripJSONC strips // line comments, /* */ block comments, and trailing commas
// while preserving double-quoted string literals (e.g. "http://127.0.0.1:28491/mcp").
func stripJSONC(raw []byte) []byte {
	n := len(raw)
	noComments := make([]byte, 0, n)
	inString := false
	escaped := false

	for i := 0; i < n; i++ {
		c := raw[i]
		if inString {
			noComments = append(noComments, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			noComments = append(noComments, c)
			continue
		}
		if c == '/' && i+1 < n {
			next := raw[i+1]
			if next == '/' {
				i += 2
				for i < n && raw[i] != '\n' {
					i++
				}
				if i < n {
					noComments = append(noComments, '\n')
				}
				continue
			}
			if next == '*' {
				i += 2
				for i+1 < n && !(raw[i] == '*' && raw[i+1] == '/') {
					if raw[i] == '\n' {
						noComments = append(noComments, '\n')
					}
					i++
				}
				i++ // skip closing '/'
				continue
			}
		}
		noComments = append(noComments, c)
	}

	// Second pass: drop trailing commas immediately preceding '}' or ']' outside strings.
	out := make([]byte, 0, len(noComments))
	inString = false
	escaped = false
	for i := 0; i < len(noComments); i++ {
		c := noComments[i]
		if inString {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(noComments) && (noComments[j] == ' ' || noComments[j] == '\t' || noComments[j] == '\r' || noComments[j] == '\n') {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// mergeMCPConfigFile merges or removes the "workdeck" entry in a standard JSON MCP config file
// (rootKey defaults to "mcpServers", also supports "servers" for VS Code Copilot).
func mergeMCPConfigFile(path string, enabled bool, endpoint string, entryType string, createIfMissing bool) (string, error) {
	return mergeJSONMCPFile(path, "mcpServers", enabled, endpoint, entryType, createIfMissing)
}

func mergeJSONMCPFile(path string, rootKey string, enabled bool, endpoint string, entryType string, createIfMissing bool) (string, error) {
	if rootKey == "" {
		rootKey = "mcpServers"
	}
	if !enabled {
		raw, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				return "removed", nil
			}
			return "error", err
		}
		raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		clean := stripJSONC(raw)
		if len(bytes.TrimSpace(clean)) == 0 {
			return "removed", nil
		}
		var root map[string]any
		if err := json.Unmarshal(clean, &root); err != nil {
			return "error", fmt.Errorf("配置文件不是合法 JSON：%w", err)
		}
		servers, ok := root[rootKey].(map[string]any)
		if !ok {
			return "removed", nil
		}
		if _, exists := servers["workdeck"]; !exists {
			return "removed", nil
		}
		delete(servers, "workdeck")
		root[rootKey] = servers
		return "removed", writeJSONAtomic(path, root)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return "error", err
		}
		if !createIfMissing {
			return "skipped", nil
		}
		raw = nil
	}

	root := make(map[string]any)
	if len(bytes.TrimSpace(raw)) > 0 {
		raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		clean := stripJSONC(raw)
		if len(bytes.TrimSpace(clean)) > 0 {
			if err := json.Unmarshal(clean, &root); err != nil {
				return "error", fmt.Errorf("配置文件不是合法 JSON：%w", err)
			}
		}
	}

	servers, ok := root[rootKey].(map[string]any)
	if !ok || servers == nil {
		servers = make(map[string]any)
	}
	if entryType == "http" {
		servers["workdeck"] = map[string]any{
			"type": "http",
			"url":  endpoint,
		}
	} else {
		servers["workdeck"] = map[string]any{
			"url": endpoint,
		}
	}
	root[rootKey] = servers

	if err := writeJSONAtomic(path, root); err != nil {
		return "error", err
	}
	return "synced", nil
}

// isOpenCodeV1MCPMap returns true when an existing mcp map uses OpenCode 1.x flat schema
// (mcp.<name> = { type, url/command }) instead of OpenCode 2.x (mcp.servers.<name>).
func isOpenCodeV1MCPMap(mcpMap map[string]any) bool {
	if _, hasServers := mcpMap["servers"].(map[string]any); hasServers {
		return false
	}
	if len(mcpMap) == 0 {
		return false
	}
	for _, v := range mcpMap {
		obj, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if _, hasType := obj["type"]; hasType {
			return true
		}
		if _, hasURL := obj["url"]; hasURL {
			return true
		}
		if _, hasCmd := obj["command"]; hasCmd {
			return true
		}
	}
	return false
}

// mergeOpenCodeConfigFile merges or removes the "workdeck" remote MCP entry in OpenCode's
// opencode.json / opencode.jsonc file, supporting both OpenCode 2.x (mcp.servers) and 1.x (mcp).
func mergeOpenCodeConfigFile(path string, enabled bool, endpoint string, createIfMissing bool) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			if !enabled {
				return "removed", nil
			}
			if !createIfMissing {
				return "skipped", nil
			}
			raw = nil
		} else {
			return "error", err
		}
	}

	root := make(map[string]any)
	if len(bytes.TrimSpace(raw)) > 0 {
		raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		clean := stripJSONC(raw)
		if len(bytes.TrimSpace(clean)) > 0 {
			if err := json.Unmarshal(clean, &root); err != nil {
				return "error", fmt.Errorf("配置文件不是合法 JSON/JSONC：%w", err)
			}
		}
	}

	if !enabled {
		changed := false
		if mcpMap, ok := root["mcp"].(map[string]any); ok {
			if _, exists := mcpMap["workdeck"]; exists {
				delete(mcpMap, "workdeck")
				changed = true
			}
			if servers, ok := mcpMap["servers"].(map[string]any); ok {
				if _, exists := servers["workdeck"]; exists {
					delete(servers, "workdeck")
					mcpMap["servers"] = servers
					changed = true
				}
			}
			if changed {
				root["mcp"] = mcpMap
			}
		}
		if !changed {
			return "removed", nil
		}
		return "removed", writeJSONAtomic(path, root)
	}

	entry := map[string]any{
		"type":  "remote",
		"url":   endpoint,
		"oauth": false,
	}

	mcpMap, ok := root["mcp"].(map[string]any)
	if !ok || mcpMap == nil {
		mcpMap = make(map[string]any)
	}

	if isOpenCodeV1MCPMap(mcpMap) {
		mcpMap["workdeck"] = entry
	} else {
		servers, ok := mcpMap["servers"].(map[string]any)
		if !ok || servers == nil {
			servers = make(map[string]any)
		}
		servers["workdeck"] = entry
		mcpMap["servers"] = servers
	}
	root["mcp"] = mcpMap

	if err := writeJSONAtomic(path, root); err != nil {
		return "error", err
	}
	return "synced", nil
}

func isCodexWorkdeckHeader(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "[") {
		return false
	}
	closeIdx := strings.IndexByte(trimmed, ']')
	if closeIdx <= 1 {
		return false
	}
	after := strings.TrimSpace(trimmed[closeIdx+1:])
	if after != "" && !strings.HasPrefix(after, "#") {
		return false
	}
	inner := strings.TrimSpace(trimmed[1:closeIdx])
	switch inner {
	case "mcp_servers.workdeck", `mcp_servers."workdeck"`, "mcp_servers.'workdeck'":
		return true
	}
	return false
}

func isTOMLTableHeader(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "[") {
		return false
	}
	closeIdx := strings.IndexByte(trimmed, ']')
	if closeIdx <= 1 {
		return false
	}
	after := strings.TrimSpace(trimmed[closeIdx+1:])
	return after == "" || strings.HasPrefix(after, "#")
}

func isTOMLURLKey(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return false
	}
	eqIdx := strings.IndexByte(trimmed, '=')
	if eqIdx <= 0 {
		return false
	}
	key := strings.TrimSpace(trimmed[:eqIdx])
	return key == "url"
}

// mergeCodexTOMLFile safely inserts, updates, or removes [mcp_servers.workdeck]
// in Codex's config.toml without disturbing comments, other tables, or user-added
// keys (such as default_tools_approval_mode = "approve") inside the section.
func mergeCodexTOMLFile(path string, enabled bool, endpoint string, createIfMissing bool) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			if !enabled {
				return "removed", nil
			}
			if !createIfMissing {
				return "skipped", nil
			}
			raw = nil
		} else {
			return "error", err
		}
	}

	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	content := string(raw)
	eol := "\n"
	if strings.Contains(content, "\r\n") {
		eol = "\r\n"
	}
	normalized := strings.ReplaceAll(content, "\r\n", "\n")

	var lines []string
	if normalized != "" {
		lines = strings.Split(strings.TrimSuffix(normalized, "\n"), "\n")
	}

	startIdx := -1
	endIdx := len(lines)
	for i, line := range lines {
		if startIdx == -1 {
			if isCodexWorkdeckHeader(line) {
				startIdx = i
			}
		} else if isTOMLTableHeader(line) {
			endIdx = i
			break
		}
	}

	urlLine := fmt.Sprintf("url = %s", strconv.Quote(endpoint))

	if !enabled {
		if startIdx == -1 {
			return "removed", nil
		}
		updated := make([]string, 0, len(lines)-(endIdx-startIdx))
		updated = append(updated, lines[:startIdx]...)
		updated = append(updated, lines[endIdx:]...)
		// Trim trailing blank lines and collapse triple blank lines caused by removal.
		cleaned := make([]string, 0, len(updated))
		blankRun := 0
		for _, l := range updated {
			if strings.TrimSpace(l) == "" {
				blankRun++
				if blankRun > 1 {
					continue
				}
			} else {
				blankRun = 0
			}
			cleaned = append(cleaned, l)
		}
		for len(cleaned) > 0 && strings.TrimSpace(cleaned[len(cleaned)-1]) == "" {
			cleaned = cleaned[:len(cleaned)-1]
		}
		for len(cleaned) > 0 && strings.TrimSpace(cleaned[0]) == "" {
			cleaned = cleaned[1:]
		}
		out := ""
		if len(cleaned) > 0 {
			out = strings.Join(cleaned, eol) + eol
		}
		return "removed", writeFileAtomic(path, []byte(out))
	}

	if startIdx != -1 {
		foundURL := false
		for i := startIdx + 1; i < endIdx; i++ {
			if isTOMLURLKey(lines[i]) {
				lines[i] = urlLine
				foundURL = true
				break
			}
		}
		if !foundURL {
			updated := make([]string, 0, len(lines)+1)
			updated = append(updated, lines[:startIdx+1]...)
			updated = append(updated, urlLine)
			updated = append(updated, lines[startIdx+1:]...)
			lines = updated
		}
	} else {
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "[mcp_servers.workdeck]", urlLine)
	}

	out := strings.Join(lines, eol) + eol
	if err := writeFileAtomic(path, []byte(out)); err != nil {
		return "error", err
	}
	return "synced", nil
}

func appendUserHomeTargets(targets []clientConfigTarget, labelSuffix string, homeDir string, isWindows bool) []clientConfigTarget {
	if homeDir == "" {
		return targets
	}

	// 1. Antigravity (agy)
	geminiDir := filepath.Join(homeDir, ".gemini")
	if dirExists(geminiDir) || (isWindows && fileExists(filepath.Join(geminiDir, "config", "mcp_config.json"))) {
		targets = append(targets, clientConfigTarget{
			name:      fmt.Sprintf("Antigravity (%s)", labelSuffix),
			path:      filepath.Join(geminiDir, "config", "mcp_config.json"),
			format:    "json-mcp",
			rootKey:   "mcpServers",
			entryType: "url",
			alwaysNew: true,
		})
	}

	// 2. Codex
	codexDir := filepath.Join(homeDir, ".codex")
	if dirExists(codexDir) {
		targets = append(targets, clientConfigTarget{
			name:      fmt.Sprintf("Codex (%s)", labelSuffix),
			path:      filepath.Join(codexDir, "config.toml"),
			format:    "codex-toml",
			alwaysNew: true,
		})
	}

	// 3. OpenCode
	openCodeDir := filepath.Join(homeDir, ".config", "opencode")
	if dirExists(openCodeDir) {
		ocPath := filepath.Join(openCodeDir, "opencode.json")
		if jsoncPath := filepath.Join(openCodeDir, "opencode.jsonc"); fileExists(jsoncPath) {
			ocPath = jsoncPath
		}
		targets = append(targets, clientConfigTarget{
			name:      fmt.Sprintf("OpenCode (%s)", labelSuffix),
			path:      ocPath,
			format:    "opencode-json",
			alwaysNew: true,
		})
	}

	// 4. Copilot CLI
	copilotDir := filepath.Join(homeDir, ".copilot")
	if dirExists(copilotDir) {
		targets = append(targets, clientConfigTarget{
			name:      fmt.Sprintf("Copilot CLI (%s)", labelSuffix),
			path:      filepath.Join(copilotDir, "mcp-config.json"),
			format:    "json-mcp",
			rootKey:   "mcpServers",
			entryType: "http",
			alwaysNew: true,
		})
	}

	// 5. VS Code Copilot
	if isWindows {
		if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
			for _, variant := range []struct {
				label string
				rel   string
			}{
				{"VS Code Copilot", filepath.Join("Code", "User")},
				{"VS Code Insiders Copilot", filepath.Join("Code - Insiders", "User")},
			} {
				userDir := filepath.Join(cfgDir, variant.rel)
				if dirExists(userDir) {
					targets = append(targets, clientConfigTarget{
						name:      fmt.Sprintf("%s (%s)", variant.label, labelSuffix),
						path:      filepath.Join(userDir, "mcp.json"),
						format:    "json-mcp",
						rootKey:   "servers",
						entryType: "http",
						alwaysNew: true,
					})
				}
			}
		}
	} else {
		for _, variant := range []struct {
			label string
			rel   string
		}{
			{"VS Code Copilot", filepath.Join(".vscode-server", "data", "User")},
			{"VS Code Insiders Copilot", filepath.Join(".vscode-server-insiders", "data", "User")},
		} {
			userDir := filepath.Join(homeDir, variant.rel)
			if dirExists(userDir) {
				targets = append(targets, clientConfigTarget{
					name:      fmt.Sprintf("%s (%s)", variant.label, labelSuffix),
					path:      filepath.Join(userDir, "mcp.json"),
					format:    "json-mcp",
					rootKey:   "servers",
					entryType: "http",
					alwaysNew: true,
				})
			}
		}
	}

	return targets
}

func discoverWindowsAndWSLTargets() []clientConfigTarget {
	if runtime.GOOS != "windows" {
		return nil
	}
	var targets []clientConfigTarget
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		targets = appendUserHomeTargets(targets, "Windows", home, true)
	}

	for _, distro := range listWSLDistros() {
		distro = strings.TrimSpace(distro)
		if distro == "" || strings.HasPrefix(strings.ToLower(distro), "docker-desktop") {
			continue
		}
		for _, rootPrefix := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
			homeRoot := rootPrefix + distro + `\home`
			entries, err := os.ReadDir(homeRoot)
			if err != nil {
				continue
			}
			label := fmt.Sprintf("WSL · %s", distro)
			for _, ent := range entries {
				if !ent.IsDir() {
					continue
				}
				targets = appendUserHomeTargets(targets, label, filepath.Join(homeRoot, ent.Name()), false)
			}
			break // found reachable root prefix for this distro
		}
	}
	return targets
}

// SyncAIClients updates or removes the "workdeck" MCP entry across detected Windows & WSL2 AI clients
// (Antigravity, Codex, OpenCode, and Copilot).
func SyncAIClients(enabled bool, endpoint string) []types.MCPClientSyncResult {
	targets := discoverWindowsAndWSLTargets()
	results := make([]types.MCPClientSyncResult, 0, len(targets))
	for _, t := range targets {
		var (
			status string
			err    error
		)
		switch t.format {
		case "codex-toml":
			status, err = mergeCodexTOMLFile(t.path, enabled, endpoint, t.alwaysNew)
		case "opencode-json":
			status, err = mergeOpenCodeConfigFile(t.path, enabled, endpoint, t.alwaysNew)
		default:
			status, err = mergeJSONMCPFile(t.path, t.rootKey, enabled, endpoint, t.entryType, t.alwaysNew)
		}
		if status == "skipped" {
			continue
		}
		res := types.MCPClientSyncResult{
			Name:   t.name,
			Path:   t.path,
			Status: status,
		}
		if err != nil {
			res.Status = "error"
			res.Error = err.Error()
		}
		results = append(results, res)
	}
	return results
}
