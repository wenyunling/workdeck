package store

import (
	"os"
	"path/filepath"
	"testing"

	"tempodesk/internal/types"
)

func strPtr(s string) *string { return &s }

func TestStorePreservesBlankTokensAndInvalidatesAccount(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)

	cfg, err := s.SaveSettings(types.SaveSettingsInput{
		JiraURL:     strPtr("https://a.atlassian.net/"),
		JiraEmail:   strPtr("u1@example.com"),
		JiraToken:   strPtr("jira-secret-1"),
		TempoToken:  strPtr("tempo-secret-1"),
		AccountID:   strPtr("acc-1"),
		DisplayName: strPtr("张三"),
	})
	if err != nil {
		t.Fatalf("save failed: %v", err)
	}
	if cfg.Settings.JiraURL != "https://a.atlassian.net" || cfg.Secrets.JiraToken != "jira-secret-1" || cfg.Secrets.TempoToken != "tempo-secret-1" {
		t.Fatalf("unexpected saved config: %+v", cfg)
	}

	// Blank tokens preserve existing secrets; changing email clears cached accountId.
	cfg2, err := s.SaveSettings(types.SaveSettingsInput{
		JiraEmail:  strPtr("u2@example.com"),
		JiraToken:  strPtr("   "),
		TempoToken: strPtr(""),
	})
	if err != nil {
		t.Fatalf("save 2 failed: %v", err)
	}
	if cfg2.Secrets.JiraToken != "jira-secret-1" || cfg2.Secrets.TempoToken != "tempo-secret-1" {
		t.Fatalf("blank tokens should preserve secrets, got %+v", cfg2.Secrets)
	}
	if cfg2.Settings.AccountID != "" || cfg2.Settings.DisplayName != "" {
		t.Fatalf("changing email should invalidate cached accountId, got %+v", cfg2.Settings)
	}

	// Explicit clear wipes secrets.
	cfg3, err := s.SaveSettings(types.SaveSettingsInput{ClearTokens: true})
	if err != nil {
		t.Fatalf("clear failed: %v", err)
	}
	if cfg3.Secrets.JiraToken != "" || cfg3.Secrets.TempoToken != "" {
		t.Fatalf("tokens should be cleared, got %+v", cfg3.Secrets)
	}
}

func TestStoreStripsLegacyMockPinsAndSavesOvertimeTarget(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)

	ot := 10.5
	pins := []types.JiraIssue{
		{ID: "10412", Key: "CORE-412", Summary: "重构结算服务缓存淘汰策略，降低高峰期数据库压力", Status: "进行中"},
		{ID: "10187", Key: "WEB-187", Summary: "优化报表导出页筛选器交互与大数据量渲染卡顿", Status: "进行中"},
		{ID: "99001", Key: "REAL-1", Summary: "真实业务任务", Status: "进行中"},
	}
	cfg, err := s.SaveSettings(types.SaveSettingsInput{
		OvertimeTargetHours: &ot,
		PinnedIssues:        &pins,
	})
	if err != nil {
		t.Fatalf("save failed: %v", err)
	}
	if cfg.Settings.OvertimeTargetHours != 10.5 {
		t.Fatalf("expected overtime 10.5, got %v", cfg.Settings.OvertimeTargetHours)
	}
	if len(cfg.Settings.PinnedIssues) != 1 || cfg.Settings.PinnedIssues[0].Key != "REAL-1" {
		t.Fatalf("expected legacy mock pins stripped in real mode, got %+v", cfg.Settings.PinnedIssues)
	}
}

func TestStoreMigratesV1Default8hTo75And85(t *testing.T) {
	dir := t.TempDir()
	// Legacy v1 settings file with default 8h and no overtimeTargetHours / schemaVersion
	v1JSON := `{"jiraUrl":"https://demo.atlassian.net","dailyTargetHours":8,"mockMode":false,"pinnedIssues":[]}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(v1JSON), 0o600); err != nil {
		t.Fatalf("write v1 settings failed: %v", err)
	}
	s := New(dir)
	loaded := s.LoadSettings()
	if loaded.DailyTargetHours != 7.5 || loaded.OvertimeTargetHours != 8.5 {
		t.Fatalf("expected migrated 7.5/8.5, got %v/%v", loaded.DailyTargetHours, loaded.OvertimeTargetHours)
	}

	// Explicit v2 save back to 8h must be preserved.
	eight := 8.0
	saved, err := s.SaveSettings(types.SaveSettingsInput{DailyTargetHours: &eight})
	if err != nil {
		t.Fatalf("save v2 failed: %v", err)
	}
	if saved.Settings.DailyTargetHours != 8 || saved.Settings.SchemaVersion != 2 {
		t.Fatalf("expected explicit 8h preserved on v2, got %+v", saved.Settings)
	}
}

func TestStoreDefaultJiraURLIsEmpty(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	def := s.LoadSettings()
	if def.JiraURL != "" {
		t.Fatalf("expected empty default JiraURL, got %q", def.JiraURL)
	}

	// Existing file with empty jiraUrl should stay empty (no hardcoded company domain).
	emptyURLJSON := `{"schemaVersion":2,"jiraUrl":"","dailyTargetHours":7.5,"overtimeTargetHours":8.5}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(emptyURLJSON), 0o600); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	loaded := s.LoadSettings()
	if loaded.JiraURL != "" {
		t.Fatalf("expected empty JiraURL to stay empty, got %q", loaded.JiraURL)
	}
}
