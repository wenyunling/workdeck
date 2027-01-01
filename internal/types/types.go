package types

import "encoding/json"

type JiraIssue struct {
	ID                      string `json:"id"`
	Key                     string `json:"key"`
	Summary                 string `json:"summary"`
	Status                  string `json:"status"`
	StatusCategory          string `json:"statusCategory,omitempty"`
	Updated                 string `json:"updated,omitempty"`
	IssueType               string `json:"issueType,omitempty"`
	IsEpic                  bool   `json:"isEpic,omitempty"`
	EpicKey                 string `json:"epicKey,omitempty"`
	EpicSummary             string `json:"epicSummary,omitempty"`
	SprintID                int64  `json:"sprintId,omitempty"`
	SprintName              string `json:"sprintName,omitempty"`
	IsActiveSprint          bool   `json:"isActiveSprint,omitempty"`
	OriginalEstimateSeconds int    `json:"originalEstimateSeconds,omitempty"`
	TimeSpentSeconds        int    `json:"timeSpentSeconds,omitempty"`
	LastLoggedDate          string `json:"lastLoggedDate,omitempty"`
	HintLabel               string `json:"hintLabel,omitempty"`
}

type JiraIssuePage struct {
	Issues        []JiraIssue `json:"issues"`
	NextPageToken *string     `json:"nextPageToken"`
}

type WorklogItem struct {
	ID               int64  `json:"id"`
	IssueID          int64  `json:"issueId"`
	IssueKey         string `json:"issueKey"`
	IssueSummary     string `json:"issueSummary"`
	IssueType        string `json:"issueType,omitempty"`
	IsEpic           bool   `json:"isEpic,omitempty"`
	SprintName       string `json:"sprintName,omitempty"`
	IsActiveSprint   bool   `json:"isActiveSprint,omitempty"`
	StartDate        string `json:"startDate"`
	StartTime        string `json:"startTime"`
	TimeSpentSeconds int    `json:"timeSpentSeconds"`
	Description      string `json:"description"`
}

type IssueWorklogsSummary struct {
	IssueKey                string        `json:"issueKey"`
	IssueID                 int64         `json:"issueId"`
	MyTotalSeconds          int           `json:"myTotalSeconds"`
	MyCount                 int           `json:"myCount"`
	AllTotalSeconds         int           `json:"allTotalSeconds"`
	AllCount                int           `json:"allCount"`
	OriginalEstimateSeconds int           `json:"originalEstimateSeconds,omitempty"`
	Items                   []WorklogItem `json:"items"`
}

type DaySummary struct {
	Date            string        `json:"date"`
	Weekday         int           `json:"weekday"`
	TotalSeconds    int           `json:"totalSeconds"`
	IsWorkday       bool          `json:"isWorkday"`
	IsHoliday       bool          `json:"isHoliday,omitempty"`
	IsMakeupWorkday bool          `json:"isMakeupWorkday,omitempty"`
	HolidayName     string        `json:"holidayName,omitempty"`
	Items           []WorklogItem `json:"items"`
}

type WeekSummary struct {
	WeekStart           string       `json:"weekStart"`
	WeekEnd             string       `json:"weekEnd"`
	TargetSecondsPerDay int          `json:"targetSecondsPerDay"`
	WorkdayCount        int          `json:"workdayCount"`
	WeekTargetSeconds   int          `json:"weekTargetSeconds"`
	WeekTotalSeconds    int          `json:"weekTotalSeconds"`
	TodayDate           string       `json:"todayDate"`
	TodayTotalSeconds   int          `json:"todayTotalSeconds"`
	Days                []DaySummary `json:"days"`
}

type TempoSettings struct {
	SchemaVersion         int         `json:"schemaVersion,omitempty"`
	JiraURL               string      `json:"jiraUrl"`
	JiraEmail             string      `json:"jiraEmail"`
	AccountID             string      `json:"accountId"`
	DisplayName           string      `json:"displayName"`
	AvatarURL             string      `json:"avatarUrl"`
	DailyTargetHours      float64     `json:"dailyTargetHours"`
	OvertimeTargetHours   float64     `json:"overtimeTargetHours"`
	ReminderEnabled       bool        `json:"reminderEnabled"`
	ReminderTimes         []string    `json:"reminderTimes"`
	WorkdaysOnly          bool        `json:"workdaysOnly"`
	AutoLaunch            bool        `json:"autoLaunch"`
	PinnedIssues          []JiraIssue `json:"pinnedIssues"`
	MCPEnabled            bool        `json:"mcpEnabled"`
	MCPPort               int         `json:"mcpPort,omitempty"`
	LastCreateProjectKey  string      `json:"lastCreateProjectKey,omitempty"`
	LastCreateIssueTypeID string      `json:"lastCreateIssueTypeId,omitempty"`
}

type SettingsView struct {
	TempoSettings
	HasJiraToken  bool `json:"hasJiraToken"`
	HasTempoToken bool `json:"hasTempoToken"`
}

type SaveSettingsInput struct {
	JiraURL               *string      `json:"jiraUrl,omitempty"`
	JiraEmail             *string      `json:"jiraEmail,omitempty"`
	AccountID             *string      `json:"accountId,omitempty"`
	DisplayName           *string      `json:"displayName,omitempty"`
	AvatarURL             *string      `json:"avatarUrl,omitempty"`
	DailyTargetHours      *float64     `json:"dailyTargetHours,omitempty"`
	OvertimeTargetHours   *float64     `json:"overtimeTargetHours,omitempty"`
	ReminderEnabled       *bool        `json:"reminderEnabled,omitempty"`
	ReminderTimes         *[]string    `json:"reminderTimes,omitempty"`
	WorkdaysOnly          *bool        `json:"workdaysOnly,omitempty"`
	AutoLaunch            *bool        `json:"autoLaunch,omitempty"`
	PinnedIssues          *[]JiraIssue `json:"pinnedIssues,omitempty"`
	MCPEnabled            *bool        `json:"mcpEnabled,omitempty"`
	MCPPort               *int         `json:"mcpPort,omitempty"`
	LastCreateProjectKey  *string      `json:"lastCreateProjectKey,omitempty"`
	LastCreateIssueTypeID *string      `json:"lastCreateIssueTypeId,omitempty"`
	JiraToken             *string      `json:"jiraToken,omitempty"`
	TempoToken            *string      `json:"tempoToken,omitempty"`
	ClearTokens           bool         `json:"clearTokens,omitempty"`
}

type WorklogCreateInput struct {
	IssueKeyOrID     string `json:"issueKeyOrId"`
	IssueID          int64  `json:"issueId,omitempty"`
	StartDate        string `json:"startDate"`
	StartTime        string `json:"startTime,omitempty"`
	TimeSpentSeconds int    `json:"timeSpentSeconds"`
	Description      string `json:"description"`
}

type WorklogUpdateInput struct {
	ID               int64  `json:"id"`
	StartDate        string `json:"startDate"`
	StartTime        string `json:"startTime,omitempty"`
	TimeSpentSeconds int    `json:"timeSpentSeconds"`
	Description      string `json:"description"`
}

type TestConnectionInput struct {
	JiraURL    string `json:"jiraUrl,omitempty"`
	JiraEmail  string `json:"jiraEmail,omitempty"`
	JiraToken  string `json:"jiraToken,omitempty"`
	TempoToken string `json:"tempoToken,omitempty"`
}

type TestConnectionResult struct {
	OK          bool   `json:"ok"`
	AccountID   string `json:"accountId,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	AvatarURL   string `json:"avatarUrl,omitempty"`
	JiraOK      bool   `json:"jiraOk"`
	TempoOK     bool   `json:"tempoOk"`
	Message     string `json:"message"`
}

type JiraFieldOption struct {
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
}

type JiraTransitionField struct {
	Key           string            `json:"key"`
	Name          string            `json:"name"`
	Required      bool              `json:"required"`
	SchemaType    string            `json:"schemaType"`
	SchemaItems   string            `json:"schemaItems,omitempty"`
	SchemaCustom  string            `json:"schemaCustom,omitempty"`
	AllowedValues []JiraFieldOption `json:"allowedValues,omitempty"`
	DefaultValue  any               `json:"defaultValue,omitempty"`
	CurrentValue  any               `json:"currentValue,omitempty"`
}

type JiraTransition struct {
	ID               string                `json:"id"`
	Name             string                `json:"name"`
	ToStatus         string                `json:"toStatus"`
	ToStatusCategory string                `json:"toStatusCategory,omitempty"`
	HasScreen        bool                  `json:"hasScreen,omitempty"`
	Fields           []JiraTransitionField `json:"fields,omitempty"`
}

type JiraTransitionInput struct {
	TransitionID     string         `json:"transitionId"`
	ToStatus         string         `json:"toStatus,omitempty"`
	ToStatusCategory string         `json:"toStatusCategory,omitempty"`
	Fields           map[string]any `json:"fields,omitempty"`
	EditFields       map[string]any `json:"editFields,omitempty"`
}

type JiraProject struct {
	ID   string `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
}

type JiraIssueType struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Description    string `json:"description,omitempty"`
	Subtask        bool   `json:"subtask,omitempty"`
	HierarchyLevel int    `json:"hierarchyLevel,omitempty"`
}

type JiraSprintOption struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	State       string `json:"state"`
	BoardID     int64  `json:"boardId,omitempty"`
	Recommended bool   `json:"recommended,omitempty"`
	MatchReason string `json:"matchReason,omitempty"`
}

type JiraCreateMeta struct {
	ProjectKey     string                `json:"projectKey"`
	IssueTypeID    string                `json:"issueTypeId"`
	Projects       []JiraProject         `json:"projects"`
	IssueTypes     []JiraIssueType       `json:"issueTypes"`
	RequiredFields []JiraTransitionField `json:"requiredFields"`
	SprintFieldID  string                `json:"sprintFieldId,omitempty"`
	SupportsEpic   bool                  `json:"supportsEpic"`
	SupportsSprint bool                  `json:"supportsSprint"`
}

type JiraCreateIssueInput struct {
	ProjectKey            string          `json:"projectKey"`
	IssueTypeID           string          `json:"issueTypeId,omitempty"`
	IssueTypeName         string          `json:"issueTypeName,omitempty"`
	Summary               string          `json:"summary"`
	Description           string          `json:"description,omitempty"`
	DescriptionADF        json.RawMessage `json:"descriptionAdf,omitempty"`
	AssignToMe            bool            `json:"assignToMe,omitempty"`
	EpicKey               string          `json:"epicKey,omitempty"`
	SprintID              int64           `json:"sprintId,omitempty"`
	OriginalEstimateHours float64         `json:"originalEstimateHours,omitempty"`
	Fields                map[string]any  `json:"fields,omitempty"`
}

type JiraUpdateIssueInput struct {
	Summary               *string        `json:"summary,omitempty"`
	Fields                map[string]any `json:"fields,omitempty"`
	EpicKey               *string        `json:"epicKey,omitempty"`               // "" clears parent
	SprintID              *int64         `json:"sprintId,omitempty"`              // 0 moves to backlog
	OriginalEstimateHours *float64       `json:"originalEstimateHours,omitempty"` // <= 0 clears estimate
}

type JiraIssueDetail struct {
	JiraIssue
	Description string                `json:"description,omitempty"`
	Fields      map[string]any        `json:"fields,omitempty"`
	EditFields  []JiraTransitionField `json:"editFields,omitempty"`
}

type MCPClientSyncResult struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Status string `json:"status"` // "synced" | "removed" | "error"
	Error  string `json:"error,omitempty"`
}

type MCPConnectedClient struct {
	Name        string `json:"name"`
	RawName     string `json:"rawName,omitempty"`
	Version     string `json:"version,omitempty"`
	ConnectedAt string `json:"connectedAt,omitempty"`
	LastSeenAt  string `json:"lastSeenAt,omitempty"`
	Sessions    int    `json:"sessions,omitempty"`
}

type MCPStatus struct {
	Enabled          bool                  `json:"enabled"`
	Running          bool                  `json:"running"`
	Port             int                   `json:"port"`
	Endpoint         string                `json:"endpoint"`
	Error            string                `json:"error,omitempty"`
	SyncedClients    []MCPClientSyncResult `json:"syncedClients,omitempty"`
	ConnectedClients []MCPConnectedClient  `json:"connectedClients,omitempty"`
}

type JiraAttachment struct {
	ID              string `json:"id"`
	Filename        string `json:"filename"`
	MimeType        string `json:"mimeType"`
	Size            int64  `json:"size"`
	Created         string `json:"created,omitempty"`
	AuthorName      string `json:"authorName,omitempty"`
	AuthorAccountID string `json:"authorAccountId,omitempty"`
	ContentURL      string `json:"contentUrl"`
}

type JiraAttachmentUploadResult struct {
	AttachmentID string `json:"attachmentId"`
	MediaID      string `json:"mediaId"`
	Filename     string `json:"filename"`
	MimeType     string `json:"mimeType"`
	Size         int64  `json:"size"`
	PreviewURL   string `json:"previewUrl"`
}

type JiraComment struct {
	ID              string          `json:"id"`
	AuthorAccountID string          `json:"authorAccountId"`
	AuthorName      string          `json:"authorName"`
	Body            string          `json:"body"`
	BodyADF         json.RawMessage `json:"bodyAdf,omitempty"`
	Created         string          `json:"created"`
	Updated         string          `json:"updated"`
	HasRichContent  bool            `json:"hasRichContent,omitempty"`
}

type JiraCommentList struct {
	Comments         []JiraComment     `json:"comments"`
	Total            int               `json:"total"`
	CurrentAccountID string            `json:"currentAccountId,omitempty"`
	MediaURLMap      map[string]string `json:"mediaUrlMap,omitempty"`
}

type JiraCommentInput struct {
	Body    string          `json:"body"`
	BodyADF json.RawMessage `json:"bodyAdf,omitempty"`
}
