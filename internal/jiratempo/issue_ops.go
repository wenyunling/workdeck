package jiratempo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"tempodesk/internal/types"
)

type jiraMetaFieldRaw struct {
	Key      string `json:"key"`
	FieldID  string `json:"fieldId"`
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Schema   struct {
		Type   string `json:"type"`
		Items  string `json:"items"`
		Custom string `json:"custom"`
	} `json:"schema"`
	AllowedValues []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"allowedValues"`
	DefaultValue any `json:"defaultValue"`
}

func convertMetaField(key string, f jiraMetaFieldRaw, currentValue any) types.JiraTransitionField {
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
	return types.JiraTransitionField{
		Key:           key,
		Name:          name,
		Required:      f.Required,
		SchemaType:    f.Schema.Type,
		SchemaItems:   f.Schema.Items,
		SchemaCustom:  f.Schema.Custom,
		AllowedValues: allowed,
		DefaultValue:  f.DefaultValue,
		CurrentValue:  currentValue,
	}
}

func isIgnoredEditField(key, sprintFieldID string) bool {
	if sprintFieldID != "" && key == sprintFieldID {
		return true
	}
	switch key {
	case "attachment", "comment", "issuelinks", "worklog", "timetracking",
		"watches", "votes", "subtasks", "summary", "description", "status",
		"reporter", "creator", "created", "updated", "project", "issuetype",
		"assignee", "parent", "fixVersions", "versions":
		return true
	}
	return false
}

func isTaskTypeFieldName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "任务类型", "task", "task type":
		return true
	}
	return false
}

func isIgnoredCreateRequiredField(key, sprintFieldID string) bool {
	if sprintFieldID != "" && key == sprintFieldID {
		return true
	}
	switch key {
	case "project", "issuetype", "summary", "description", "reporter", "assignee", "parent", "attachment":
		return true
	}
	return false
}

func isEmptyFieldValue(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// GetIssueEditFields fetches editable fields and their current values via Jira editmeta.
func (c *Client) GetIssueEditFields(creds Creds, issueKeyOrID string) ([]types.JiraTransitionField, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return nil, err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return nil, err
	}
	sprintFieldID := c.resolveSprintFieldID(creds)

	metaEndpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "/editmeta"
	metaReq, err := http.NewRequest(http.MethodGet, metaEndpoint, nil)
	if err != nil {
		return nil, err
	}
	metaReq.Header.Set("Authorization", auth)
	metaReq.Header.Set("Accept", "application/json")
	metaStatus, metaBody, err := c.doJSON(metaReq)
	if err != nil {
		return nil, err
	}
	if metaStatus != http.StatusOK {
		return nil, parseJiraError(metaStatus, metaBody, "获取任务可编辑字段失败")
	}

	var metaResp struct {
		Fields map[string]jiraMetaFieldRaw `json:"fields"`
	}
	if err := json.Unmarshal(metaBody, &metaResp); err != nil {
		return nil, errors.New("Jira 返回了无效的 editmeta 响应")
	}

	// Load current values (best-effort)
	currentValues := make(map[string]any)
	issueEndpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref)
	issueReq, _ := http.NewRequest(http.MethodGet, issueEndpoint, nil)
	issueReq.Header.Set("Authorization", auth)
	issueReq.Header.Set("Accept", "application/json")
	if iStatus, iBody, iErr := c.doJSON(issueReq); iErr == nil && iStatus == http.StatusOK {
		var issueResp struct {
			Fields map[string]any `json:"fields"`
		}
		if json.Unmarshal(iBody, &issueResp) == nil && issueResp.Fields != nil {
			currentValues = issueResp.Fields
		}
	}

	out := make([]types.JiraTransitionField, 0, len(metaResp.Fields))
	for key, f := range metaResp.Fields {
		if isIgnoredEditField(key, sprintFieldID) {
			continue
		}
		out = append(out, convertMetaField(key, f, currentValues[key]))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Required != out[j].Required {
			return out[i].Required
		}
		iHasOpt := len(out[i].AllowedValues) > 0
		jHasOpt := len(out[j].AllowedValues) > 0
		if iHasOpt != jHasOpt {
			return iHasOpt
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func fieldNameMatchesText(name, lowerCorpus string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" || lowerCorpus == "" {
		return false
	}
	if len([]rune(n)) <= 2 {
		return strings.Contains(lowerCorpus, n)
	}
	// Multi-word or CJK names: direct substring match
	if strings.ContainsAny(n, " _-") || hasCJK(n) {
		return strings.Contains(lowerCorpus, n)
	}
	// Single ASCII word: match on word or CJK/punctuation boundaries so "task" matches "Task字段不能为空" and "Field 'Task' is required"
	pattern := `(?:^|[^a-z0-9])` + regexp.QuoteMeta(n) + `(?:$|[^a-z0-9])`
	ok, _ := regexp.MatchString(pattern, lowerCorpus)
	return ok
}

func hasCJK(s string) bool {
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

// MatchMissingEditFields identifies which editable fields likely caused a TransitionValidationError.
func MatchMissingEditFields(verr *TransitionValidationError, editFields []types.JiraTransitionField) []types.JiraTransitionField {
	if len(editFields) == 0 {
		return nil
	}
	var parts []string
	if verr != nil {
		parts = append(parts, verr.ErrorMessages...)
		for k, v := range verr.ErrorFields {
			parts = append(parts, k, v)
		}
		if verr.Message != "" {
			parts = append(parts, verr.Message)
		}
	}
	lowerCorpus := strings.ToLower(strings.Join(parts, " | "))

	matched := make([]types.JiraTransitionField, 0)
	seen := make(map[string]struct{})
	addMatch := func(f types.JiraTransitionField) {
		if _, ok := seen[f.Key]; ok {
			return
		}
		seen[f.Key] = struct{}{}
		f.Required = true
		matched = append(matched, f)
	}

	// Pass 1: exact field key in ErrorFields
	if verr != nil && len(verr.ErrorFields) > 0 {
		for _, f := range editFields {
			if _, ok := verr.ErrorFields[f.Key]; ok {
				addMatch(f)
			}
		}
	}

	// Pass 2: field display name mentioned in validation messages (exact / bilingual synonyms)
	for _, f := range editFields {
		if fieldNameMatchesText(f.Name, lowerCorpus) {
			addMatch(f)
		}
	}

	// Pass 2b: English <-> Chinese common Jira field synonyms (e.g. "task" -> "任务类型")
	if len(matched) == 0 {
		if fieldNameMatchesText("task", lowerCorpus) {
			for _, f := range editFields {
				ln := strings.ToLower(strings.TrimSpace(f.Name))
				if ln == "任务类型" || ln == "task" || ln == "task type" {
					addMatch(f)
				}
			}
		}
		if fieldNameMatchesText("resolution", lowerCorpus) {
			for _, f := range editFields {
				ln := strings.ToLower(strings.TrimSpace(f.Name))
				if ln == "resolution" || ln == "解决方案" || ln == "解决结果" {
					addMatch(f)
				}
			}
		}
		// Broader synonym pass only if exact names didn't match
		if len(matched) == 0 && fieldNameMatchesText("task", lowerCorpus) {
			for _, f := range editFields {
				if f.SchemaType == "date" || f.SchemaType == "datetime" {
					continue
				}
				ln := strings.ToLower(strings.TrimSpace(f.Name))
				if strings.Contains(ln, "任务类型") || strings.Contains(ln, "task type") {
					addMatch(f)
				}
			}
		}
	}

	if len(matched) > 0 {
		return matched
	}

	// Fallback: empty fields that have selectable options or are resolution (max 6)
	fallback := make([]types.JiraTransitionField, 0, 6)
	for _, f := range editFields {
		if f.SchemaType == "date" || f.SchemaType == "datetime" {
			continue
		}
		if !isEmptyFieldValue(f.CurrentValue) {
			continue
		}
		if f.Key == "resolution" || len(f.AllowedValues) > 0 {
			fallback = append(fallback, f)
			if len(fallback) >= 6 {
				break
			}
		}
	}
	if len(fallback) > 0 {
		return fallback
	}
	if len(editFields) > 6 {
		return editFields[:6]
	}
	return editFields
}

// MatchMissingEditFieldsForIssue refines missing-field detection using bilingual synonyms
// and the user's recent Done issues in the same project so only actually-used fields appear.
func (c *Client) MatchMissingEditFieldsForIssue(
	creds Creds,
	issueKeyOrID string,
	verr *TransitionValidationError,
	editFields []types.JiraTransitionField,
) []types.JiraTransitionField {
	if len(editFields) == 0 {
		return nil
	}

	var parts []string
	if verr != nil {
		parts = append(parts, verr.ErrorMessages...)
		for k, v := range verr.ErrorFields {
			parts = append(parts, k, v)
		}
		if verr.Message != "" {
			parts = append(parts, verr.Message)
		}
	}
	lowerCorpus := strings.ToLower(strings.Join(parts, " | "))

	// Pass 1: exact field key match in ErrorFields
	exactKeyMatches := make([]types.JiraTransitionField, 0)
	if verr != nil && len(verr.ErrorFields) > 0 {
		for _, f := range editFields {
			if _, ok := verr.ErrorFields[f.Key]; ok {
				f.Required = true
				exactKeyMatches = append(exactKeyMatches, f)
			}
		}
	}
	if len(exactKeyMatches) == 1 {
		return exactKeyMatches
	}

	// Pass 2: direct name match + bilingual synonym match
	nameMatches := make([]types.JiraTransitionField, 0)
	seen := make(map[string]struct{})
	addName := func(f types.JiraTransitionField) {
		if _, ok := seen[f.Key]; ok {
			return
		}
		seen[f.Key] = struct{}{}
		f.Required = true
		nameMatches = append(nameMatches, f)
	}
	for _, f := range exactKeyMatches {
		addName(f)
	}
	for _, f := range editFields {
		if fieldNameMatchesText(f.Name, lowerCorpus) {
			addName(f)
		}
	}
	if len(nameMatches) == 0 {
		if fieldNameMatchesText("task", lowerCorpus) {
			for _, f := range editFields {
				ln := strings.ToLower(strings.TrimSpace(f.Name))
				if ln == "任务类型" || ln == "task" || ln == "task type" {
					addName(f)
				}
			}
		}
		if fieldNameMatchesText("resolution", lowerCorpus) {
			for _, f := range editFields {
				ln := strings.ToLower(strings.TrimSpace(f.Name))
				if ln == "resolution" || ln == "解决方案" || ln == "解决结果" {
					addName(f)
				}
			}
		}
		if len(nameMatches) == 0 && fieldNameMatchesText("task", lowerCorpus) {
			for _, f := range editFields {
				if f.SchemaType == "date" || f.SchemaType == "datetime" {
					continue
				}
				ln := strings.ToLower(strings.TrimSpace(f.Name))
				if strings.Contains(ln, "任务类型") || strings.Contains(ln, "task type") {
					addName(f)
				}
			}
		}
	}
	if len(nameMatches) == 1 {
		return nameMatches
	}

	// Pass 3: query up to 5 recent Done issues in the same project to rank/filter by real usage
	pool := editFields
	if len(nameMatches) > 1 {
		pool = nameMatches
	}
	projectKey := extractProjectKeyFromKey(strings.ToUpper(strings.TrimSpace(issueKeyOrID)))
	if projectKey != "" {
		fieldKeys := make([]string, 0, len(pool))
		for _, f := range pool {
			if f.SchemaType == "date" || f.SchemaType == "datetime" {
				continue
			}
			fieldKeys = append(fieldKeys, f.Key)
		}
		if len(fieldKeys) > 0 {
			jql := fmt.Sprintf(`project = "%s" AND assignee = currentUser() AND statusCategory = Done ORDER BY updated DESC`, escapeJQL(projectKey))
			if doneRaw, _, qErr := c.queryJiraIssues(creds, jql, strings.Join(fieldKeys, ","), 5, ""); qErr == nil && len(doneRaw) > 0 {
				freq := make(map[string]int)
				for _, issue := range doneRaw {
					for _, k := range fieldKeys {
						rawVal, ok := issue.Fields[k]
						if !ok {
							continue
						}
						var decoded any
						if json.Unmarshal(rawVal, &decoded) == nil && !isEmptyFieldValue(decoded) {
							freq[k]++
						}
					}
				}
				if len(nameMatches) > 1 {
					narrowed := make([]types.JiraTransitionField, 0, len(nameMatches))
					for _, f := range nameMatches {
						if freq[f.Key] > 0 {
							narrowed = append(narrowed, f)
						}
					}
					if len(narrowed) > 0 {
						sort.SliceStable(narrowed, func(i, j int) bool {
							return freq[narrowed[i].Key] > freq[narrowed[j].Key]
						})
						return narrowed
					}
				} else {
					candidates := make([]types.JiraTransitionField, 0)
					for _, f := range editFields {
						if f.SchemaType == "date" || f.SchemaType == "datetime" {
							continue
						}
						if !isEmptyFieldValue(f.CurrentValue) {
							continue
						}
						if f.Key == "resolution" || len(f.AllowedValues) > 0 {
							candidates = append(candidates, f)
						}
					}
					totalDone := len(doneRaw)
					strict := make([]types.JiraTransitionField, 0, len(candidates))
					for _, f := range candidates {
						if freq[f.Key] == totalDone {
							f.Required = true
							strict = append(strict, f)
						}
					}
					if len(strict) == 0 {
						for _, f := range candidates {
							if freq[f.Key]*2 > totalDone {
								f.Required = true
								strict = append(strict, f)
							}
						}
					}
					if len(strict) > 0 {
						sort.SliceStable(strict, func(i, j int) bool {
							return freq[strict[i].Key] > freq[strict[j].Key]
						})
						if len(strict) > 3 {
							strict = strict[:3]
						}
						return strict
					}
				}
			}
		}
	}

	if len(nameMatches) > 0 {
		return nameMatches
	}
	return MatchMissingEditFields(verr, editFields)
}

// FindMissingDoneFields returns currently-empty exact task-type fields ("任务类型", "Task", "Task Type")
// that should be filled when transitioning an issue to Done.
func (c *Client) FindMissingDoneFields(creds Creds, issueKey string) []types.JiraTransitionField {
	editFields, err := c.GetIssueEditFields(creds, issueKey)
	if err != nil || len(editFields) == 0 {
		return nil
	}
	taskTypeMissing := make([]types.JiraTransitionField, 0, 1)
	for _, f := range editFields {
		if f.SchemaType == "date" || f.SchemaType == "datetime" {
			continue
		}
		if !isEmptyFieldValue(f.CurrentValue) {
			continue
		}
		if isTaskTypeFieldName(f.Name) {
			f.Required = true
			taskTypeMissing = append(taskTypeMissing, f)
		}
	}
	if len(taskTypeMissing) > 0 {
		return taskTypeMissing
	}
	return nil
}

func toFloatHours(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// NormalizeTimetrackingField converts numeric hours, numeric/duration strings, or map payloads
// into a valid Jira timetracking field payload using exact "Xh Ym" / "Xh" / "Ym" notation.
func NormalizeTimetrackingField(val any) (any, bool) {
	if val == nil {
		return map[string]string{"originalEstimate": ""}, true
	}
	if h, ok := toFloatHours(val); ok {
		if h <= 0 {
			return map[string]string{"originalEstimate": ""}, true
		}
		return map[string]string{"originalEstimate": FormatHoursToJiraDuration(h)}, true
	}
	switch x := val.(type) {
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return map[string]string{"originalEstimate": ""}, true
		}
		if h, err := strconv.ParseFloat(s, 64); err == nil {
			if h <= 0 {
				return map[string]string{"originalEstimate": ""}, true
			}
			return map[string]string{"originalEstimate": FormatHoursToJiraDuration(h)}, true
		}
		return map[string]string{"originalEstimate": s}, true
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = v
		}
		if oe, exists := x["originalEstimate"]; exists {
			if oe == nil {
				out["originalEstimate"] = ""
			} else if h, ok := toFloatHours(oe); ok {
				if h <= 0 {
					out["originalEstimate"] = ""
				} else {
					out["originalEstimate"] = FormatHoursToJiraDuration(h)
				}
			} else if s, ok := oe.(string); ok {
				trimmed := strings.TrimSpace(s)
				if trimmed == "" {
					out["originalEstimate"] = ""
				} else if h, err := strconv.ParseFloat(trimmed, 64); err == nil {
					if h <= 0 {
						out["originalEstimate"] = ""
					} else {
						out["originalEstimate"] = FormatHoursToJiraDuration(h)
					}
				} else {
					out["originalEstimate"] = trimmed
				}
			}
		}
		return out, true
	case map[string]string:
		out := make(map[string]string, len(x))
		for k, v := range x {
			out[k] = v
		}
		if s, exists := out["originalEstimate"]; exists {
			trimmed := strings.TrimSpace(s)
			if trimmed == "" {
				out["originalEstimate"] = ""
			} else if h, err := strconv.ParseFloat(trimmed, 64); err == nil {
				if h <= 0 {
					out["originalEstimate"] = ""
				} else {
					out["originalEstimate"] = FormatHoursToJiraDuration(h)
				}
			} else {
				out["originalEstimate"] = trimmed
			}
		}
		return out, true
	}
	return val, false
}

var jiraDurationTokenRe = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*([wdhm])`)

func parseJiraDurationToSeconds(s string) int {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return 0
	}
	matches := jiraDurationTokenRe.FindAllStringSubmatch(trimmed, -1)
	if len(matches) > 0 {
		var total float64
		for _, m := range matches {
			val, err := strconv.ParseFloat(m[1], 64)
			if err != nil || val <= 0 {
				continue
			}
			switch strings.ToLower(m[2]) {
			case "w":
				total += val * 144000
			case "d":
				total += val * 28800
			case "h":
				total += val * 3600
			case "m":
				total += val * 60
			}
		}
		return int(math.Round(total))
	}
	if h, err := strconv.ParseFloat(trimmed, 64); err == nil && h > 0 {
		return int(math.Round(h * 3600))
	}
	return 0
}

func isRemainingEstimateError(body []byte) bool {
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "timetracking_remainingestimate") ||
		strings.Contains(lower, "remainingestimate") ||
		strings.Contains(lower, "剩余估计")
}

func extractOriginalEstimateFromField(val any) string {
	switch x := val.(type) {
	case map[string]string:
		return strings.TrimSpace(x["originalEstimate"])
	case map[string]any:
		if oe, ok := x["originalEstimate"].(string); ok {
			return strings.TrimSpace(oe)
		}
	}
	return ""
}

func extractRemainingEstimateFromField(val any) string {
	switch x := val.(type) {
	case map[string]string:
		return strings.TrimSpace(x["remainingEstimate"])
	case map[string]any:
		if re, ok := x["remainingEstimate"].(string); ok {
			return strings.TrimSpace(re)
		}
	}
	return ""
}

func appendUniqueString(list []string, val string) []string {
	val = strings.TrimSpace(val)
	if val == "" {
		return list
	}
	for _, existing := range list {
		if existing == val {
			return list
		}
	}
	return append(list, val)
}

func buildTimetrackingPutPayload(otherFields map[string]any, useUpdate bool, ttObj map[string]string) map[string]any {
	if useUpdate {
		body := map[string]any{
			"update": map[string]any{
				"timetracking": []map[string]any{
					{"edit": ttObj},
				},
			},
		}
		if len(otherFields) > 0 {
			body["fields"] = otherFields
		}
		return body
	}
	merged := make(map[string]any, len(otherFields)+1)
	for k, v := range otherFields {
		merged[k] = v
	}
	merged["timetracking"] = ttObj
	return map[string]any{"fields": merged}
}

type issueTimetrackingSnapshot struct {
	RemainingEstimate        string `json:"remainingEstimate"`
	RemainingEstimateSeconds int    `json:"remainingEstimateSeconds"`
	TimeSpentSeconds         int    `json:"timeSpentSeconds"`
}

func (c *Client) fetchIssueTimetracking(baseURL, auth, ref string) issueTimetrackingSnapshot {
	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref) + "?fields=timetracking"
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return issueTimetrackingSnapshot{}
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil || status != http.StatusOK {
		return issueTimetrackingSnapshot{}
	}
	var resp struct {
		Fields struct {
			Timetracking issueTimetrackingSnapshot `json:"timetracking"`
		} `json:"fields"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return issueTimetrackingSnapshot{}
	}
	return resp.Fields.Timetracking
}

// UpdateIssueFields updates arbitrary fields on an issue via PUT /rest/api/3/issue/{key}.
func (c *Client) UpdateIssueFields(creds Creds, issueKeyOrID string, fields map[string]any) (types.JiraIssue, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return types.JiraIssue{}, err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return types.JiraIssue{}, err
	}
	if len(fields) == 0 {
		return c.fetchSingleIssue(creds, ref)
	}
	doPutBody := func(payloadMap map[string]any, englishLocale bool) (int, []byte, error) {
		payload, err := json.Marshal(payloadMap)
		if err != nil {
			return 0, nil, err
		}
		endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref)
		req, err := http.NewRequest(http.MethodPut, endpoint, bytes.NewReader(payload))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Authorization", auth)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/json")
		if englishLocale {
			req.Header.Set("Accept-Language", "en-US")
		}
		return c.doJSON(req)
	}

	rawTT, hasTT := fields["timetracking"]
	if !hasTT || rawTT == nil {
		status, body, err := doPutBody(map[string]any{"fields": fields}, false)
		if err != nil {
			return types.JiraIssue{}, err
		}
		if status != http.StatusNoContent && status != http.StatusOK {
			return types.JiraIssue{}, parseJiraError(status, body, "更新任务字段失败")
		}
		return c.fetchSingleIssue(creds, ref)
	}

	otherFields := make(map[string]any, len(fields)-1)
	for k, v := range fields {
		if k != "timetracking" {
			otherFields[k] = v
		}
	}
	reqOE := extractOriginalEstimateFromField(rawTT)
	reqRE := extractRemainingEstimateFromField(rawTT)

	// Attempt 1 (Primary): Jira Cloud official partial update.timetracking edit
	primaryTT := map[string]string{"originalEstimate": reqOE}
	if reqRE != "" {
		primaryTT["remainingEstimate"] = reqRE
	}
	status, body, err := doPutBody(buildTimetrackingPutPayload(otherFields, true, primaryTT), false)
	if err != nil {
		return types.JiraIssue{}, err
	}

	// Fallback ladder if Jira rejects remainingEstimate (e.g. timetracking_remainingestimate 400)
	if status == http.StatusBadRequest && isRemainingEstimateError(body) {
		existing := c.fetchIssueTimetracking(baseURL, auth, ref)
		remPos := ""
		if existing.RemainingEstimateSeconds >= 60 {
			remPos = FormatHoursToJiraDuration(float64(existing.RemainingEstimateSeconds) / 3600.0)
		} else if reqOE != "" {
			if remSec := parseJiraDurationToSeconds(reqOE) - existing.TimeSpentSeconds; remSec >= 60 {
				remPos = FormatHoursToJiraDuration(float64(remSec) / 3600.0)
			}
		}

		oeUpdate := reqOE
		if oeUpdate == "" {
			oeUpdate = "0h"
		}
		oeFields := reqOE
		if oeFields == "" {
			oeFields = "0m"
		}

		type retryAttempt struct {
			useUpdate bool
			oe        string
			rem       string
		}
		attempts := make([]retryAttempt, 0, 8)
		var updateRems []string
		updateRems = appendUniqueString(updateRems, remPos)
		updateRems = appendUniqueString(updateRems, "0h")
		updateRems = appendUniqueString(updateRems, "0m")
		updateRems = appendUniqueString(updateRems, "0")
		for _, rem := range updateRems {
			attempts = append(attempts, retryAttempt{useUpdate: true, oe: oeUpdate, rem: rem})
		}

		var fieldRems []string
		fieldRems = appendUniqueString(fieldRems, remPos)
		fieldRems = appendUniqueString(fieldRems, "0h")
		fieldRems = appendUniqueString(fieldRems, "0m")
		for _, rem := range fieldRems {
			attempts = append(attempts, retryAttempt{useUpdate: false, oe: oeFields, rem: rem})
		}

		if reqOE != "" {
			alreadyTriedReqOE := false
			for _, a := range attempts {
				if a.useUpdate && a.oe == reqOE && a.rem == reqOE {
					alreadyTriedReqOE = true
					break
				}
			}
			if !alreadyTriedReqOE {
				attempts = append(attempts, retryAttempt{useUpdate: true, oe: reqOE, rem: reqOE})
			}
		}

		for _, a := range attempts {
			tt := map[string]string{
				"originalEstimate":  a.oe,
				"remainingEstimate": a.rem,
			}
			status, body, err = doPutBody(buildTimetrackingPutPayload(otherFields, a.useUpdate, tt), true)
			if err != nil {
				return types.JiraIssue{}, err
			}
			if status == http.StatusNoContent || status == http.StatusOK {
				break
			}
			if status != http.StatusBadRequest || !isRemainingEstimateError(body) {
				break
			}
		}
	}

	if status != http.StatusNoContent && status != http.StatusOK {
		return types.JiraIssue{}, parseJiraError(status, body, "更新任务字段失败")
	}
	return c.fetchSingleIssue(creds, ref)
}

// GetIssueDetail fetches issue metadata, plain description text, and editable fields.
func (c *Client) GetIssueDetail(creds Creds, issueKeyOrID string) (types.JiraIssueDetail, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return types.JiraIssueDetail{}, err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return types.JiraIssueDetail{}, err
	}
	sprintFieldID := c.resolveSprintFieldID(creds)
	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(ref)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return types.JiraIssueDetail{}, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return types.JiraIssueDetail{}, err
	}
	if status != http.StatusOK {
		return types.JiraIssueDetail{}, parseJiraError(status, body, "获取任务详情失败")
	}
	var raw jiraIssueRaw
	if err := json.Unmarshal(body, &raw); err != nil {
		return types.JiraIssueDetail{}, errors.New("Jira 返回了无效的任务详情")
	}
	iss, _, descRaw := parseJiraIssueRaw(raw, sprintFieldID)
	descText := ""
	if len(descRaw) > 0 {
		extracted, _ := ExtractADFText(descRaw)
		descText = strings.TrimSpace(extracted)
	}
	editFields, _ := c.GetIssueEditFields(creds, ref)
	return types.JiraIssueDetail{
		JiraIssue:   iss,
		Description: descText,
		EditFields:  editFields,
	}, nil
}

// GetCreateProjects returns projects sorted with the user's recently used projects first.
func (c *Client) GetCreateProjects(creds Creds) ([]types.JiraProject, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return nil, err
	}

	var projects []types.JiraProject
	endpoint := baseURL + "/rest/api/3/project/search?maxResults=50&orderBy=name"
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err == nil && status == http.StatusOK {
		var parsed struct {
			Values []types.JiraProject `json:"values"`
		}
		if json.Unmarshal(body, &parsed) == nil {
			projects = parsed.Values
		}
	}
	if len(projects) == 0 {
		fallbackReq, _ := http.NewRequest(http.MethodGet, baseURL+"/rest/api/3/project", nil)
		fallbackReq.Header.Set("Authorization", auth)
		fallbackReq.Header.Set("Accept", "application/json")
		fs, fb, fErr := c.doJSON(fallbackReq)
		if fErr != nil {
			return nil, fErr
		}
		if fs != http.StatusOK {
			return nil, parseJiraError(fs, fb, "获取 Jira 项目列表失败")
		}
		if err := json.Unmarshal(fb, &projects); err != nil {
			return nil, errors.New("Jira 返回了无效的项目列表")
		}
	}

	// Boost projects appearing in the user's recent assigned issues
	recentFreq := make(map[string]int)
	if recentRaw, _, qErr := c.queryJiraIssues(creds, "assignee = currentUser() ORDER BY updated DESC", "project", 30, ""); qErr == nil {
		for _, r := range recentRaw {
			if pk := extractProjectKeyFromKey(r.Key); pk != "" {
				recentFreq[pk]++
			}
		}
	}
	sort.SliceStable(projects, func(i, j int) bool {
		fi := recentFreq[strings.ToUpper(projects[i].Key)]
		fj := recentFreq[strings.ToUpper(projects[j].Key)]
		if fi != fj {
			return fi > fj
		}
		return strings.ToLower(projects[i].Name) < strings.ToLower(projects[j].Name)
	})
	return projects, nil
}

func extractProjectKeyFromKey(issueKey string) string {
	idx := strings.IndexByte(issueKey, '-')
	if idx <= 0 {
		return ""
	}
	return strings.ToUpper(issueKey[:idx])
}

// GetCreateMeta fetches project list, issue types, and required custom fields for creating a Jira issue.
func (c *Client) GetCreateMeta(creds Creds, projectKey, issueTypeID string) (types.JiraCreateMeta, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return types.JiraCreateMeta{}, err
	}
	projects, err := c.GetCreateProjects(creds)
	if err != nil {
		return types.JiraCreateMeta{}, err
	}
	selectedProj := strings.TrimSpace(strings.ToUpper(projectKey))
	if selectedProj == "" && len(projects) > 0 {
		selectedProj = projects[0].Key
	}
	sprintFieldID := c.resolveSprintFieldID(creds)

	meta := types.JiraCreateMeta{
		ProjectKey:     selectedProj,
		Projects:       projects,
		IssueTypes:     []types.JiraIssueType{},
		RequiredFields: []types.JiraTransitionField{},
		SprintFieldID:  sprintFieldID,
		SupportsEpic:   true,
		SupportsSprint: sprintFieldID != "",
	}
	if selectedProj == "" {
		return meta, nil
	}

	typesEndpoint := baseURL + "/rest/api/3/issue/createmeta/" + url.PathEscape(selectedProj) + "/issuetypes?maxResults=50"
	tReq, err := http.NewRequest(http.MethodGet, typesEndpoint, nil)
	if err != nil {
		return meta, err
	}
	tReq.Header.Set("Authorization", auth)
	tReq.Header.Set("Accept", "application/json")
	tStatus, tBody, err := c.doJSON(tReq)
	if err != nil {
		return meta, err
	}
	if tStatus != http.StatusOK {
		return meta, parseJiraError(tStatus, tBody, "获取项目任务类型失败")
	}

	var typesResp struct {
		IssueTypes []types.JiraIssueType `json:"issueTypes"`
		Values     []types.JiraIssueType `json:"values"`
	}
	if err := json.Unmarshal(tBody, &typesResp); err != nil {
		return meta, errors.New("Jira 返回了无效的任务类型响应")
	}
	allTypes := typesResp.IssueTypes
	if len(allTypes) == 0 {
		allTypes = typesResp.Values
	}
	filtered := make([]types.JiraIssueType, 0, len(allTypes))
	for _, it := range allTypes {
		if it.Subtask || isEpicIssueType(it.Name, it.HierarchyLevel) {
			continue
		}
		filtered = append(filtered, it)
	}
	if len(filtered) == 0 {
		filtered = allTypes
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		rank := func(name string) int {
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "task", "任务":
				return 0
			case "story", "故事":
				return 1
			case "bug", "缺陷":
				return 2
			default:
				return 3
			}
		}
		return rank(filtered[i].Name) < rank(filtered[j].Name)
	})
	meta.IssueTypes = filtered

	selectedType := strings.TrimSpace(issueTypeID)
	typeValid := false
	for _, it := range filtered {
		if it.ID == selectedType {
			typeValid = true
			break
		}
	}
	if !typeValid && len(filtered) > 0 {
		selectedType = filtered[0].ID
	}
	meta.IssueTypeID = selectedType
	if selectedType == "" {
		return meta, nil
	}

	fieldsEndpoint := baseURL + "/rest/api/3/issue/createmeta/" + url.PathEscape(selectedProj) + "/issuetypes/" + url.PathEscape(selectedType) + "?maxResults=100"
	fReq, err := http.NewRequest(http.MethodGet, fieldsEndpoint, nil)
	if err != nil {
		return meta, err
	}
	fReq.Header.Set("Authorization", auth)
	fReq.Header.Set("Accept", "application/json")
	fStatus, fBody, err := c.doJSON(fReq)
	if err != nil {
		return meta, err
	}
	if fStatus != http.StatusOK {
		return meta, nil // non-fatal: still allow creating with core fields
	}

	var fResp struct {
		Fields []jiraMetaFieldRaw `json:"fields"`
		Values []jiraMetaFieldRaw `json:"values"`
	}
	if json.Unmarshal(fBody, &fResp) != nil {
		return meta, nil
	}
	rawFields := fResp.Fields
	if len(rawFields) == 0 {
		rawFields = fResp.Values
	}
	for _, rf := range rawFields {
		key := strings.TrimSpace(rf.FieldID)
		if key == "" {
			key = strings.TrimSpace(rf.Key)
		}
		isTaskType := isTaskTypeFieldName(rf.Name)
		if key == "" || (!rf.Required && !isTaskType) || isIgnoredCreateRequiredField(key, sprintFieldID) {
			continue
		}
		f := convertMetaField(key, rf, nil)
		if isTaskType {
			f.Required = true
		}
		meta.RequiredFields = append(meta.RequiredFields, f)
	}
	sort.Slice(meta.RequiredFields, func(i, j int) bool {
		it := isTaskTypeFieldName(meta.RequiredFields[i].Name)
		jt := isTaskTypeFieldName(meta.RequiredFields[j].Name)
		if it != jt {
			return it
		}
		return strings.ToLower(meta.RequiredFields[i].Name) < strings.ToLower(meta.RequiredFields[j].Name)
	})
	return meta, nil
}

func extractSprintsList(raw json.RawMessage) []sprintRaw {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	var arr []sprintRaw
	if json.Unmarshal(trimmed, &arr) == nil {
		return arr
	}
	var single sprintRaw
	if json.Unmarshal(trimmed, &single) == nil && single.Name != "" {
		return []sprintRaw{single}
	}
	return nil
}

var sprintNumberTailRe = regexp.MustCompile(`[\s\-_#]*(\d+[\d./-]*|[vV]\d+|Q[1-4]|20\d{2}[\d./-]*)\s*$`)

func normalizeSprintPrefix(name string) string {
	s := strings.TrimSpace(strings.ToLower(name))
	for {
		next := strings.TrimSpace(sprintNumberTailRe.ReplaceAllString(s, ""))
		if next == s || next == "" {
			break
		}
		s = next
	}
	return s
}

func sprintSimilarity(candidate string, recentNames []string) float64 {
	if len(recentNames) == 0 {
		return 0
	}
	cLower := strings.ToLower(strings.TrimSpace(candidate))
	cPrefix := normalizeSprintPrefix(cLower)
	cTokens := tokenSet(cLower)
	best := 0.0
	for _, rec := range recentNames {
		rLower := strings.ToLower(strings.TrimSpace(rec))
		if cLower == rLower {
			return 1.0
		}
		rPrefix := normalizeSprintPrefix(rLower)
		if cPrefix != "" && rPrefix != "" && cPrefix == rPrefix {
			if 0.92 > best {
				best = 0.92
			}
			continue
		}
		if cPrefix != "" && rPrefix != "" && (strings.HasPrefix(cPrefix, rPrefix) || strings.HasPrefix(rPrefix, cPrefix)) {
			if 0.78 > best {
				best = 0.78
			}
		}
		rTokens := tokenSet(rLower)
		if len(cTokens) > 0 && len(rTokens) > 0 {
			inter := 0
			for tok := range cTokens {
				if _, ok := rTokens[tok]; ok {
					inter++
				}
			}
			union := len(cTokens) + len(rTokens) - inter
			if union > 0 {
				jac := float64(inter) / float64(union)
				if jac > best {
					best = jac
				}
			}
		}
	}
	return best
}

func tokenSet(s string) map[string]struct{} {
	re := regexp.MustCompile(`[a-z0-9\x{4e00}-\x{9fff}]+`)
	parts := re.FindAllString(s, -1)
	out := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		if len(p) > 0 {
			out[p] = struct{}{}
		}
	}
	return out
}

func (c *Client) fetchBoardSprints(baseURL, auth string, boardID int64) []sprintRaw {
	endpoint := fmt.Sprintf("%s/rest/agile/1.0/board/%d/sprint?state=active,future&maxResults=50", baseURL, boardID)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil || status != http.StatusOK {
		return nil
	}
	var parsed struct {
		Values []struct {
			ID            int64  `json:"id"`
			Name          string `json:"name"`
			State         string `json:"state"`
			OriginBoardID int64  `json:"originBoardId"`
		} `json:"values"`
	}
	if json.Unmarshal(body, &parsed) != nil {
		return nil
	}
	out := make([]sprintRaw, 0, len(parsed.Values))
	for _, v := range parsed.Values {
		bid := v.OriginBoardID
		if bid == 0 {
			bid = boardID
		}
		out = append(out, sprintRaw{ID: v.ID, Name: strings.TrimSpace(v.Name), State: strings.ToLower(strings.TrimSpace(v.State)), BoardID: bid})
	}
	return out
}

// GetRecommendedSprints returns active & future sprints prioritized by similarity to the user's recent work.
func (c *Client) GetRecommendedSprints(creds Creds, projectKey, query string) ([]types.JiraSprintOption, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return nil, err
	}
	sprintFieldID := c.resolveSprintFieldID(creds)

	boardFreq := make(map[int64]int)
	var recentSprintNames []string
	seenRecName := make(map[string]struct{})
	if sprintFieldID != "" {
		if recentRaw, _, qErr := c.queryJiraIssues(creds, "assignee = currentUser() ORDER BY updated DESC", sprintFieldID+",project", 40, ""); qErr == nil {
			for _, r := range recentRaw {
				raw, ok := r.Fields[sprintFieldID]
				if !ok {
					continue
				}
				for _, sp := range extractSprintsList(raw) {
					if sp.BoardID > 0 {
						boardFreq[sp.BoardID]++
					}
					if sp.Name != "" {
						ln := strings.ToLower(sp.Name)
						if _, exists := seenRecName[ln]; !exists {
							seenRecName[ln] = struct{}{}
							recentSprintNames = append(recentSprintNames, sp.Name)
						}
					}
				}
			}
		}
	}

	type boardCount struct {
		id    int64
		count int
	}
	userBoards := make([]boardCount, 0, len(boardFreq))
	for id, cnt := range boardFreq {
		userBoards = append(userBoards, boardCount{id: id, count: cnt})
	}
	sort.Slice(userBoards, func(i, j int) bool {
		if userBoards[i].count != userBoards[j].count {
			return userBoards[i].count > userBoards[j].count
		}
		return userBoards[i].id < userBoards[j].id
	})
	if len(userBoards) > 3 {
		userBoards = userBoards[:3]
	}

	userBoardSet := make(map[int64]bool, len(userBoards))
	queriedBoards := make(map[int64]bool)
	sprintMap := make(map[int64]sprintRaw)

	addSprints := func(list []sprintRaw) {
		for _, sp := range list {
			if sp.ID <= 0 || sp.Name == "" {
				continue
			}
			if _, exists := sprintMap[sp.ID]; !exists {
				sprintMap[sp.ID] = sp
			}
		}
	}

	for _, ub := range userBoards {
		userBoardSet[ub.id] = true
		queriedBoards[ub.id] = true
		addSprints(c.fetchBoardSprints(baseURL, auth, ub.id))
	}

	pk := strings.TrimSpace(strings.ToUpper(projectKey))
	if pk != "" {
		bEndpoint := baseURL + "/rest/agile/1.0/board?projectKeyOrId=" + url.QueryEscape(pk) + "&type=scrum&maxResults=8"
		bReq, _ := http.NewRequest(http.MethodGet, bEndpoint, nil)
		bReq.Header.Set("Authorization", auth)
		bReq.Header.Set("Accept", "application/json")
		if bs, bb, bErr := c.doJSON(bReq); bErr == nil && bs == http.StatusOK {
			var bResp struct {
				Values []struct {
					ID int64 `json:"id"`
				} `json:"values"`
			}
			if json.Unmarshal(bb, &bResp) == nil {
				pulled := 0
				for _, b := range bResp.Values {
					if queriedBoards[b.ID] || pulled >= 4 {
						continue
					}
					queriedBoards[b.ID] = true
					addSprints(c.fetchBoardSprints(baseURL, auth, b.ID))
					pulled++
				}
			}
		}
	}

	type scoredSprint struct {
		opt types.JiraSprintOption
		sim float64
	}
	qLower := strings.ToLower(strings.TrimSpace(query))
	scored := make([]scoredSprint, 0, len(sprintMap))
	for _, sp := range sprintMap {
		if qLower != "" && !strings.Contains(strings.ToLower(sp.Name), qLower) {
			continue
		}
		sim := sprintSimilarity(sp.Name, recentSprintNames)
		onUserBoard := userBoardSet[sp.BoardID]
		recommended := onUserBoard || sim >= 0.5
		reason := ""
		if recommended {
			switch {
			case sp.State == "active" && onUserBoard:
				reason = "当前进行中"
			case sp.State == "future" && sim >= 0.75:
				reason = "下一期"
			case onUserBoard:
				reason = "常用看板"
			case sim >= 0.5:
				reason = "相似迭代"
			}
		}
		scored = append(scored, scoredSprint{
			opt: types.JiraSprintOption{
				ID:          sp.ID,
				Name:        sp.Name,
				State:       sp.State,
				BoardID:     sp.BoardID,
				Recommended: recommended,
				MatchReason: reason,
			},
			sim: sim,
		})
	}

	sort.Slice(scored, func(i, j int) bool {
		a, b := scored[i], scored[j]
		rank := func(s scoredSprint) int {
			if s.opt.Recommended && s.opt.State == "active" {
				return 0
			}
			if s.opt.Recommended && s.opt.State == "future" {
				return 1
			}
			if s.opt.State == "active" {
				return 2
			}
			return 3
		}
		ra, rb := rank(a), rank(b)
		if ra != rb {
			return ra < rb
		}
		if a.sim != b.sim {
			return a.sim > b.sim
		}
		return a.opt.ID < b.opt.ID
	})

	if len(scored) > 30 {
		scored = scored[:30]
	}
	out := make([]types.JiraSprintOption, 0, len(scored))
	for _, s := range scored {
		out = append(out, s.opt)
	}
	return out, nil
}

func (c *Client) assignIssueToSprint(baseURL, auth, issueKey string, sprintID int64) error {
	payload, _ := json.Marshal(map[string]any{"issues": []string{issueKey}})
	endpoint := fmt.Sprintf("%s/rest/agile/1.0/sprint/%d/issue", baseURL, sprintID)
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return parseJiraError(status, body, "关联 Sprint 失败")
	}
	return nil
}

func (c *Client) putIssueFieldRaw(baseURL, auth, issueKey, fieldID string, value any) error {
	payload, err := json.Marshal(map[string]any{"fields": map[string]any{fieldID: value}})
	if err != nil {
		return err
	}
	endpoint := baseURL + "/rest/api/3/issue/" + url.PathEscape(issueKey)
	req, err := http.NewRequest(http.MethodPut, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusOK {
		return parseJiraError(status, body, "更新 Sprint 字段失败")
	}
	return nil
}

func (c *Client) moveIssueToBacklog(baseURL, auth, issueKey, sprintFieldID string) error {
	payload, _ := json.Marshal(map[string]any{"issues": []string{issueKey}})
	endpoint := baseURL + "/rest/agile/1.0/backlog/issue"
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	status, body, err := c.doJSON(req)
	if err != nil {
		return err
	}
	if status == http.StatusNoContent || status == http.StatusOK {
		return nil
	}
	if status >= 400 && status < 500 && sprintFieldID != "" {
		return c.putIssueFieldRaw(baseURL, auth, issueKey, sprintFieldID, nil)
	}
	return parseJiraError(status, body, "移回 Backlog 失败")
}

// AssignIssueSprint assigns an issue to a sprint (sprintID > 0) or moves it to backlog (sprintID <= 0),
// falling back to updating the sprint custom field directly if the Agile API rejects the request.
func (c *Client) AssignIssueSprint(creds Creds, issueKeyOrID string, sprintID int64) error {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return err
	}
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return err
	}
	sprintFieldID := c.resolveSprintFieldID(creds)
	if sprintID > 0 {
		if err := c.assignIssueToSprint(baseURL, auth, ref, sprintID); err != nil {
			if sprintFieldID != "" {
				if fbErr := c.putIssueFieldRaw(baseURL, auth, ref, sprintFieldID, sprintID); fbErr != nil {
					return fbErr
				}
			} else {
				return err
			}
		}
	} else {
		if err := c.moveIssueToBacklog(baseURL, auth, ref, sprintFieldID); err != nil {
			return err
		}
	}
	c.invalidateRecentCache()
	return nil
}

// UpdateIssuePlanningAndFields updates custom fields, parent Epic, original estimate, and/or sprint.
func (c *Client) UpdateIssuePlanningAndFields(creds Creds, issueKeyOrID string, input types.JiraUpdateIssueInput) (types.JiraIssue, error) {
	ref, err := validateIssueRef(issueKeyOrID)
	if err != nil {
		return types.JiraIssue{}, err
	}
	fields := make(map[string]any, len(input.Fields)+3)
	for k, v := range input.Fields {
		fields[k] = v
	}
	if input.Summary != nil {
		trimmed := strings.TrimSpace(*input.Summary)
		if trimmed == "" {
			return types.JiraIssue{}, errors.New("任务标题不能为空")
		}
		fields["summary"] = trimmed
	}
	if tt, exists := fields["timetracking"]; exists {
		if norm, ok := NormalizeTimetrackingField(tt); ok {
			fields["timetracking"] = norm
		}
	}
	if input.EpicKey != nil {
		ek := strings.ToUpper(strings.TrimSpace(*input.EpicKey))
		if ek == "" {
			fields["parent"] = nil
		} else {
			fields["parent"] = map[string]string{"key": ek}
		}
	}
	if input.OriginalEstimateHours != nil {
		if *input.OriginalEstimateHours <= 0 {
			fields["timetracking"] = map[string]string{"originalEstimate": ""}
		} else {
			fields["timetracking"] = map[string]string{"originalEstimate": FormatHoursToJiraDuration(*input.OriginalEstimateHours)}
		}
	}
	if len(fields) > 0 {
		if _, err := c.UpdateIssueFields(creds, ref, fields); err != nil {
			return types.JiraIssue{}, err
		}
	}
	if input.SprintID != nil {
		if err := c.AssignIssueSprint(creds, ref, *input.SprintID); err != nil {
			return types.JiraIssue{}, err
		}
	}
	c.invalidateRecentCache()
	return c.fetchSingleIssue(creds, ref)
}

// CreateIssue creates a Jira issue, falling back to agile sprint assignment if Sprint isn't on the create screen.
func (c *Client) CreateIssue(creds Creds, input types.JiraCreateIssueInput) (types.JiraIssue, error) {
	baseURL, auth, err := c.assertJiraCreds(creds)
	if err != nil {
		return types.JiraIssue{}, err
	}
	projectKey := strings.ToUpper(strings.TrimSpace(input.ProjectKey))
	if projectKey == "" {
		return types.JiraIssue{}, errors.New("请选择项目")
	}
	summary := strings.TrimSpace(input.Summary)
	if summary == "" {
		return types.JiraIssue{}, errors.New("请填写任务标题")
	}
	issueTypePayload := map[string]any{}
	if strings.TrimSpace(input.IssueTypeID) != "" {
		issueTypePayload["id"] = strings.TrimSpace(input.IssueTypeID)
	} else if strings.TrimSpace(input.IssueTypeName) != "" {
		issueTypePayload["name"] = strings.TrimSpace(input.IssueTypeName)
	} else {
		issueTypePayload["name"] = "Task"
	}

	fields := make(map[string]any)
	for k, v := range input.Fields {
		fields[k] = v
	}
	if tt, exists := fields["timetracking"]; exists {
		if norm, ok := NormalizeTimetrackingField(tt); ok {
			fields["timetracking"] = norm
		}
	}
	fields["project"] = map[string]string{"key": projectKey}
	fields["issuetype"] = issueTypePayload
	fields["summary"] = summary

	if len(input.DescriptionADF) > 0 && string(bytes.TrimSpace(input.DescriptionADF)) != "null" {
		var adfVal any
		if json.Unmarshal(input.DescriptionADF, &adfVal) == nil {
			fields["description"] = adfVal
		}
	} else if strings.TrimSpace(input.Description) != "" {
		var adfVal any
		if json.Unmarshal(MarkdownToADF(input.Description), &adfVal) == nil {
			fields["description"] = adfVal
		}
	}

	if input.AssignToMe {
		accID := strings.TrimSpace(creds.AccountID)
		if accID == "" {
			if resolved, _, _, mErr := c.ResolveMyself(creds); mErr == nil {
				accID = resolved
			}
		}
		if accID != "" {
			fields["assignee"] = map[string]string{"id": accID}
		}
	}

	epicKey := strings.ToUpper(strings.TrimSpace(input.EpicKey))
	if epicKey != "" {
		fields["parent"] = map[string]string{"key": epicKey}
	}

	if input.OriginalEstimateHours > 0 {
		if est := FormatHoursToJiraDuration(input.OriginalEstimateHours); est != "" {
			fields["timetracking"] = map[string]string{"originalEstimate": est}
		}
	}

	sprintFieldID := ""
	if input.SprintID > 0 {
		sprintFieldID = c.resolveSprintFieldID(creds)
		if sprintFieldID != "" {
			fields[sprintFieldID] = input.SprintID
		}
	}

	postCreate := func(f map[string]any) (int, []byte, error) {
		buf, err := json.Marshal(map[string]any{"fields": f})
		if err != nil {
			return 0, nil, err
		}
		req, err := http.NewRequest(http.MethodPost, baseURL+"/rest/api/3/issue", bytes.NewReader(buf))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Authorization", auth)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/json")
		return c.doJSON(req)
	}

	deferredSprint := input.SprintID > 0 && sprintFieldID == ""
	deferredTimetracking := false
	var savedTimetracking any

	var status int
	var body []byte
	for attempt := 0; attempt <= 2; attempt++ {
		status, body, err = postCreate(fields)
		if err != nil {
			return types.JiraIssue{}, err
		}
		if status != http.StatusBadRequest {
			break
		}
		bodyLower := strings.ToLower(string(body))
		deferred := false
		if input.SprintID > 0 && sprintFieldID != "" && !deferredSprint {
			if strings.Contains(bodyLower, strings.ToLower(sprintFieldID)) || strings.Contains(bodyLower, "sprint") {
				delete(fields, sprintFieldID)
				deferredSprint = true
				deferred = true
			}
		}
		if !deferredTimetracking && fields["timetracking"] != nil {
			if strings.Contains(bodyLower, "timetracking") || strings.Contains(bodyLower, "originalestimate") || strings.Contains(bodyLower, "estimate") {
				savedTimetracking = fields["timetracking"]
				delete(fields, "timetracking")
				deferredTimetracking = true
				deferred = true
			}
		}
		if !deferred {
			break
		}
	}

	if status != http.StatusCreated && status != http.StatusOK {
		return types.JiraIssue{}, parseJiraError(status, body, "创建 Jira 任务失败")
	}

	var createdResp struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	if err := json.Unmarshal(body, &createdResp); err != nil || createdResp.Key == "" {
		return types.JiraIssue{}, errors.New("Jira 返回了无效的创建响应")
	}

	if deferredTimetracking && savedTimetracking != nil {
		_, _ = c.UpdateIssueFields(creds, createdResp.Key, map[string]any{"timetracking": savedTimetracking})
	}
	if deferredSprint && input.SprintID > 0 {
		_ = c.assignIssueToSprint(baseURL, auth, createdResp.Key, input.SprintID)
	}

	c.invalidateRecentCache()
	iss, err := c.fetchSingleIssue(creds, createdResp.Key)
	if err != nil {
		return types.JiraIssue{
			ID:      createdResp.ID,
			Key:     createdResp.Key,
			Summary: summary,
			Status:  "待办",
		}, nil
	}
	return iss, nil
}
