package store

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"tempodesk/internal/types"
)

type StoredSecrets struct {
	JiraToken  string
	TempoToken string
}

type FullConfig struct {
	Settings types.TempoSettings
	Secrets  StoredSecrets
}

type secretEntry struct {
	Enc  bool   `json:"enc"`
	Data string `json:"data"`
}

type secretsFile struct {
	JiraToken  secretEntry `json:"jiraToken"`
	TempoToken secretEntry `json:"tempoToken"`
}

var hhmmRe = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)

const DefaultJiraURL = ""
const DefaultMCPPort = 28491

func DefaultSettings() types.TempoSettings {
	return types.TempoSettings{
		SchemaVersion:       2,
		JiraURL:             DefaultJiraURL,
		DailyTargetHours:    7.5,
		OvertimeTargetHours: 8.5,
		ReminderEnabled:     true,
		ReminderTimes:       []string{"17:30", "18:30"},
		WorkdaysOnly:        true,
		AutoLaunch:          false,
		PinnedIssues:        []types.JiraIssue{},
		MCPEnabled:          false,
		MCPPort:             DefaultMCPPort,
	}
}

func sanitizeMCPPort(port int) int {
	if port < 1024 || port > 65535 {
		return DefaultMCPPort
	}
	return port
}

func isLegacyMockPin(issue types.JiraIssue) bool {
	if issue.ID == "10412" && issue.Key == "CORE-412" && issue.Summary == "重构结算服务缓存淘汰策略，降低高峰期数据库压力" {
		return true
	}
	if issue.ID == "10187" && issue.Key == "WEB-187" && issue.Summary == "优化报表导出页筛选器交互与大数据量渲染卡顿" {
		return true
	}
	return false
}

func stripLegacyMockPins(pins []types.JiraIssue) []types.JiraIssue {
	if len(pins) == 0 {
		return []types.JiraIssue{}
	}
	out := make([]types.JiraIssue, 0, len(pins))
	for _, p := range pins {
		if isLegacyMockPin(p) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func DefaultDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "TempoDesk")
}

type Store struct {
	mu      sync.Mutex
	dataDir string
}

func New(dataDir string) *Store {
	if dataDir == "" {
		dataDir = DefaultDataDir()
	}
	return &Store{dataDir: dataDir}
}

func (s *Store) DataDir() string {
	return s.dataDir
}

func (s *Store) settingsPath() string {
	return filepath.Join(s.dataDir, "settings.json")
}

func (s *Store) secretsPath() string {
	return filepath.Join(s.dataDir, "secrets.json")
}

func sanitizeReminderTimes(times []string) []string {
	seen := make(map[string]struct{}, len(times))
	out := make([]string, 0, len(times))
	for _, raw := range times {
		t := strings.TrimSpace(raw)
		if !hhmmRe.MatchString(t) {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func clampTargetHours(h float64) float64 {
	if math.IsNaN(h) || math.IsInf(h, 0) || h < 1 {
		return 7.5
	}
	if h > 16 {
		return 16
	}
	return math.Round(h*2) / 2
}

func clampOvertimeHours(h, normal float64) float64 {
	if math.IsNaN(h) || math.IsInf(h, 0) || h <= 0 {
		if normal <= 7.5 {
			return 8.5
		}
		def := math.Min(24, normal+1)
		return math.Round(def*2) / 2
	}
	if h < 1 {
		return 1
	}
	if h > 24 {
		return 24
	}
	return math.Round(h*2) / 2
}

func (s *Store) loadSettingsLocked() types.TempoSettings {
	def := DefaultSettings()
	raw, err := os.ReadFile(s.settingsPath())
	if err != nil {
		return def
	}
	var parsed types.TempoSettings
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return def
	}
	// One-time migration: old v1 default settings (8h with no overtime target) -> 7.5h / 8.5h
	if parsed.SchemaVersion < 2 && parsed.DailyTargetHours == 8 && parsed.OvertimeTargetHours == 0 {
		parsed.DailyTargetHours = 7.5
		parsed.OvertimeTargetHours = 8.5
		parsed.SchemaVersion = 2
	}
	parsed.JiraURL = strings.TrimRight(strings.TrimSpace(parsed.JiraURL), "/")
	parsed.JiraEmail = strings.TrimSpace(parsed.JiraEmail)
	parsed.AccountID = strings.TrimSpace(parsed.AccountID)
	parsed.DisplayName = strings.TrimSpace(parsed.DisplayName)
	parsed.AvatarURL = strings.TrimSpace(parsed.AvatarURL)
	parsed.DailyTargetHours = clampTargetHours(parsed.DailyTargetHours)
	parsed.OvertimeTargetHours = clampOvertimeHours(parsed.OvertimeTargetHours, parsed.DailyTargetHours)
	if parsed.ReminderTimes == nil {
		parsed.ReminderTimes = def.ReminderTimes
	} else {
		parsed.ReminderTimes = sanitizeReminderTimes(parsed.ReminderTimes)
	}
	if parsed.PinnedIssues == nil {
		parsed.PinnedIssues = []types.JiraIssue{}
	} else {
		parsed.PinnedIssues = stripLegacyMockPins(parsed.PinnedIssues)
	}
	parsed.MCPPort = sanitizeMCPPort(parsed.MCPPort)
	parsed.LastCreateProjectKey = strings.TrimSpace(parsed.LastCreateProjectKey)
	parsed.LastCreateIssueTypeID = strings.TrimSpace(parsed.LastCreateIssueTypeID)
	return parsed
}

func encodeSecret(value string) secretEntry {
	if value == "" {
		return secretEntry{}
	}
	enc, bytes, err := protectBytes([]byte(value))
	if err != nil {
		return secretEntry{
			Enc:  false,
			Data: base64.StdEncoding.EncodeToString([]byte(value)),
		}
	}
	return secretEntry{
		Enc:  enc,
		Data: base64.StdEncoding.EncodeToString(bytes),
	}
}

func decodeSecret(entry secretEntry) string {
	if entry.Data == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(entry.Data)
	if err != nil {
		return ""
	}
	plain, err := unprotectBytes(entry.Enc, raw)
	if err != nil {
		return ""
	}
	return string(plain)
}

func (s *Store) loadSecretsLocked() StoredSecrets {
	raw, err := os.ReadFile(s.secretsPath())
	if err != nil {
		return StoredSecrets{}
	}
	var parsed secretsFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return StoredSecrets{}
	}
	return StoredSecrets{
		JiraToken:  decodeSecret(parsed.JiraToken),
		TempoToken: decodeSecret(parsed.TempoToken),
	}
}

func (s *Store) LoadFullConfig() FullConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return FullConfig{
		Settings: s.loadSettingsLocked(),
		Secrets:  s.loadSecretsLocked(),
	}
}

func (s *Store) LoadSettings() types.TempoSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadSettingsLocked()
}

func ToSettingsView(cfg FullConfig) types.SettingsView {
	return types.SettingsView{
		TempoSettings: cfg.Settings,
		HasJiraToken:  cfg.Secrets.JiraToken != "",
		HasTempoToken: cfg.Secrets.TempoToken != "",
	}
}

func (s *Store) SaveSettings(input types.SaveSettingsInput) (FullConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		return FullConfig{}, err
	}

	curSettings := s.loadSettingsLocked()
	curSecrets := s.loadSecretsLocked()

	nextSettings := curSettings
	nextSettings.SchemaVersion = 2
	if input.JiraURL != nil {
		nextSettings.JiraURL = strings.TrimRight(strings.TrimSpace(*input.JiraURL), "/")
	}
	if input.JiraEmail != nil {
		nextSettings.JiraEmail = strings.TrimSpace(*input.JiraEmail)
	}
	if input.AccountID != nil {
		nextSettings.AccountID = strings.TrimSpace(*input.AccountID)
	}
	if input.DisplayName != nil {
		nextSettings.DisplayName = strings.TrimSpace(*input.DisplayName)
	}
	if input.AvatarURL != nil {
		nextSettings.AvatarURL = strings.TrimSpace(*input.AvatarURL)
	}
	if input.DailyTargetHours != nil {
		nextSettings.DailyTargetHours = clampTargetHours(*input.DailyTargetHours)
	}
	if input.OvertimeTargetHours != nil {
		nextSettings.OvertimeTargetHours = clampOvertimeHours(*input.OvertimeTargetHours, nextSettings.DailyTargetHours)
	} else {
		nextSettings.OvertimeTargetHours = clampOvertimeHours(nextSettings.OvertimeTargetHours, nextSettings.DailyTargetHours)
	}
	if input.ReminderEnabled != nil {
		nextSettings.ReminderEnabled = *input.ReminderEnabled
	}
	if input.ReminderTimes != nil {
		nextSettings.ReminderTimes = sanitizeReminderTimes(*input.ReminderTimes)
	}
	if input.WorkdaysOnly != nil {
		nextSettings.WorkdaysOnly = *input.WorkdaysOnly
	}
	if input.AutoLaunch != nil {
		nextSettings.AutoLaunch = *input.AutoLaunch
	}
	if input.PinnedIssues != nil {
		nextSettings.PinnedIssues = *input.PinnedIssues
	}
	nextSettings.PinnedIssues = stripLegacyMockPins(nextSettings.PinnedIssues)
	if input.MCPEnabled != nil {
		nextSettings.MCPEnabled = *input.MCPEnabled
	}
	if input.MCPPort != nil {
		nextSettings.MCPPort = sanitizeMCPPort(*input.MCPPort)
	} else {
		nextSettings.MCPPort = sanitizeMCPPort(nextSettings.MCPPort)
	}
	if input.LastCreateProjectKey != nil {
		nextSettings.LastCreateProjectKey = strings.TrimSpace(*input.LastCreateProjectKey)
	}
	if input.LastCreateIssueTypeID != nil {
		nextSettings.LastCreateIssueTypeID = strings.TrimSpace(*input.LastCreateIssueTypeID)
	}

	// Blank token fields preserve existing saved secrets unless ClearTokens is true.
	nextSecrets := curSecrets
	if input.ClearTokens {
		nextSecrets = StoredSecrets{}
	} else {
		if input.JiraToken != nil && strings.TrimSpace(*input.JiraToken) != "" {
			nextSecrets.JiraToken = strings.TrimSpace(*input.JiraToken)
		}
		if input.TempoToken != nil && strings.TrimSpace(*input.TempoToken) != "" {
			nextSecrets.TempoToken = strings.TrimSpace(*input.TempoToken)
		}
	}

	// Invalidate cached account identity if Jira URL or email changed without an explicit new accountId.
	if input.AccountID == nil &&
		(nextSettings.JiraURL != curSettings.JiraURL || nextSettings.JiraEmail != curSettings.JiraEmail) {
		nextSettings.AccountID = ""
		nextSettings.DisplayName = ""
		nextSettings.AvatarURL = ""
	}

	sb, err := json.MarshalIndent(nextSettings, "", "  ")
	if err != nil {
		return FullConfig{}, err
	}
	if err := os.WriteFile(s.settingsPath(), sb, 0o600); err != nil {
		return FullConfig{}, err
	}

	sf := secretsFile{
		JiraToken:  encodeSecret(nextSecrets.JiraToken),
		TempoToken: encodeSecret(nextSecrets.TempoToken),
	}
	secBytes, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return FullConfig{}, err
	}
	if err := os.WriteFile(s.secretsPath(), secBytes, 0o600); err != nil {
		return FullConfig{}, err
	}

	return FullConfig{
		Settings: nextSettings,
		Secrets:  nextSecrets,
	}, nil
}
