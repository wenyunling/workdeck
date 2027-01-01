package jiratempo

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tempodesk/internal/dateutil"
	"tempodesk/internal/holiday"
	"tempodesk/internal/types"
)

const (
	DefaultTempoAPIBase = "https://api.tempo.io/4"
	MaxAttachmentSize   = 50 << 20 // 50 MB
)

type Creds struct {
	JiraURL    string
	JiraEmail  string
	JiraToken  string
	TempoToken string
	AccountID  string
}

type recentCacheEntry struct {
	fetchedAt time.Time
	issues    []types.JiraIssue
	dateByID  map[int64]string
}

type Client struct {
	httpClient       *http.Client
	tempoAPIBase     string
	createMu         sync.Mutex
	inFlight         bool
	cacheMu          sync.Mutex
	sprintFieldCache map[string]string
	mediaUUIDCache   map[string]string
	recentCache      map[string]recentCacheEntry
}

func NewClient() *Client {
	return &Client{
		tempoAPIBase: DefaultTempoAPIBase,
		httpClient: &http.Client{
			Timeout: 20 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		sprintFieldCache: make(map[string]string),
		mediaUUIDCache:   make(map[string]string),
		recentCache:      make(map[string]recentCacheEntry),
	}
}

func NewClientWithBase(tempoBase string) *Client {
	c := NewClient()
	c.tempoAPIBase = strings.TrimRight(tempoBase, "/")
	return c
}

func (c *Client) SetHTTPClient(hc *http.Client) {
	if hc != nil {
		c.httpClient = hc
	}
}

var (
	issueKeyRe       = regexp.MustCompile(`^[A-Z][A-Z0-9_]*-\d+$`)
	issueKeyInTextRe = regexp.MustCompile(`\b[A-Z][A-Z0-9_]{1,}-\d+\b`)
	leaveKeywordRe   = regexp.MustCompile(`(?i)(休假|请假|年假|调休|假期|\bleave\b|\bpto\b|\bvacation\b|\bholiday\b)`)
	mediaUUIDRe      = regexp.MustCompile(`(?i)/file/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})(?:/|$|\?)`)
	digitsRe         = regexp.MustCompile(`^\d+$`)
	timeHHMMRe       = regexp.MustCompile(`^\d{2}:\d{2}$`)
	timeFullRe       = regexp.MustCompile(`^\d{2}:\d{2}:\d{2}$`)
)

type IssueSearchOptions struct {
	Scope         string // "open" | "all" | "epics"
	Query         string
	NextPageToken string
	MaxResults    int
}

func (c *Client) invalidateRecentCache() {
	c.cacheMu.Lock()
	c.recentCache = make(map[string]recentCacheEntry)
	c.cacheMu.Unlock()
}

func (c *Client) resolveSprintFieldID(creds Creds) string {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return ""
	}
	c.cacheMu.Lock()
	if cached, ok := c.sprintFieldCache[baseURL]; ok {
		c.cacheMu.Unlock()
		return cached
	}
	c.cacheMu.Unlock()

	req, err := http.NewRequest(http.MethodGet, baseURL+"/rest/api/3/field", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil || status != http.StatusOK {
		return ""
	}
	var fields []struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Schema struct {
			Custom string `json:"custom"`
		} `json:"schema"`
	}
	if err := json.Unmarshal(body, &fields); err != nil {
		return ""
	}
	found := ""
	for _, f := range fields {
		if f.Schema.Custom == "com.pyxis.greenhopper.jira:gh-sprint" {
			found = f.ID
			break
		}
	}
	c.cacheMu.Lock()
	c.sprintFieldCache[baseURL] = found
	c.cacheMu.Unlock()
	return found
}

type sprintRaw struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	State   string `json:"state"`
	BoardID int64  `json:"originBoardId"`
}

func extractSprintInfo(raw json.RawMessage) (id int64, name string, isActive bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return 0, "", false
	}
	var arr []sprintRaw
	if err := json.Unmarshal(trimmed, &arr); err == nil {
		for i := len(arr) - 1; i >= 0; i-- {
			if strings.EqualFold(strings.TrimSpace(arr[i].State), "active") {
				return arr[i].ID, strings.TrimSpace(arr[i].Name), true
			}
		}
		if len(arr) > 0 {
			last := arr[len(arr)-1]
			return last.ID, strings.TrimSpace(last.Name), false
		}
		return 0, "", false
	}
	var single sprintRaw
	if err := json.Unmarshal(trimmed, &single); err == nil && (single.Name != "" || single.ID > 0) {
		return single.ID, strings.TrimSpace(single.Name), strings.EqualFold(strings.TrimSpace(single.State), "active")
	}
	return 0, "", false
}

func isEpicIssueType(name string, hierarchyLevel int) bool {
	if hierarchyLevel == 1 {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(name), "Epic")
}

type jiraIssueRaw struct {
	ID     string                     `json:"id"`
	Key    string                     `json:"key"`
	Fields map[string]json.RawMessage `json:"fields"`
}

func parseJiraIssueRaw(item jiraIssueRaw, sprintFieldID string) (issue types.JiraIssue, assigneeAccountID string, descriptionRaw json.RawMessage) {
	summary := "(无标题)"
	if raw, ok := item.Fields["summary"]; ok {
		var s string
		if json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" {
			summary = strings.TrimSpace(s)
		}
	}
	statusName := "待处理"
	statusCat := ""
	if raw, ok := item.Fields["status"]; ok {
		var st struct {
			Name           string `json:"name"`
			StatusCategory struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		}
		if json.Unmarshal(raw, &st) == nil {
			if strings.TrimSpace(st.Name) != "" {
				statusName = strings.TrimSpace(st.Name)
			}
			statusCat = st.StatusCategory.Key
		}
	}
	updated := ""
	if raw, ok := item.Fields["updated"]; ok {
		_ = json.Unmarshal(raw, &updated)
	}
	issueTypeName := ""
	isEpic := false
	if raw, ok := item.Fields["issuetype"]; ok {
		var it struct {
			Name           string `json:"name"`
			HierarchyLevel int    `json:"hierarchyLevel"`
		}
		if json.Unmarshal(raw, &it) == nil {
			issueTypeName = strings.TrimSpace(it.Name)
			isEpic = isEpicIssueType(issueTypeName, it.HierarchyLevel)
		}
	}
	var sprintID int64
	sprintName := ""
	isActiveSprint := false
	if sprintFieldID != "" {
		if raw, ok := item.Fields[sprintFieldID]; ok {
			sprintID, sprintName, isActiveSprint = extractSprintInfo(raw)
		}
	}
	epicKey := ""
	epicSummary := ""
	if !isEpic {
		if raw, ok := item.Fields["parent"]; ok {
			var p struct {
				Key    string `json:"key"`
				Fields struct {
					Summary string `json:"summary"`
				} `json:"fields"`
			}
			if json.Unmarshal(raw, &p) == nil {
				epicKey = strings.TrimSpace(p.Key)
				epicSummary = strings.TrimSpace(p.Fields.Summary)
			}
		}
	}
	origEstSec := 0
	timeSpentSec := 0
	if raw, ok := item.Fields["timetracking"]; ok {
		var tt struct {
			OriginalEstimateSeconds int `json:"originalEstimateSeconds"`
			TimeSpentSeconds        int `json:"timeSpentSeconds"`
		}
		if json.Unmarshal(raw, &tt) == nil {
			origEstSec = tt.OriginalEstimateSeconds
			timeSpentSec = tt.TimeSpentSeconds
		}
	}
	if raw, ok := item.Fields["assignee"]; ok {
		var asg struct {
			AccountID string `json:"accountId"`
		}
		if json.Unmarshal(raw, &asg) == nil {
			assigneeAccountID = strings.TrimSpace(asg.AccountID)
		}
	}
	if raw, ok := item.Fields["description"]; ok {
		descriptionRaw = raw
	}
	issue = types.JiraIssue{
		ID:                      item.ID,
		Key:                     item.Key,
		Summary:                 summary,
		Status:                  statusName,
		StatusCategory:          statusCat,
		Updated:                 updated,
		IssueType:               issueTypeName,
		IsEpic:                  isEpic,
		EpicKey:                 epicKey,
		EpicSummary:             epicSummary,
		SprintID:                sprintID,
		SprintName:              sprintName,
		IsActiveSprint:          isActiveSprint,
		OriginalEstimateSeconds: origEstSec,
		TimeSpentSeconds:        timeSpentSec,
	}
	return issue, assigneeAccountID, descriptionRaw
}

func ValidateJiraURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", errors.New("请填写 Jira 站点 URL（例如 https://your-team.atlassian.net）")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", errors.New("Jira 站点 URL 格式无效，请使用 HTTPS 地址")
	}
	if u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("Jira 站点 URL 必须是纯净的 HTTPS 根域名（不能包含路径、账号密码或参数）")
	}
	return u.Scheme + "://" + u.Host, nil
}

func ValidateIssueKeyOrID(raw string) (isID bool, idVal int64, keyVal string, err error) {
	trimmed := strings.ToUpper(strings.TrimSpace(raw))
	if trimmed == "" {
		return false, 0, "", errors.New("请输入或选择一个 Jira 任务单号（如 CORE-412）")
	}
	if digitsRe.MatchString(trimmed) {
		id, parseErr := strconv.ParseInt(trimmed, 10, 64)
		if parseErr != nil || id <= 0 {
			return false, 0, "", errors.New("无效的数字 issueId")
		}
		return true, id, "", nil
	}
	if issueKeyRe.MatchString(trimmed) {
		return false, 0, trimmed, nil
	}
	return false, 0, "", errors.New("Jira 单号格式不正确，请输入如 PROJ-123 或正整数 issueId")
}

func escapeJQL(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	return v
}

func jiraAuthHeader(email, token string) string {
	encoded := base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(email) + ":" + strings.TrimSpace(token)))
	return "Basic " + encoded
}

func (c *Client) assertJiraCreds(creds Creds) (baseURL, auth string, err error) {
	baseURL, err = ValidateJiraURL(creds.JiraURL)
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(creds.JiraEmail) == "" || strings.TrimSpace(creds.JiraToken) == "" {
		return "", "", errors.New("请先在设置中填写 Jira 邮箱与 Jira API Token")
	}
	return baseURL, jiraAuthHeader(creds.JiraEmail, creds.JiraToken), nil
}

func assertTempoToken(creds Creds) (string, error) {
	token := strings.TrimSpace(creds.TempoToken)
	if token == "" {
		return "", errors.New("请先在设置中填写 Tempo API Token")
	}
	return token, nil
}

func (c *Client) doJSON(req *http.Request) (int, []byte, error) {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("网络请求失败：%s", err.Error())
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("读取响应失败：%s", err.Error())
	}
	return resp.StatusCode, body, nil
}

type jiraMyselfResp struct {
	AccountID   string            `json:"accountId"`
	DisplayName string            `json:"displayName"`
	AvatarURLs  map[string]string `json:"avatarUrls"`
}

func (c *Client) ResolveMyself(creds Creds) (accountID, displayName, avatarURL string, err error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return "", "", "", err
	}
	req, err := http.NewRequest(http.MethodGet, baseURL+"/rest/api/3/myself", nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return "", "", "", err
	}
	if status != http.StatusOK {
		return "", "", "", fmt.Errorf("Jira 身份验证失败（HTTP %d），请检查站点 URL、邮箱和 API Token", status)
	}
	var data jiraMyselfResp
	if err := json.Unmarshal(body, &data); err != nil {
		return "", "", "", errors.New("Jira 返回了无效的账号响应")
	}
	accountID = strings.TrimSpace(data.AccountID)
	if accountID == "" {
		return "", "", "", errors.New("Jira 未返回有效的 accountId")
	}
	displayName = strings.TrimSpace(data.DisplayName)
	if displayName == "" {
		displayName = strings.TrimSpace(creds.JiraEmail)
	}
	if data.AvatarURLs != nil {
		avatarURL = data.AvatarURLs["48x48"]
	}
	return accountID, displayName, avatarURL, nil
}

func (c *Client) TestConnection(creds Creds) types.TestConnectionResult {
	accountID, displayName, avatarURL, err := c.ResolveMyself(creds)
	if err != nil {
		return types.TestConnectionResult{
			OK:      false,
			JiraOK:  false,
			TempoOK: false,
			Message: err.Error(),
		}
	}
	token, err := assertTempoToken(creds)
	if err != nil {
		return types.TestConnectionResult{
			OK:          false,
			AccountID:   accountID,
			DisplayName: displayName,
			AvatarURL:   avatarURL,
			JiraOK:      true,
			TempoOK:     false,
			Message:     "Jira 验证成功，但 " + err.Error(),
		}
	}
	today := dateutil.TodayLocalDate()
	endpoint := fmt.Sprintf("%s/worklogs/user/%s?from=%s&to=%s&limit=1", c.tempoAPIBase, url.PathEscape(accountID), today, today)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return types.TestConnectionResult{OK: false, AccountID: accountID, DisplayName: displayName, JiraOK: true, Message: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	status, _, err := c.doJSON(req)
	if err != nil {
		return types.TestConnectionResult{
			OK:          false,
			AccountID:   accountID,
			DisplayName: displayName,
			AvatarURL:   avatarURL,
			JiraOK:      true,
			TempoOK:     false,
			Message:     "Jira 验证成功，但 " + err.Error(),
		}
	}
	if status != http.StatusOK {
		return types.TestConnectionResult{
			OK:          false,
			AccountID:   accountID,
			DisplayName: displayName,
			AvatarURL:   avatarURL,
			JiraOK:      true,
			TempoOK:     false,
			Message:     fmt.Sprintf("Jira 验证成功（%s），但 Tempo 验证失败（HTTP %d），请检查 Tempo Token", displayName, status),
		}
	}
	return types.TestConnectionResult{
		OK:          true,
		AccountID:   accountID,
		DisplayName: displayName,
		AvatarURL:   avatarURL,
		JiraOK:      true,
		TempoOK:     true,
		Message:     "连接成功：已识别账号 " + displayName,
	}
}

type jiraSearchResp struct {
	Issues        []jiraIssueRaw `json:"issues"`
	NextPageToken string         `json:"nextPageToken"`
	IsLast        bool           `json:"isLast"`
}

func (c *Client) queryJiraIssues(creds Creds, jql, fieldsParam string, maxResults int, nextPageToken string) ([]jiraIssueRaw, *string, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return nil, nil, err
	}
	if maxResults <= 0 {
		maxResults = 50
	}
	if maxResults > 100 {
		maxResults = 100
	}
	params := url.Values{}
	params.Set("jql", jql)
	params.Set("fields", fieldsParam)
	params.Set("maxResults", strconv.Itoa(maxResults))
	if nextPageToken != "" {
		params.Set("nextPageToken", nextPageToken)
	}
	req, err := http.NewRequest(http.MethodGet, baseURL+"/rest/api/3/search/jql?"+params.Encode(), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return nil, nil, err
	}
	if status != http.StatusOK {
		return nil, nil, fmt.Errorf("拉取 Jira 任务失败（HTTP %d），请检查权限与凭证", status)
	}
	var parsed jiraSearchResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, nil, errors.New("Jira 返回了无效的任务列表响应")
	}
	var next *string
	if !parsed.IsLast && parsed.NextPageToken != "" {
		tok := parsed.NextPageToken
		next = &tok
	}
	return parsed.Issues, next, nil
}

func buildIssueFieldsParam(sprintFieldID string, extra ...string) string {
	fields := []string{"summary", "status", "updated", "issuetype", "assignee", "parent", "timetracking"}
	if sprintFieldID != "" {
		fields = append(fields, sprintFieldID)
	}
	fields = append(fields, extra...)
	return strings.Join(fields, ",")
}

// FormatHoursToJiraDuration converts hours into exact "Xh Ym" / "Xh" / "Ym" format.
// Never emits "d" so Jira sites with custom hours-per-day settings store the exact duration.
func FormatHoursToJiraDuration(hours float64) string {
	if math.IsNaN(hours) || math.IsInf(hours, 0) || hours <= 0 {
		return ""
	}
	mins := int(math.Round(hours * 60))
	if mins <= 0 {
		return ""
	}
	h := mins / 60
	m := mins % 60
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case h > 0:
		return fmt.Sprintf("%dh", h)
	default:
		return fmt.Sprintf("%dm", m)
	}
}

func (c *Client) SearchIssues(creds Creds, query, nextPageToken string) (types.JiraIssuePage, error) {
	return c.SearchIssuesWithOptions(creds, IssueSearchOptions{
		Scope:         "open",
		Query:         query,
		NextPageToken: nextPageToken,
		MaxResults:    50,
	})
}

func (c *Client) SearchIssuesWithOptions(creds Creds, opts IssueSearchOptions) (types.JiraIssuePage, error) {
	scope := strings.ToLower(strings.TrimSpace(opts.Scope))
	if scope == "" {
		scope = "open"
	}
	if scope == "epics" {
		return c.searchEpicsAndPublic(creds, opts.Query)
	}

	sprintFieldID := c.resolveSprintFieldID(creds)
	trimmed := strings.TrimSpace(opts.Query)
	maxRes := opts.MaxResults
	if scope == "all" {
		if maxRes <= 0 {
			maxRes = 10
		}
	} else {
		if maxRes <= 0 {
			maxRes = 50
		}
	}

	jql := ""
	if scope == "all" {
		jql = "assignee = currentUser() ORDER BY updated DESC"
		if trimmed != "" {
			upper := strings.ToUpper(trimmed)
			if issueKeyRe.MatchString(upper) {
				jql = fmt.Sprintf(`key = "%s" OR (assignee = currentUser() AND summary ~ "%s") ORDER BY updated DESC`, escapeJQL(upper), escapeJQL(trimmed))
			} else {
				esc := escapeJQL(trimmed)
				jql = fmt.Sprintf(`assignee = currentUser() AND (summary ~ "%s" OR text ~ "%s") ORDER BY updated DESC`, esc, esc)
			}
		}
	} else {
		jql = "assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC"
		if trimmed != "" {
			upper := strings.ToUpper(trimmed)
			if issueKeyRe.MatchString(upper) {
				jql = fmt.Sprintf(`key = "%s" OR summary ~ "%s" ORDER BY updated DESC`, escapeJQL(upper), escapeJQL(trimmed))
			} else {
				esc := escapeJQL(trimmed)
				jql = fmt.Sprintf(`assignee = currentUser() AND statusCategory != Done AND (summary ~ "%s" OR text ~ "%s") ORDER BY updated DESC`, esc, esc)
			}
		}
	}

	rawIssues, next, err := c.queryJiraIssues(creds, jql, buildIssueFieldsParam(sprintFieldID), maxRes, opts.NextPageToken)
	if err != nil {
		return types.JiraIssuePage{}, err
	}
	issues := make([]types.JiraIssue, 0, len(rawIssues))
	for _, item := range rawIssues {
		iss, _, _ := parseJiraIssueRaw(item, sprintFieldID)
		issues = append(issues, iss)
	}

	if scope == "all" && opts.NextPageToken == "" && trimmed == "" {
		if _, dateMap, rErr := c.loadRecentLoggedCached(creds, 180); rErr == nil && len(dateMap) > 0 {
			for i := range issues {
				if id, err := strconv.ParseInt(issues[i].ID, 10, 64); err == nil {
					if d, ok := dateMap[id]; ok {
						issues[i].LastLoggedDate = d
					}
				}
			}
			sort.SliceStable(issues, func(i, j int) bool {
				ai := issueActivityDate(issues[i])
				aj := issueActivityDate(issues[j])
				if ai != aj {
					return ai > aj
				}
				return issues[i].Updated > issues[j].Updated
			})
		}
	}

	if scope == "open" {
		sort.SliceStable(issues, func(i, j int) bool {
			if issues[i].IsActiveSprint != issues[j].IsActiveSprint {
				return issues[i].IsActiveSprint
			}
			return false
		})
	}

	return types.JiraIssuePage{Issues: issues, NextPageToken: next}, nil
}

func issueActivityDate(iss types.JiraIssue) string {
	upd := ""
	if len(iss.Updated) >= 10 {
		upd = iss.Updated[:10]
	}
	if iss.LastLoggedDate > upd {
		return iss.LastLoggedDate
	}
	return upd
}

func (c *Client) searchEpicsAndPublic(creds Creds, query string) (types.JiraIssuePage, error) {
	sprintFieldID := c.resolveSprintFieldID(creds)
	trimmed := strings.TrimSpace(query)

	seenKeys := make(map[string]struct{})
	result := make([]types.JiraIssue, 0, 16)
	appendUnique := func(iss types.JiraIssue) {
		upper := strings.ToUpper(iss.Key)
		if upper == "" {
			return
		}
		if _, exists := seenKeys[upper]; exists {
			return
		}
		seenKeys[upper] = struct{}{}
		result = append(result, iss)
	}

	var leaveEpicKeys []string
	var descMentionKeys []string

	collectEpic := func(raw jiraIssueRaw) {
		iss, _, descRaw := parseJiraIssueRaw(raw, sprintFieldID)
		iss.IsEpic = true
		if leaveKeywordRe.MatchString(iss.Summary) {
			leaveEpicKeys = append(leaveEpicKeys, iss.Key)
			if len(descRaw) > 0 {
				descText, _ := ExtractADFText(descRaw)
				for _, match := range issueKeyInTextRe.FindAllString(descText, -1) {
					if !strings.EqualFold(match, iss.Key) {
						descMentionKeys = append(descMentionKeys, strings.ToUpper(match))
					}
				}
			}
			return // Hide unloggable Leave epic container; surface its loggable tasks instead
		}
		appendUnique(iss)
	}

	// 1. Recent Tempo logged Epics & non-assigned public/leave tasks (last 365 days)
	if recentIssues, _, rErr := c.loadRecentLoggedCached(creds, 365); rErr == nil {
		for _, ri := range recentIssues {
			if ri.IsEpic {
				if leaveKeywordRe.MatchString(ri.Summary) {
					leaveEpicKeys = append(leaveEpicKeys, ri.Key)
					continue
				}
				appendUnique(ri)
				continue
			}
			if leaveKeywordRe.MatchString(ri.Summary) {
				ri.HintLabel = "休假任务"
				appendUnique(ri)
				continue
			}
			if ri.HintLabel != "" {
				appendUnique(ri)
			}
		}
	}

	// 2. Parent Epics of user's open assigned tasks (zero site-wide Epic dump)
	if parentRaw, _, pErr := c.queryJiraIssues(
		creds,
		"assignee = currentUser() AND statusCategory != Done ORDER BY updated DESC",
		"parent",
		50,
		"",
	); pErr == nil {
		parentKeySet := make(map[string]struct{})
		parentKeys := make([]string, 0, 8)
		for _, raw := range parentRaw {
			pField, ok := raw.Fields["parent"]
			if !ok {
				continue
			}
			var parent struct {
				Key    string `json:"key"`
				Fields struct {
					IssueType struct {
						Name           string `json:"name"`
						HierarchyLevel int    `json:"hierarchyLevel"`
					} `json:"issuetype"`
				} `json:"fields"`
			}
			if json.Unmarshal(pField, &parent) != nil || strings.TrimSpace(parent.Key) == "" {
				continue
			}
			if parent.Fields.IssueType.Name != "" && !isEpicIssueType(parent.Fields.IssueType.Name, parent.Fields.IssueType.HierarchyLevel) {
				continue
			}
			pk := strings.ToUpper(strings.TrimSpace(parent.Key))
			if _, exists := parentKeySet[pk]; exists {
				continue
			}
			parentKeySet[pk] = struct{}{}
			parentKeys = append(parentKeys, pk)
		}
		if len(parentKeys) > 0 {
			quoted := make([]string, 0, len(parentKeys))
			for _, pk := range parentKeys {
				quoted = append(quoted, fmt.Sprintf(`"%s"`, escapeJQL(pk)))
			}
			parentJQL := fmt.Sprintf("key in (%s) AND issuetype = Epic AND statusCategory != Done ORDER BY updated DESC", strings.Join(quoted, ","))
			if epicsRaw, _, eErr := c.queryJiraIssues(creds, parentJQL, buildIssueFieldsParam(sprintFieldID, "description"), 30, ""); eErr == nil {
				for _, er := range epicsRaw {
					collectEpic(er)
				}
			}
		}
	}

	// 3. ONLY when user explicitly enters a search query, live-search matching Epics across Jira
	if trimmed != "" {
		upper := strings.ToUpper(trimmed)
		var searchJQL string
		if issueKeyRe.MatchString(upper) {
			searchJQL = fmt.Sprintf(`issuetype = Epic AND statusCategory != Done AND (key = "%s" OR summary ~ "%s") ORDER BY updated DESC`, escapeJQL(upper), escapeJQL(trimmed))
		} else {
			esc := escapeJQL(trimmed)
			searchJQL = fmt.Sprintf(`issuetype = Epic AND statusCategory != Done AND (summary ~ "%s" OR text ~ "%s") ORDER BY updated DESC`, esc, esc)
		}
		liveRaw, _, err := c.queryJiraIssues(creds, searchJQL, buildIssueFieldsParam(sprintFieldID, "description"), 30, "")
		if err != nil {
			return types.JiraIssuePage{}, err
		}
		for _, er := range liveRaw {
			collectEpic(er)
		}
	}

	// Resolve open child tasks & description-mentioned tasks for any Leave Epic(s)
	if len(leaveEpicKeys) > 0 || len(descMentionKeys) > 0 {
		jqlParts := make([]string, 0, 2)
		if len(leaveEpicKeys) > 0 {
			uniq := make(map[string]struct{})
			quoted := make([]string, 0, len(leaveEpicKeys))
			for _, k := range leaveEpicKeys {
				uk := strings.ToUpper(strings.TrimSpace(k))
				if uk == "" {
					continue
				}
				if _, ok := uniq[uk]; ok {
					continue
				}
				uniq[uk] = struct{}{}
				quoted = append(quoted, fmt.Sprintf(`"%s"`, escapeJQL(uk)))
			}
			if len(quoted) > 0 {
				jqlParts = append(jqlParts, fmt.Sprintf("parent in (%s) AND statusCategory != Done", strings.Join(quoted, ",")))
			}
		}
		if len(descMentionKeys) > 0 {
			uniq := make(map[string]struct{})
			quoted := make([]string, 0, len(descMentionKeys))
			for _, k := range descMentionKeys {
				uk := strings.ToUpper(strings.TrimSpace(k))
				if uk == "" {
					continue
				}
				if _, ok := uniq[uk]; ok {
					continue
				}
				uniq[uk] = struct{}{}
				quoted = append(quoted, fmt.Sprintf(`"%s"`, escapeJQL(uk)))
			}
			if len(quoted) > 0 {
				jqlParts = append(jqlParts, fmt.Sprintf("key in (%s)", strings.Join(quoted, ",")))
			}
		}
		if len(jqlParts) > 0 {
			leaveJQL := "(" + strings.Join(jqlParts, " OR ") + ") ORDER BY updated DESC"
			if leaveRaw, _, lErr := c.queryJiraIssues(creds, leaveJQL, buildIssueFieldsParam(sprintFieldID), 30, ""); lErr == nil {
				for _, lr := range leaveRaw {
					iss, _, _ := parseJiraIssueRaw(lr, sprintFieldID)
					if iss.IsEpic {
						continue
					}
					iss.HintLabel = "休假任务"
					appendUnique(iss)
				}
			}
		}
	}

	if trimmed != "" {
		qLower := strings.ToLower(trimmed)
		filtered := make([]types.JiraIssue, 0, len(result))
		for _, iss := range result {
			if strings.Contains(strings.ToLower(iss.Key), qLower) ||
				strings.Contains(strings.ToLower(iss.Summary), qLower) ||
				strings.Contains(strings.ToLower(iss.HintLabel), qLower) ||
				strings.Contains(strings.ToLower(iss.SprintName), qLower) {
				filtered = append(filtered, iss)
			}
		}
		result = filtered
	}

	// Keep Leave tasks first, then Epics, then Recent Public items
	sort.SliceStable(result, func(i, j int) bool {
		rank := func(it types.JiraIssue) int {
			if it.HintLabel == "休假任务" {
				return 0
			}
			if it.IsEpic {
				return 1
			}
			return 2
		}
		return rank(result[i]) < rank(result[j])
	})

	return types.JiraIssuePage{Issues: result, NextPageToken: nil}, nil
}

func (c *Client) loadRecentLoggedCached(creds Creds, days int) ([]types.JiraIssue, map[int64]string, error) {
	if days <= 0 {
		days = 180
	}
	baseURL, _, err := c.assertJiraCreds(creds)
	if err != nil {
		return nil, nil, err
	}
	accountID := strings.TrimSpace(creds.AccountID)
	if accountID == "" {
		accountID, _, _, err = c.ResolveMyself(creds)
		if err != nil {
			return nil, nil, err
		}
	}
	cacheKey := fmt.Sprintf("%s|%s|%d", baseURL, accountID, days)
	c.cacheMu.Lock()
	if entry, ok := c.recentCache[cacheKey]; ok && time.Since(entry.fetchedAt) < 5*time.Minute {
		copiedIssues := append([]types.JiraIssue(nil), entry.issues...)
		copiedMap := make(map[int64]string, len(entry.dateByID))
		for k, v := range entry.dateByID {
			copiedMap[k] = v
		}
		c.cacheMu.Unlock()
		return copiedIssues, copiedMap, nil
	}
	c.cacheMu.Unlock()

	today := dateutil.TodayLocalDate()
	fromDate := dateutil.AddDays(today, -days)
	logs, err := c.fetchTempoRange(creds, accountID, fromDate, today)
	if err != nil {
		return nil, nil, err
	}

	dateByID := make(map[int64]string)
	ids := make([]int64, 0, len(logs))
	for _, l := range logs {
		id := l.Issue.ID
		if id <= 0 {
			continue
		}
		if prev, ok := dateByID[id]; !ok || l.StartDate > prev {
			if !ok {
				ids = append(ids, id)
			}
			dateByID[id] = l.StartDate
		}
	}
	if len(ids) == 0 {
		c.cacheMu.Lock()
		c.recentCache[cacheKey] = recentCacheEntry{fetchedAt: time.Now(), issues: []types.JiraIssue{}, dateByID: dateByID}
		c.cacheMu.Unlock()
		return []types.JiraIssue{}, dateByID, nil
	}

	metaMap := c.fetchIssueMapByIDs(creds, ids)
	issues := make([]types.JiraIssue, 0, len(ids))
	for _, id := range ids {
		meta, ok := metaMap[id]
		if !ok {
			continue
		}
		hint := ""
		if !meta.isEpic && meta.assigneeAccountID != accountID {
			hint = "近期工时"
		}
		issues = append(issues, types.JiraIssue{
			ID:             strconv.FormatInt(id, 10),
			Key:            meta.key,
			Summary:        meta.summary,
			Status:         meta.status,
			StatusCategory: meta.statusCategory,
			Updated:        meta.updated,
			IssueType:      meta.issueType,
			IsEpic:         meta.isEpic,
			SprintName:     meta.sprintName,
			IsActiveSprint: meta.isActiveSprint,
			LastLoggedDate: dateByID[id],
			HintLabel:      hint,
		})
	}
	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].LastLoggedDate != issues[j].LastLoggedDate {
			return issues[i].LastLoggedDate > issues[j].LastLoggedDate
		}
		return issues[i].Updated > issues[j].Updated
	})
	if len(issues) > 30 {
		issues = issues[:30]
	}

	c.cacheMu.Lock()
	c.recentCache[cacheKey] = recentCacheEntry{
		fetchedAt: time.Now(),
		issues:    append([]types.JiraIssue(nil), issues...),
		dateByID:  dateByID,
	}
	c.cacheMu.Unlock()
	return issues, dateByID, nil
}

func (c *Client) GetRecentLoggedIssues(creds Creds, days int) ([]types.JiraIssue, error) {
	issues, _, err := c.loadRecentLoggedCached(creds, days)
	if err != nil {
		return nil, err
	}
	return issues, nil
}

type issueMeta struct {
	key               string
	summary           string
	status            string
	statusCategory    string
	updated           string
	issueType         string
	isEpic            bool
	sprintName        string
	isActiveSprint    bool
	assigneeAccountID string
}

func (c *Client) fetchIssueMapByIDs(creds Creds, issueIDs []int64) map[int64]issueMeta {
	result := make(map[int64]issueMeta)
	seen := make(map[int64]struct{})
	unique := make([]int64, 0, len(issueIDs))
	for _, id := range issueIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return result
	}
	sprintFieldID := c.resolveSprintFieldID(creds)
	fieldsParam := buildIssueFieldsParam(sprintFieldID)
	const chunkSize = 80
	for i := 0; i < len(unique); i += chunkSize {
		end := i + chunkSize
		if end > len(unique) {
			end = len(unique)
		}
		idStrs := make([]string, 0, end-i)
		for _, id := range unique[i:end] {
			idStrs = append(idStrs, strconv.FormatInt(id, 10))
		}
		rawIssues, _, err := c.queryJiraIssues(creds, fmt.Sprintf("id in (%s)", strings.Join(idStrs, ",")), fieldsParam, len(idStrs), "")
		if err != nil {
			continue
		}
		for _, raw := range rawIssues {
			id, err := strconv.ParseInt(raw.ID, 10, 64)
			if err != nil || id <= 0 || raw.Key == "" {
				continue
			}
			iss, asg, _ := parseJiraIssueRaw(raw, sprintFieldID)
			summary := iss.Summary
			if summary == "(无标题)" {
				summary = raw.Key
			}
			result[id] = issueMeta{
				key:               iss.Key,
				summary:           summary,
				status:            iss.Status,
				statusCategory:    iss.StatusCategory,
				updated:           iss.Updated,
				issueType:         iss.IssueType,
				isEpic:            iss.IsEpic,
				sprintName:        iss.SprintName,
				isActiveSprint:    iss.IsActiveSprint,
				assigneeAccountID: asg,
			}
		}
	}
	return result
}

func (c *Client) resolveIssueID(creds Creds, key string) (int64, string, string, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return 0, "", "", err
	}
	req, err := http.NewRequest(http.MethodGet, baseURL+"/rest/api/3/issue/"+url.PathEscape(key)+"?fields=id,summary", nil)
	if err != nil {
		return 0, "", "", err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return 0, "", "", err
	}
	if status != http.StatusOK {
		return 0, "", "", fmt.Errorf("未找到 Jira 任务 %s（HTTP %d）", key, status)
	}
	var data struct {
		ID     string `json:"id"`
		Key    string `json:"key"`
		Fields struct {
			Summary string `json:"summary"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return 0, "", "", err
	}
	id, err := strconv.ParseInt(data.ID, 10, 64)
	if err != nil || id <= 0 {
		return 0, "", "", fmt.Errorf("Jira 返回了无效的 issueId：%s", key)
	}
	resKey := data.Key
	if resKey == "" {
		resKey = key
	}
	summary := strings.TrimSpace(data.Fields.Summary)
	if summary == "" {
		summary = resKey
	}
	return id, resKey, summary, nil
}

type tempoWorklogRaw struct {
	TempoWorklogID int64 `json:"tempoWorklogId"`
	Issue          struct {
		ID int64 `json:"id"`
	} `json:"issue"`
	Author struct {
		AccountID string `json:"accountId"`
	} `json:"author"`
	TimeSpentSeconds int    `json:"timeSpentSeconds"`
	StartDate        string `json:"startDate"`
	StartTime        string `json:"startTime"`
	Description      string `json:"description"`
}

type tempoListResp struct {
	Results  []tempoWorklogRaw `json:"results"`
	Metadata struct {
		Next string `json:"next"`
	} `json:"metadata"`
}

func (c *Client) fetchTempoRange(creds Creds, accountID, fromDate, toDate string) ([]tempoWorklogRaw, error) {
	token, err := assertTempoToken(creds)
	if err != nil {
		return nil, err
	}
	var all []tempoWorklogRaw
	nextURL := fmt.Sprintf("%s/worklogs/user/%s?from=%s&to=%s&limit=200", c.tempoAPIBase, url.PathEscape(accountID), url.QueryEscape(fromDate), url.QueryEscape(toDate))
	for guard := 0; nextURL != "" && guard < 10; guard++ {
		if !strings.HasPrefix(nextURL, c.tempoAPIBase) {
			parsed, err := url.Parse(nextURL)
			if err != nil || parsed.Scheme != "https" {
				return nil, errors.New("Tempo 返回了非法的分页地址")
			}
		}
		req, err := http.NewRequest(http.MethodGet, nextURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		status, body, err := c.doJSON(req)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("获取 Tempo 工时失败（HTTP %d），请检查 Tempo Token", status)
		}
		var page tempoListResp
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, errors.New("Tempo 返回了无效的工时列表响应")
		}
		all = append(all, page.Results...)
		nextURL = page.Metadata.Next
	}
	return all, nil
}

func (c *Client) GetWeekWorklogs(creds Creds, anchorWeekStart string, dailyTargetHours float64, todayOverride string) (types.WeekSummary, string, error) {
	weekStart, weekEnd, dates := dateutil.WeekBounds(anchorWeekStart)
	todayDate := todayOverride
	if todayDate == "" {
		todayDate = dateutil.TodayLocalDate()
	}
	accountID := strings.TrimSpace(creds.AccountID)
	if accountID == "" {
		var err error
		accountID, _, _, err = c.ResolveMyself(creds)
		if err != nil {
			return types.WeekSummary{}, "", err
		}
	}
	rawLogs, err := c.fetchTempoRange(creds, accountID, weekStart, weekEnd)
	if err != nil {
		return types.WeekSummary{}, accountID, err
	}
	ids := make([]int64, 0, len(rawLogs))
	for _, raw := range rawLogs {
		ids = append(ids, raw.Issue.ID)
	}
	issueMap := c.fetchIssueMapByIDs(creds, ids)

	byDate := make(map[string][]types.WorklogItem, 7)
	for _, d := range dates {
		byDate[d] = []types.WorklogItem{}
	}
	for _, raw := range rawLogs {
		issueID := raw.Issue.ID
		key := "未知"
		summary := "未知任务"
		issueType := ""
		isEpic := false
		sprintName := ""
		isActiveSprint := false
		if meta, ok := issueMap[issueID]; ok {
			key = meta.key
			summary = meta.summary
			issueType = meta.issueType
			isEpic = meta.isEpic
			sprintName = meta.sprintName
			isActiveSprint = meta.isActiveSprint
		} else if issueID > 0 {
			key = fmt.Sprintf("#%d", issueID)
		}
		st := raw.StartTime
		if len(st) >= 5 {
			st = st[:5]
		} else {
			st = "09:00"
		}
		item := types.WorklogItem{
			ID:               raw.TempoWorklogID,
			IssueID:          issueID,
			IssueKey:         key,
			IssueSummary:     summary,
			IssueType:        issueType,
			IsEpic:           isEpic,
			SprintName:       sprintName,
			IsActiveSprint:   isActiveSprint,
			StartDate:        raw.StartDate,
			StartTime:        st,
			TimeSpentSeconds: raw.TimeSpentSeconds,
			Description:      strings.TrimSpace(raw.Description),
		}
		if _, exists := byDate[item.StartDate]; exists {
			byDate[item.StartDate] = append(byDate[item.StartDate], item)
		}
	}

	weekTotal := 0
	todayTotal := 0
	todayFound := false
	workdayCount := 0
	targetSecondsPerDay := int(dailyTargetHours * 3600)
	days := make([]types.DaySummary, 0, 7)
	for _, d := range dates {
		items := byDate[d]
		sort.Slice(items, func(i, j int) bool {
			if items[i].StartTime != items[j].StartTime {
				return items[i].StartTime < items[j].StartTime
			}
			return items[i].ID < items[j].ID
		})
		total := 0
		for _, it := range items {
			total += it.TimeSpentSeconds
		}
		weekTotal += total
		if d == todayDate {
			todayTotal = total
			todayFound = true
		}
		info := holiday.Inspect(d)
		if info.IsWorkday {
			workdayCount++
		}
		days = append(days, types.DaySummary{
			Date:            d,
			Weekday:         dateutil.IsoWeekday(d),
			TotalSeconds:    total,
			IsWorkday:       info.IsWorkday,
			IsHoliday:       info.IsHoliday,
			IsMakeupWorkday: info.IsMakeupWorkday,
			HolidayName:     info.HolidayName,
			Items:           items,
		})
	}
	if !todayFound {
		todayLogs, err := c.fetchTempoRange(creds, accountID, todayDate, todayDate)
		if err == nil {
			for _, l := range todayLogs {
				todayTotal += l.TimeSpentSeconds
			}
		}
	}
	return types.WeekSummary{
		WeekStart:           weekStart,
		WeekEnd:             weekEnd,
		TargetSecondsPerDay: targetSecondsPerDay,
		WorkdayCount:        workdayCount,
		WeekTargetSeconds:   workdayCount * targetSecondsPerDay,
		WeekTotalSeconds:    weekTotal,
		TodayDate:           todayDate,
		TodayTotalSeconds:   todayTotal,
		Days:                days,
	}, accountID, nil
}

// GetIssueWorklogs fetches Tempo Cloud v4 worklogs for a single Jira issue, computing
// total time across all users and returning the current user's worklog items.
func (c *Client) GetIssueWorklogs(creds Creds, issueKeyOrID string) (types.IssueWorklogsSummary, error) {
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return types.IssueWorklogsSummary{}, err
	}
	iss, err := c.fetchSingleIssue(creds, ref)
	if err != nil {
		return types.IssueWorklogsSummary{}, err
	}
	issueID, err := strconv.ParseInt(iss.ID, 10, 64)
	if err != nil || issueID <= 0 {
		return types.IssueWorklogsSummary{}, fmt.Errorf("Jira 返回了无效的 issueId：%s", ref)
	}
	accountID := strings.TrimSpace(creds.AccountID)
	if accountID == "" {
		accountID, _, _, err = c.ResolveMyself(creds)
		if err != nil {
			return types.IssueWorklogsSummary{}, err
		}
	}
	token, err := assertTempoToken(creds)
	if err != nil {
		return types.IssueWorklogsSummary{}, err
	}

	var allRaw []tempoWorklogRaw
	nextURL := fmt.Sprintf("%s/worklogs/issue/%d?limit=1000", c.tempoAPIBase, issueID)
	for guard := 0; nextURL != "" && guard < 5; guard++ {
		if !strings.HasPrefix(nextURL, c.tempoAPIBase) {
			parsed, pErr := url.Parse(nextURL)
			if pErr != nil || parsed.Scheme != "https" {
				return types.IssueWorklogsSummary{}, errors.New("Tempo 返回了非法的分页地址")
			}
		}
		req, err := http.NewRequest(http.MethodGet, nextURL, nil)
		if err != nil {
			return types.IssueWorklogsSummary{}, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		status, body, err := c.doJSON(req)
		if err != nil {
			return types.IssueWorklogsSummary{}, err
		}
		if status != http.StatusOK {
			return types.IssueWorklogsSummary{}, fmt.Errorf("获取任务工时失败（HTTP %d），请检查 Tempo Token", status)
		}
		var page tempoListResp
		if err := json.Unmarshal(body, &page); err != nil {
			return types.IssueWorklogsSummary{}, errors.New("Tempo 返回了无效的任务工时响应")
		}
		allRaw = append(allRaw, page.Results...)
		nextURL = page.Metadata.Next
	}

	items := make([]types.WorklogItem, 0)
	allTotal := 0
	allCount := 0
	myTotal := 0
	myCount := 0
	for _, raw := range allRaw {
		allTotal += raw.TimeSpentSeconds
		allCount++
		authorID := strings.TrimSpace(raw.Author.AccountID)
		if authorID == "" || authorID != accountID {
			continue
		}
		st := raw.StartTime
		if len(st) >= 5 {
			st = st[:5]
		} else {
			st = "09:00"
		}
		items = append(items, types.WorklogItem{
			ID:               raw.TempoWorklogID,
			IssueID:          issueID,
			IssueKey:         iss.Key,
			IssueSummary:     iss.Summary,
			IssueType:        iss.IssueType,
			IsEpic:           iss.IsEpic,
			SprintName:       iss.SprintName,
			IsActiveSprint:   iss.IsActiveSprint,
			StartDate:        raw.StartDate,
			StartTime:        st,
			TimeSpentSeconds: raw.TimeSpentSeconds,
			Description:      strings.TrimSpace(raw.Description),
		})
		myTotal += raw.TimeSpentSeconds
		myCount++
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].StartDate != items[j].StartDate {
			return items[i].StartDate > items[j].StartDate
		}
		if items[i].StartTime != items[j].StartTime {
			return items[i].StartTime > items[j].StartTime
		}
		return items[i].ID > items[j].ID
	})

	return types.IssueWorklogsSummary{
		IssueKey:                iss.Key,
		IssueID:                 issueID,
		MyTotalSeconds:          myTotal,
		MyCount:                 myCount,
		AllTotalSeconds:         allTotal,
		AllCount:                allCount,
		OriginalEstimateSeconds: iss.OriginalEstimateSeconds,
		Items:                   items,
	}, nil
}

func (c *Client) GetTodayTotalSeconds(creds Creds, todayDate string) (int, error) {
	if todayDate == "" {
		todayDate = dateutil.TodayLocalDate()
	}
	accountID := strings.TrimSpace(creds.AccountID)
	if accountID == "" {
		var err error
		accountID, _, _, err = c.ResolveMyself(creds)
		if err != nil {
			return 0, err
		}
	}
	logs, err := c.fetchTempoRange(creds, accountID, todayDate, todayDate)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, l := range logs {
		total += l.TimeSpentSeconds
	}
	return total, nil
}

func normalizeStartTime(startTime string) string {
	t := strings.TrimSpace(startTime)
	if timeHHMMRe.MatchString(t) {
		return t + ":00"
	}
	if timeFullRe.MatchString(t) {
		return t
	}
	return "09:00:00"
}

func (c *Client) CreateWorklog(creds Creds, input types.WorklogCreateInput) (types.WorklogItem, error) {
	c.createMu.Lock()
	if c.inFlight {
		c.createMu.Unlock()
		return types.WorklogItem{}, errors.New("正在提交上一条工时，请稍候...")
	}
	c.inFlight = true
	c.createMu.Unlock()
	defer func() {
		c.createMu.Lock()
		c.inFlight = false
		c.createMu.Unlock()
	}()

	token, err := assertTempoToken(creds)
	if err != nil {
		return types.WorklogItem{}, err
	}
	if input.TimeSpentSeconds <= 0 {
		return types.WorklogItem{}, errors.New("工时时长必须大于 0")
	}
	accountID := strings.TrimSpace(creds.AccountID)
	if accountID == "" {
		accountID, _, _, err = c.ResolveMyself(creds)
		if err != nil {
			return types.WorklogItem{}, err
		}
	}

	issueID := input.IssueID
	issueKey := strings.ToUpper(strings.TrimSpace(input.IssueKeyOrID))
	issueSummary := issueKey
	if issueID <= 0 {
		isID, idVal, keyVal, vErr := ValidateIssueKeyOrID(input.IssueKeyOrID)
		if vErr != nil {
			return types.WorklogItem{}, vErr
		}
		if isID {
			issueID = idVal
			m := c.fetchIssueMapByIDs(creds, []int64{issueID})
			if meta, ok := m[issueID]; ok {
				issueKey = meta.key
				issueSummary = meta.summary
			} else {
				issueKey = fmt.Sprintf("#%d", issueID)
				issueSummary = issueKey
			}
		} else {
			issueID, issueKey, issueSummary, err = c.resolveIssueID(creds, keyVal)
			if err != nil {
				return types.WorklogItem{}, err
			}
		}
	}

	startTime := normalizeStartTime(input.StartTime)
	payload := map[string]any{
		"issueId":          issueID,
		"authorAccountId":  accountID,
		"startDate":        input.StartDate,
		"startTime":        startTime,
		"timeSpentSeconds": input.TimeSpentSeconds,
		"description":      strings.TrimSpace(input.Description),
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return types.WorklogItem{}, err
	}
	req, err := http.NewRequest(http.MethodPost, c.tempoAPIBase+"/worklogs", bytes.NewReader(buf))
	if err != nil {
		return types.WorklogItem{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return types.WorklogItem{}, err
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return types.WorklogItem{}, fmt.Errorf("提交 Tempo 工时失败（HTTP %d），请检查 Token 或必填属性", status)
	}
	var resp struct {
		TempoWorklogID int64 `json:"tempoWorklogId"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || resp.TempoWorklogID <= 0 {
		return types.WorklogItem{}, errors.New("Tempo 未返回有效的工时记录 ID，请到 Tempo 页面核实")
	}
	c.invalidateRecentCache()
	return types.WorklogItem{
		ID:               resp.TempoWorklogID,
		IssueID:          issueID,
		IssueKey:         issueKey,
		IssueSummary:     issueSummary,
		StartDate:        input.StartDate,
		StartTime:        startTime[:5],
		TimeSpentSeconds: input.TimeSpentSeconds,
		Description:      strings.TrimSpace(input.Description),
	}, nil
}

func (c *Client) UpdateWorklog(creds Creds, input types.WorklogUpdateInput) (types.WorklogItem, error) {
	token, err := assertTempoToken(creds)
	if err != nil {
		return types.WorklogItem{}, err
	}
	if input.TimeSpentSeconds <= 0 {
		return types.WorklogItem{}, errors.New("工时时长必须大于 0")
	}
	accountID := strings.TrimSpace(creds.AccountID)
	if accountID == "" {
		accountID, _, _, err = c.ResolveMyself(creds)
		if err != nil {
			return types.WorklogItem{}, err
		}
	}
	startTime := normalizeStartTime(input.StartTime)
	// Tempo v4 PUT does NOT accept issueId.
	payload := map[string]any{
		"authorAccountId":  accountID,
		"startDate":        input.StartDate,
		"startTime":        startTime,
		"timeSpentSeconds": input.TimeSpentSeconds,
		"description":      strings.TrimSpace(input.Description),
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return types.WorklogItem{}, err
	}
	req, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/worklogs/%d", c.tempoAPIBase, input.ID), bytes.NewReader(buf))
	if err != nil {
		return types.WorklogItem{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return types.WorklogItem{}, err
	}
	if status != http.StatusOK {
		return types.WorklogItem{}, fmt.Errorf("更新 Tempo 工时失败（HTTP %d）", status)
	}
	var raw tempoWorklogRaw
	_ = json.Unmarshal(body, &raw)
	issueID := raw.Issue.ID
	issueKey := fmt.Sprintf("#%d", issueID)
	issueSummary := ""
	if issueID > 0 {
		m := c.fetchIssueMapByIDs(creds, []int64{issueID})
		if meta, ok := m[issueID]; ok {
			issueKey = meta.key
			issueSummary = meta.summary
		}
	}
	outID := raw.TempoWorklogID
	if outID == 0 {
		outID = input.ID
	}
	outDate := raw.StartDate
	if outDate == "" {
		outDate = input.StartDate
	}
	outTime := raw.StartTime
	if len(outTime) >= 5 {
		outTime = outTime[:5]
	} else {
		outTime = startTime[:5]
	}
	outSecs := raw.TimeSpentSeconds
	if outSecs <= 0 {
		outSecs = input.TimeSpentSeconds
	}
	outDesc := strings.TrimSpace(raw.Description)
	if outDesc == "" {
		outDesc = strings.TrimSpace(input.Description)
	}
	return types.WorklogItem{
		ID:               outID,
		IssueID:          issueID,
		IssueKey:         issueKey,
		IssueSummary:     issueSummary,
		StartDate:        outDate,
		StartTime:        outTime,
		TimeSpentSeconds: outSecs,
		Description:      outDesc,
	}, nil
}

func (c *Client) DeleteWorklog(creds Creds, id int64) error {
	token, err := assertTempoToken(creds)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/worklogs/%d", c.tempoAPIBase, id), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	status, _, err := c.doJSON(req)
	if err != nil {
		return err
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return fmt.Errorf("删除 Tempo 工时失败（HTTP %d）", status)
	}
	c.invalidateRecentCache()
	return nil
}

func parseJiraError(status int, body []byte, fallback string) error {
	var payload struct {
		ErrorMessages []string          `json:"errorMessages"`
		Errors        map[string]string `json:"errors"`
	}
	_ = json.Unmarshal(body, &payload)

	parts := make([]string, 0, len(payload.ErrorMessages)+len(payload.Errors))
	for _, m := range payload.ErrorMessages {
		if trimmed := strings.TrimSpace(m); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	for k, v := range payload.Errors {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			parts = append(parts, k+": "+trimmed)
		}
	}
	if len(parts) > 0 {
		return fmt.Errorf("%s（HTTP %d）：%s", fallback, status, strings.Join(parts, "；"))
	}
	if status == http.StatusForbidden {
		return errors.New("没有权限执行该操作（仅作者或项目管理员可操作）")
	}
	return fmt.Errorf("%s（HTTP %d）", fallback, status)
}

func validateIssueRef(issueKeyOrID string) (string, error) {
	isID, idVal, keyVal, err := ValidateIssueKeyOrID(issueKeyOrID)
	if err != nil {
		return "", err
	}
	if isID {
		return strconv.FormatInt(idVal, 10), nil
	}
	return keyVal, nil
}

func validateCommentID(commentID string) (string, error) {
	trimmed := strings.TrimSpace(commentID)
	if trimmed == "" || strings.ContainsAny(trimmed, "/\\?#") {
		return "", errors.New("无效的评论 ID")
	}
	return trimmed, nil
}

type jiraCommentRaw struct {
	ID     string `json:"id"`
	Author struct {
		AccountID   string `json:"accountId"`
		DisplayName string `json:"displayName"`
	} `json:"author"`
	Body    json.RawMessage `json:"body"`
	Created string          `json:"created"`
	Updated string          `json:"updated"`
}

func toJiraComment(raw jiraCommentRaw) types.JiraComment {
	bodyText, hasRich := ExtractADFText(raw.Body)
	authorName := strings.TrimSpace(raw.Author.DisplayName)
	if authorName == "" {
		authorName = "Jira 用户"
	}
	var adfCopy json.RawMessage
	if len(bytes.TrimSpace(raw.Body)) > 0 && string(bytes.TrimSpace(raw.Body)) != "null" {
		adfCopy = append(json.RawMessage(nil), raw.Body...)
	}
	return types.JiraComment{
		ID:              raw.ID,
		AuthorAccountID: strings.TrimSpace(raw.Author.AccountID),
		AuthorName:      authorName,
		Body:            bodyText,
		BodyADF:         adfCopy,
		Created:         raw.Created,
		Updated:         raw.Updated,
		HasRichContent:  hasRich,
	}
}

func resolveCommentADFBody(bodyText string, bodyADF json.RawMessage) (any, error) {
	trimmedADF := bytes.TrimSpace(bodyADF)
	if len(trimmedADF) > 0 && string(trimmedADF) != "null" {
		var doc map[string]any
		if err := json.Unmarshal(trimmedADF, &doc); err != nil {
			return nil, errors.New("评论富文本 ADF 格式无效")
		}
		if t, _ := doc["type"].(string); t != "doc" {
			return nil, errors.New("评论富文本 ADF 根节点必须为 doc")
		}
		extracted, _ := ExtractADFText(trimmedADF)
		if strings.TrimSpace(extracted) == "" && strings.TrimSpace(bodyText) == "" {
			return nil, errors.New("评论内容不能为空")
		}
		return doc, nil
	}
	if strings.TrimSpace(bodyText) == "" {
		return nil, errors.New("评论内容不能为空")
	}
	return BuildADFFromText(bodyText), nil
}

func (c *Client) GetIssueTransitions(creds Creds, issueKeyOrID string) ([]types.JiraTransition, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return nil, err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return nil, err
	}
	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "/transitions?expand=transitions.fields"
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, parseJiraError(status, body, "获取任务可切换状态失败")
	}
	var parsed struct {
		Transitions []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			HasScreen bool   `json:"hasScreen"`
			To        struct {
				Name           string `json:"name"`
				StatusCategory struct {
					Key string `json:"key"`
				} `json:"statusCategory"`
			} `json:"to"`
			Fields map[string]struct {
				Name     string `json:"name"`
				Required bool   `json:"required"`
				Schema   struct {
					Type  string `json:"type"`
					Items string `json:"items"`
				} `json:"schema"`
				AllowedValues []struct {
					ID    string `json:"id"`
					Name  string `json:"name"`
					Value string `json:"value"`
				} `json:"allowedValues"`
				DefaultValue any `json:"defaultValue"`
			} `json:"fields"`
		} `json:"transitions"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, errors.New("Jira 返回了无效的状态流转响应")
	}
	out := make([]types.JiraTransition, 0, len(parsed.Transitions))
	for _, t := range parsed.Transitions {
		toStatus := strings.TrimSpace(t.To.Name)
		if toStatus == "" {
			toStatus = strings.TrimSpace(t.Name)
		}
		var fields []types.JiraTransitionField
		if len(t.Fields) > 0 {
			fields = make([]types.JiraTransitionField, 0, len(t.Fields))
			for key, f := range t.Fields {
				var allowed []types.JiraFieldOption
				if len(f.AllowedValues) > 0 {
					allowed = make([]types.JiraFieldOption, 0, len(f.AllowedValues))
					for _, opt := range f.AllowedValues {
						allowed = append(allowed, types.JiraFieldOption{
							ID:    opt.ID,
							Name:  opt.Name,
							Value: opt.Value,
						})
					}
				}
				name := strings.TrimSpace(f.Name)
				if name == "" {
					name = key
				}
				fields = append(fields, types.JiraTransitionField{
					Key:           key,
					Name:          name,
					Required:      f.Required,
					SchemaType:    f.Schema.Type,
					SchemaItems:   f.Schema.Items,
					AllowedValues: allowed,
					DefaultValue:  f.DefaultValue,
				})
			}
			sort.Slice(fields, func(i, j int) bool {
				if fields[i].Required != fields[j].Required {
					return fields[i].Required
				}
				return fields[i].Key < fields[j].Key
			})
		}
		out = append(out, types.JiraTransition{
			ID:               t.ID,
			Name:             strings.TrimSpace(t.Name),
			ToStatus:         toStatus,
			ToStatusCategory: t.To.StatusCategory.Key,
			HasScreen:        t.HasScreen,
			Fields:           fields,
		})
	}
	return out, nil
}

// TransitionValidationError represents a Jira HTTP 400 validation failure during status transition.
type TransitionValidationError struct {
	Message       string
	ErrorMessages []string
	ErrorFields   map[string]string
}

func (e *TransitionValidationError) Error() string {
	return e.Message
}

func parseTransitionValidationError(status int, body []byte, fallback string) error {
	if status != http.StatusBadRequest {
		return parseJiraError(status, body, fallback)
	}
	var parsed struct {
		ErrorMessages []string          `json:"errorMessages"`
		Errors        map[string]string `json:"errors"`
	}
	_ = json.Unmarshal(body, &parsed)
	msg := parseJiraError(status, body, fallback).Error()
	if len(parsed.ErrorMessages) == 0 && len(parsed.Errors) == 0 {
		return errors.New(msg)
	}
	return &TransitionValidationError{
		Message:       msg,
		ErrorMessages: parsed.ErrorMessages,
		ErrorFields:   parsed.Errors,
	}
}

func (c *Client) TransitionIssue(creds Creds, issueKeyOrID, transitionID string, fields map[string]any) (types.JiraIssue, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return types.JiraIssue{}, err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return types.JiraIssue{}, err
	}
	tid := strings.TrimSpace(transitionID)
	if tid == "" {
		return types.JiraIssue{}, errors.New("请选择目标状态")
	}
	reqPayload := map[string]any{
		"transition": map[string]string{
			"id": tid,
		},
	}
	if len(fields) > 0 {
		reqPayload["fields"] = fields
	}
	buf, err := json.Marshal(reqPayload)
	if err != nil {
		return types.JiraIssue{}, err
	}
	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "/transitions"
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(buf))
	if err != nil {
		return types.JiraIssue{}, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return types.JiraIssue{}, err
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return types.JiraIssue{}, parseTransitionValidationError(status, body, "切换任务状态失败")
	}

	// Fetch authoritative updated issue state including sprint & issuetype
	return c.fetchSingleIssue(creds, ref)
}

func (c *Client) fetchSingleIssue(creds Creds, ref string) (types.JiraIssue, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return types.JiraIssue{}, err
	}
	sprintFieldID := c.resolveSprintFieldID(creds)
	getFields := buildIssueFieldsParam(sprintFieldID)
	getEndpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "?fields=" + url.QueryEscape(getFields)
	getReq, err := http.NewRequest(http.MethodGet, getEndpoint, nil)
	if err != nil {
		return types.JiraIssue{}, err
	}
	getReq.Header.Set("Authorization", auth)
	getReq.Header.Set("Accept", "application/json")
	getStatus, getBody, err := c.doJSON(getReq)
	if err != nil {
		return types.JiraIssue{}, err
	}
	if getStatus != http.StatusOK {
		return types.JiraIssue{}, parseJiraError(getStatus, getBody, "刷新任务信息失败")
	}
	var item jiraIssueRaw
	if err := json.Unmarshal(getBody, &item); err != nil {
		return types.JiraIssue{}, errors.New("Jira 返回了无效的任务详情响应")
	}
	iss, _, _ := parseJiraIssueRaw(item, sprintFieldID)
	if iss.Summary == "(无标题)" && iss.Key != "" {
		iss.Summary = iss.Key
	}
	return iss, nil
}

func (c *Client) ListComments(creds Creds, issueKeyOrID string) (types.JiraCommentList, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return types.JiraCommentList{}, err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return types.JiraCommentList{}, err
	}
	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "/comment?orderBy=-created&maxResults=50"
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return types.JiraCommentList{}, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return types.JiraCommentList{}, err
	}
	if status != http.StatusOK {
		return types.JiraCommentList{}, parseJiraError(status, body, "拉取评论列表失败")
	}
	var parsed struct {
		Total    int              `json:"total"`
		Comments []jiraCommentRaw `json:"comments"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return types.JiraCommentList{}, errors.New("Jira 返回了无效的评论列表响应")
	}
	comments := make([]types.JiraComment, 0, len(parsed.Comments))
	for _, raw := range parsed.Comments {
		comments = append(comments, toJiraComment(raw))
	}
	mediaMap := c.enrichCommentsWithMediaMap(creds, ref, comments)
	return types.JiraCommentList{
		Comments:         comments,
		Total:            parsed.Total,
		CurrentAccountID: strings.TrimSpace(creds.AccountID),
		MediaURLMap:      mediaMap,
	}, nil
}

func collectADFMediaIDs(raw json.RawMessage, out map[string]struct{}) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return
	}
	var root adfNode
	if err := json.Unmarshal(trimmed, &root); err != nil {
		return
	}
	var walk func(n adfNode)
	walk = func(n adfNode) {
		if n.Type == "media" {
			if id, ok := n.Attrs["id"].(string); ok && strings.TrimSpace(id) != "" {
				out[strings.TrimSpace(id)] = struct{}{}
			}
		}
		for _, ch := range n.Content {
			walk(ch)
		}
	}
	walk(root)
}

func (c *Client) resolveAttachmentMediaUUID(baseURL, auth, attachmentID string) (string, error) {
	cacheKey := baseURL + "|" + attachmentID
	c.cacheMu.Lock()
	if uuid, ok := c.mediaUUIDCache[cacheKey]; ok && uuid != "" {
		c.cacheMu.Unlock()
		return uuid, nil
	}
	c.cacheMu.Unlock()

	req, err := http.NewRequest(http.MethodGet, baseURL+"/rest/api/3/attachment/content/"+url.PathEscape(attachmentID), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", auth)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	loc := resp.Header.Get("Location")
	if loc != "" {
		if m := mediaUUIDRe.FindStringSubmatch(loc); len(m) >= 2 {
			uuid := strings.ToLower(m[1])
			c.cacheMu.Lock()
			c.mediaUUIDCache[cacheKey] = uuid
			c.cacheMu.Unlock()
			return uuid, nil
		}
	}
	return "", fmt.Errorf("无法解析附件 %s 的 Media UUID（HTTP %d）", attachmentID, resp.StatusCode)
}

func (c *Client) enrichCommentsWithMediaMap(creds Creds, ref string, comments []types.JiraComment) map[string]string {
	needed := make(map[string]struct{})
	for _, cm := range comments {
		collectADFMediaIDs(cm.BodyADF, needed)
	}
	if len(needed) == 0 {
		return nil
	}
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return nil
	}
	urlMap := make(map[string]string)

	// Populate from cache first
	c.cacheMu.Lock()
	prefix := baseURL + "|"
	for k, uuid := range c.mediaUUIDCache {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		if _, want := needed[uuid]; want {
			attID := strings.TrimPrefix(k, prefix)
			urlMap[uuid] = fmt.Sprintf("/api/issues/%s/attachments/%s/content", url.PathEscape(ref), url.PathEscape(attID))
		}
	}
	c.cacheMu.Unlock()

	missing := false
	for id := range needed {
		if _, ok := urlMap[id]; !ok {
			missing = true
			break
		}
	}
	if !missing {
		return urlMap
	}

	// Fetch attachment list for this issue and probe UUIDs (up to 25 newest attachments)
	req, err := http.NewRequest(http.MethodGet, baseURL+"/rest/api/3/issue/"+url.PathEscape(ref)+"?fields=attachment", nil)
	if err != nil {
		return urlMap
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil || status != http.StatusOK {
		return urlMap
	}
	var parsed struct {
		Fields struct {
			Attachment []struct {
				ID       string `json:"id"`
				MimeType string `json:"mimeType"`
			} `json:"attachment"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return urlMap
	}
	atts := parsed.Fields.Attachment
	limit := 25
	start := 0
	if len(atts) > limit {
		start = len(atts) - limit
	}
	for i := len(atts) - 1; i >= start; i-- {
		att := atts[i]
		if att.ID == "" {
			continue
		}
		if att.MimeType != "" && !strings.HasPrefix(strings.ToLower(att.MimeType), "image/") {
			continue
		}
		uuid, err := c.resolveAttachmentMediaUUID(baseURL, auth, att.ID)
		if err != nil || uuid == "" {
			continue
		}
		if _, want := needed[uuid]; want {
			urlMap[uuid] = fmt.Sprintf("/api/issues/%s/attachments/%s/content", url.PathEscape(ref), url.PathEscape(att.ID))
		}
		allFound := true
		for id := range needed {
			if _, ok := urlMap[id]; !ok {
				allFound = false
				break
			}
		}
		if allFound {
			break
		}
	}
	if len(urlMap) == 0 {
		return nil
	}
	return urlMap
}

func validateAttachmentID(attachmentID string) (string, error) {
	trimmed := strings.TrimSpace(attachmentID)
	if trimmed == "" || !digitsRe.MatchString(trimmed) {
		return "", errors.New("无效的附件 ID")
	}
	return trimmed, nil
}

func (c *Client) ListAttachments(creds Creds, issueKeyOrID string) ([]types.JiraAttachment, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return nil, err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return nil, err
	}
	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "?fields=attachment"
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")

	status, body, err := c.doJSON(req)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, parseJiraError(status, body, "获取附件列表失败")
	}
	var payload struct {
		Fields struct {
			Attachment []struct {
				ID       string `json:"id"`
				Filename string `json:"filename"`
				MimeType string `json:"mimeType"`
				Size     int64  `json:"size"`
				Created  string `json:"created"`
				Author   struct {
					DisplayName string `json:"displayName"`
					AccountID   string `json:"accountId"`
				} `json:"author"`
			} `json:"attachment"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("解析附件列表失败：%s", err.Error())
	}
	out := make([]types.JiraAttachment, 0, len(payload.Fields.Attachment))
	for _, att := range payload.Fields.Attachment {
		if att.ID == "" {
			continue
		}
		out = append(out, types.JiraAttachment{
			ID:              att.ID,
			Filename:        att.Filename,
			MimeType:        att.MimeType,
			Size:            att.Size,
			Created:         att.Created,
			AuthorName:      att.Author.DisplayName,
			AuthorAccountID: att.Author.AccountID,
			ContentURL:      fmt.Sprintf("/api/issues/%s/attachments/%s/content", url.PathEscape(ref), url.PathEscape(att.ID)),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Created > out[j].Created
	})
	return out, nil
}

func (c *Client) DeleteAttachment(creds Creds, attachmentID string) error {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return err
	}
	attID, err := validateAttachmentID(attachmentID)
	if err != nil {
		return err
	}
	endpoint := baseURL + "/rest/api/3/attachment/" + url.PathEscape(attID)
	req, err := http.NewRequest(http.MethodDelete, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")

	status, body, err := c.doJSON(req)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return parseJiraError(status, body, "删除附件失败")
	}
	return nil
}

func (c *Client) UploadAttachment(creds Creds, issueKeyOrID, filename, mimeType string, content io.Reader) (types.JiraAttachmentUploadResult, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return types.JiraAttachmentUploadResult{}, err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return types.JiraAttachmentUploadResult{}, err
	}
	cleanName := strings.TrimSpace(filename)
	if cleanName == "" {
		cleanName = "attachment"
	}
	cleanName = strings.ReplaceAll(cleanName, `"`, "_")
	cleanName = strings.ReplaceAll(cleanName, "\r", "")
	cleanName = strings.ReplaceAll(cleanName, "\n", "")

	resolvedMIME := strings.TrimSpace(mimeType)
	if resolvedMIME == "" || resolvedMIME == "application/octet-stream" {
		if detected := mime.TypeByExtension(filepath.Ext(cleanName)); detected != "" {
			resolvedMIME = detected
		} else {
			resolvedMIME = "application/octet-stream"
		}
	}

	var bodyBuf bytes.Buffer
	writer := multipart.NewWriter(&bodyBuf)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, cleanName))
	h.Set("Content-Type", resolvedMIME)
	part, err := writer.CreatePart(h)
	if err != nil {
		return types.JiraAttachmentUploadResult{}, err
	}
	written, err := io.Copy(part, io.LimitReader(content, MaxAttachmentSize+1))
	if err != nil {
		return types.JiraAttachmentUploadResult{}, fmt.Errorf("读取文件内容失败：%s", err.Error())
	}
	if written > MaxAttachmentSize {
		return types.JiraAttachmentUploadResult{}, errors.New("附件大小不能超过 50MB")
	}
	if err := writer.Close(); err != nil {
		return types.JiraAttachmentUploadResult{}, err
	}

	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "/attachments"
	req, err := http.NewRequest(http.MethodPost, endpoint, &bodyBuf)
	if err != nil {
		return types.JiraAttachmentUploadResult{}, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("X-Atlassian-Token", "no-check")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", writer.FormDataContentType())

	status, body, err := c.doJSON(req)
	if err != nil {
		return types.JiraAttachmentUploadResult{}, err
	}
	if status != http.StatusOK && status != http.StatusCreated {
		return types.JiraAttachmentUploadResult{}, parseJiraError(status, body, "上传附件失败")
	}
	var uploaded []struct {
		ID       string `json:"id"`
		Filename string `json:"filename"`
		MimeType string `json:"mimeType"`
		Size     int64  `json:"size"`
	}
	if err := json.Unmarshal(body, &uploaded); err != nil || len(uploaded) == 0 || uploaded[0].ID == "" {
		return types.JiraAttachmentUploadResult{}, errors.New("Jira 未返回有效的附件信息")
	}
	att := uploaded[0]
	var mediaID string
	if strings.HasPrefix(strings.ToLower(att.MimeType), "image/") {
		if id, mErr := c.resolveAttachmentMediaUUID(baseURL, auth, att.ID); mErr == nil {
			mediaID = id
		} else {
			return types.JiraAttachmentUploadResult{}, mErr
		}
	}
	return types.JiraAttachmentUploadResult{
		AttachmentID: att.ID,
		MediaID:      mediaID,
		Filename:     att.Filename,
		MimeType:     att.MimeType,
		Size:         att.Size,
		PreviewURL:   fmt.Sprintf("/api/issues/%s/attachments/%s/content", url.PathEscape(ref), url.PathEscape(att.ID)),
	}, nil
}

func (c *Client) ProxyAttachmentContent(creds Creds, issueKeyOrID, attachmentID string) (io.ReadCloser, string, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return nil, "", err
	}
	if _, err := validateIssueRef(issueKeyOrID); err != nil {
		return nil, "", err
	}
	attID, err := validateAttachmentID(attachmentID)
	if err != nil {
		return nil, "", err
	}
	jiraParsed, err := url.Parse(baseURL)
	if err != nil {
		return nil, "", err
	}
	nextURL := baseURL + "/rest/api/3/attachment/content/" + url.PathEscape(attID)
	for hop := 0; hop < 4; hop++ {
		targetParsed, err := url.Parse(nextURL)
		if err != nil || (targetParsed.Scheme != "https" && targetParsed.Scheme != "http") {
			return nil, "", errors.New("附件重定向地址无效")
		}
		req, err := http.NewRequest(http.MethodGet, nextURL, nil)
		if err != nil {
			return nil, "", err
		}
		// Security: ONLY send Jira Basic Auth to the Jira host itself, NEVER to external redirect hosts.
		if strings.EqualFold(targetParsed.Host, jiraParsed.Host) {
			req.Header.Set("Authorization", auth)
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, "", fmt.Errorf("获取附件图片失败：%s", err.Error())
		}
		if resp.StatusCode == http.StatusFound ||
			resp.StatusCode == http.StatusMovedPermanently ||
			resp.StatusCode == http.StatusSeeOther ||
			resp.StatusCode == http.StatusTemporaryRedirect ||
			resp.StatusCode == http.StatusPermanentRedirect {
			loc := resp.Header.Get("Location")
			_ = resp.Body.Close()
			if loc == "" {
				return nil, "", errors.New("附件重定向缺少 Location")
			}
			resolved, rErr := targetParsed.Parse(loc)
			if rErr != nil {
				return nil, "", errors.New("附件重定向地址无法解析")
			}
			nextURL = resolved.String()
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return nil, "", fmt.Errorf("加载附件图片失败（HTTP %d）", resp.StatusCode)
		}
		ct := strings.TrimSpace(resp.Header.Get("Content-Type"))
		if ct == "" {
			ct = "application/octet-stream"
		}
		return resp.Body, ct, nil
	}
	return nil, "", errors.New("附件重定向次数过多")
}

func (c *Client) CreateComment(creds Creds, issueKeyOrID, bodyText string, bodyADF json.RawMessage) (types.JiraComment, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return types.JiraComment{}, err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return types.JiraComment{}, err
	}
	adfBody, err := resolveCommentADFBody(bodyText, bodyADF)
	if err != nil {
		return types.JiraComment{}, err
	}
	buf, err := json.Marshal(map[string]any{
		"body": adfBody,
	})
	if err != nil {
		return types.JiraComment{}, err
	}
	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "/comment"
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(buf))
	if err != nil {
		return types.JiraComment{}, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return types.JiraComment{}, err
	}
	if status != http.StatusCreated && status != http.StatusOK {
		return types.JiraComment{}, parseJiraError(status, body, "发表评论失败")
	}
	var raw jiraCommentRaw
	if err := json.Unmarshal(body, &raw); err != nil {
		return types.JiraComment{}, errors.New("Jira 返回了无效的评论响应")
	}
	return toJiraComment(raw), nil
}

func (c *Client) UpdateComment(creds Creds, issueKeyOrID, commentID, bodyText string, bodyADF json.RawMessage) (types.JiraComment, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return types.JiraComment{}, err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return types.JiraComment{}, err
	}
	cid, err := validateCommentID(commentID)
	if err != nil {
		return types.JiraComment{}, err
	}
	adfBody, err := resolveCommentADFBody(bodyText, bodyADF)
	if err != nil {
		return types.JiraComment{}, err
	}
	buf, err := json.Marshal(map[string]any{
		"body": adfBody,
	})
	if err != nil {
		return types.JiraComment{}, err
	}
	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "/comment/" + url.PathEscape(cid)
	req, err := http.NewRequest(http.MethodPut, endpoint, bytes.NewReader(buf))
	if err != nil {
		return types.JiraComment{}, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return types.JiraComment{}, err
	}
	if status != http.StatusOK {
		return types.JiraComment{}, parseJiraError(status, body, "更新评论失败")
	}
	var raw jiraCommentRaw
	if err := json.Unmarshal(body, &raw); err != nil {
		return types.JiraComment{}, errors.New("Jira 返回了无效的评论更新响应")
	}
	return toJiraComment(raw), nil
}

func (c *Client) DeleteComment(creds Creds, issueKeyOrID, commentID string) error {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return err
	}
	cid, err := validateCommentID(commentID)
	if err != nil {
		return err
	}
	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "/comment/" + url.PathEscape(cid)
	req, err := http.NewRequest(http.MethodDelete, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return parseJiraError(status, body, "删除评论失败")
	}
	return nil
}
