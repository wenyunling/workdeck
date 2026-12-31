package jiratempo

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"tempodesk/internal/types"
)

func TestValidateJiraURLAndIssue(t *testing.T) {
	if got, err := ValidateJiraURL("https://acme.atlassian.net/"); err != nil || got != "https://acme.atlassian.net" {
		t.Fatalf("unexpected result: %q %v", got, err)
	}
	for _, bad := range []string{"", "http://acme.atlassian.net", "https://u:p@acme.atlassian.net", "https://acme.atlassian.net/jira"} {
		if _, err := ValidateJiraURL(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
	isID, idVal, keyVal, err := ValidateIssueKeyOrID("core-412")
	if err != nil || isID || keyVal != "CORE-412" || idVal != 0 {
		t.Fatalf("unexpected key parse: %v %d %q %v", isID, idVal, keyVal, err)
	}
	isID, idVal, _, err = ValidateIssueKeyOrID("10412")
	if err != nil || !isID || idVal != 10412 {
		t.Fatalf("unexpected id parse: %v %d %v", isID, idVal, err)
	}
	if _, _, _, err := ValidateIssueKeyOrID("0"); err == nil {
		t.Fatalf("expected error for id 0")
	}
}

func TestWorklogCRUDAndHydration(t *testing.T) {
	var jiraSearchCount int32
	var putBody map[string]any
	var deleted bool
	var mu sync.Mutex

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/worklogs/user/acc-1"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"tempoWorklogId": 101, "issue": map[string]any{"id": 1001}, "timeSpentSeconds": 7200, "startDate": "2026-12-28", "startTime": "09:30:00", "description": "缓存优化"},
					{"tempoWorklogId": 102, "issue": map[string]any{"id": 1002}, "timeSpentSeconds": 5400, "startDate": "2026-12-30", "startTime": "14:00:00", "description": "联调"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/search/jql":
			atomic.AddInt32(&jiraSearchCount, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues": []map[string]any{
					{"id": "1001", "key": "CORE-1", "fields": map[string]any{"summary": "缓存改造"}},
					{"id": "1002", "key": "API-2", "fields": map[string]any{"summary": "接口联调"}},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "customfield_10020", "name": "Sprint", "schema": map[string]any{"custom": "com.pyxis.greenhopper.jira:gh-sprint"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/worklogs":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"tempoWorklogId": 501})
		case r.Method == http.MethodPut && r.URL.Path == "/worklogs/501":
			mu.Lock()
			_ = json.NewDecoder(r.Body).Decode(&putBody)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tempoWorklogId": 501, "issue": map[string]any{"id": 1001},
				"startDate": "2026-12-30", "startTime": "10:00:00",
				"timeSpentSeconds": 3600, "description": "更新说明",
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/worklogs/501":
			mu.Lock()
			deleted = true
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{
		JiraURL:    ts.URL,
		JiraEmail:  "dev@acme.com",
		JiraToken:  "jt",
		TempoToken: "tt",
		AccountID:  "acc-1",
	}

	week, _, err := client.GetWeekWorklogs(creds, "2026-12-28", 7.5, "2026-12-30")
	if err != nil {
		t.Fatalf("GetWeekWorklogs failed: %v", err)
	}
	if week.WeekTotalSeconds != 12600 || week.TodayTotalSeconds != 5400 {
		t.Fatalf("unexpected totals: %+v", week)
	}
	if week.WorkdayCount != 4 || week.WeekTargetSeconds != 4*27000 {
		t.Fatalf("expected 4 workdays (元旦 holiday on 2027-01-01) and 30h target, got %d / %d", week.WorkdayCount, week.WeekTargetSeconds)
	}
	if !week.Days[4].IsHoliday || week.Days[4].HolidayName != "元旦" || week.Days[4].IsWorkday {
		t.Fatalf("expected Friday 2027-01-01 marked as 元旦 holiday, got %+v", week.Days[4])
	}
	if atomic.LoadInt32(&jiraSearchCount) != 1 {
		t.Fatalf("expected single batched Jira query, got %d", jiraSearchCount)
	}

	created, err := client.CreateWorklog(creds, types.WorklogCreateInput{
		IssueKeyOrID:     "1001",
		IssueID:          1001,
		StartDate:        "2026-12-30",
		TimeSpentSeconds: 3600,
		Description:      "新工时",
	})
	if err != nil || created.ID != 501 {
		t.Fatalf("CreateWorklog failed: %+v %v", created, err)
	}

	if _, err := client.UpdateWorklog(creds, types.WorklogUpdateInput{
		ID:               501,
		StartDate:        "2026-12-30",
		StartTime:        "10:00",
		TimeSpentSeconds: 3600,
		Description:      "更新说明",
	}); err != nil {
		t.Fatalf("UpdateWorklog failed: %v", err)
	}
	mu.Lock()
	_, hasIssueID := putBody["issueId"]
	mu.Unlock()
	if hasIssueID {
		t.Fatalf("PUT payload must not include issueId: %+v", putBody)
	}

	if err := client.DeleteWorklog(creds, 501); err != nil || !deleted {
		t.Fatalf("DeleteWorklog failed: %v deleted=%v", err, deleted)
	}
}

func TestCreateWorklogConcurrentLock(t *testing.T) {
	gate := make(chan struct{})
	entered := make(chan struct{})
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-gate
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"tempoWorklogId": 777})
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "a@b.com", JiraToken: "j", TempoToken: "t", AccountID: "acc"}

	done := make(chan error, 1)
	go func() {
		_, err := client.CreateWorklog(creds, types.WorklogCreateInput{
			IssueKeyOrID: "1001", IssueID: 1001, StartDate: "2026-12-30", TimeSpentSeconds: 3600,
		})
		done <- err
	}()
	<-entered
	_, err := client.CreateWorklog(creds, types.WorklogCreateInput{
		IssueKeyOrID: "1001", IssueID: 1001, StartDate: "2026-12-30", TimeSpentSeconds: 3600,
	})
	if err == nil || !strings.Contains(err.Error(), "正在提交") {
		t.Fatalf("expected concurrent lock error, got %v", err)
	}
	close(gate)
	if firstErr := <-done; firstErr != nil {
		t.Fatalf("first create should succeed: %v", firstErr)
	}
}

func TestADFBuildAndExtract(t *testing.T) {
	adf := BuildADFFromText("第一行\n第二行\n\n第二段")
	raw, err := json.Marshal(adf)
	if err != nil {
		t.Fatalf("marshal ADF failed: %v", err)
	}
	text, hasRich := ExtractADFText(raw)
	if hasRich {
		t.Fatalf("expected plain multi-paragraph ADF to have hasRich=false")
	}
	want := "第一行\n第二行\n\n第二段"
	if text != want {
		t.Fatalf("got %q, want %q", text, want)
	}

	plainText, plainRich := ExtractADFText(json.RawMessage(`"旧版纯文本评论"`))
	if plainRich || plainText != "旧版纯文本评论" {
		t.Fatalf("unexpected plain string result: %q %v", plainText, plainRich)
	}

	richDoc := json.RawMessage(`{
		"version": 1,
		"type": "doc",
		"content": [
			{"type": "heading", "attrs": {"level": 2}, "content": [{"type": "text", "text": "排查结论"}]},
			{"type": "bulletList", "content": [
				{"type": "listItem", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "项目一 "}, {"type": "mention", "attrs": {"text": "@张三"}}]}]},
				{"type": "listItem", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "项目二"}]}]}
			]},
			{"type": "orderedList", "content": [
				{"type": "listItem", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "第一步"}]}]}
			]},
			{"type": "codeBlock", "attrs": {"language": "go"}, "content": [{"type": "text", "text": "return nil"}]},
			{"type": "mediaSingle", "content": [{"type": "media", "attrs": {"type": "file"}}]}
		]
	}`)
	richText, isRich := ExtractADFText(richDoc)
	if !isRich {
		t.Fatalf("expected hasRich=true for rich ADF doc")
	}
	for _, needle := range []string{"## 排查结论", "- 项目一 @张三", "- 项目二", "1. 第一步", "```go\nreturn nil\n```", "[附件/图片]"} {
		if !strings.Contains(richText, needle) {
			t.Fatalf("expected %q in extracted text:\n%s", needle, richText)
		}
	}
}

func TestIssueTransitionsAndCommentsCRUD(t *testing.T) {
	var lastTransitionID string
	var currentStatus = "进行中"
	var lastCommentADF map[string]any
	var lastPutADF map[string]any
	var deletedID string

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-412/transitions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"transitions": []map[string]any{
					{"id": "31", "name": "提交评审", "to": map[string]any{"name": "代码评审", "statusCategory": map[string]any{"key": "indeterminate"}}},
					{"id": "51", "name": "完成", "to": map[string]any{"name": "已完成", "statusCategory": map[string]any{"key": "done"}}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-412/transitions":
			var body struct {
				Transition struct {
					ID string `json:"id"`
				} `json:"transition"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			lastTransitionID = body.Transition.ID
			currentStatus = "代码评审"
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-412":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "10412",
				"key": "CORE-412",
				"fields": map[string]any{
					"summary": "缓存改造",
					"status": map[string]any{
						"name":           currentStatus,
						"statusCategory": map[string]any{"key": "indeterminate"},
					},
					"updated": "2026-12-31T10:00:00Z",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-412/comment":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 1,
				"comments": []map[string]any{
					{
						"id":      "900",
						"author":  map[string]any{"accountId": "acc-1", "displayName": "林致远"},
						"body":    BuildADFFromText("旧评论\n\n第二段"),
						"created": "2026-12-30T10:00:00Z",
						"updated": "2026-12-30T10:00:00Z",
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-412/comment":
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			lastCommentADF, _ = payload["body"].(map[string]any)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      "901",
				"author":  map[string]any{"accountId": "acc-1", "displayName": "林致远"},
				"body":    payload["body"],
				"created": "2026-12-31T10:05:00Z",
				"updated": "2026-12-31T10:05:00Z",
			})
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/3/issue/CORE-412/comment/901":
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			lastPutADF, _ = payload["body"].(map[string]any)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      "901",
				"author":  map[string]any{"accountId": "acc-1", "displayName": "林致远"},
				"body":    payload["body"],
				"created": "2026-12-31T10:05:00Z",
				"updated": "2026-12-31T10:10:00Z",
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/rest/api/3/issue/CORE-412/comment/901":
			deletedID = "901"
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "dev@acme.com", JiraToken: "jt", TempoToken: "tt", AccountID: "acc-1"}

	transitions, err := client.GetIssueTransitions(creds, "CORE-412")
	if err != nil || len(transitions) != 2 || transitions[0].ToStatus != "代码评审" {
		t.Fatalf("unexpected transitions: %+v %v", transitions, err)
	}

	updatedIssue, err := client.TransitionIssue(creds, "CORE-412", "31", nil)
	if err != nil || lastTransitionID != "31" || updatedIssue.Status != "代码评审" {
		t.Fatalf("TransitionIssue failed: %+v tid=%s err=%v", updatedIssue, lastTransitionID, err)
	}

	list, err := client.ListComments(creds, "CORE-412")
	if err != nil || list.Total != 1 || list.CurrentAccountID != "acc-1" || list.Comments[0].Body != "旧评论\n\n第二段" {
		t.Fatalf("ListComments failed: %+v %v", list, err)
	}

	created, err := client.CreateComment(creds, "CORE-412", "第一段\n\n第二段", nil)
	if err != nil || created.ID != "901" || created.Body != "第一段\n\n第二段" {
		t.Fatalf("CreateComment failed: %+v %v", created, err)
	}
	if lastCommentADF == nil || lastCommentADF["type"] != "doc" {
		t.Fatalf("expected ADF doc body on POST, got %+v", lastCommentADF)
	}

	customADF := json.RawMessage(`{"version":1,"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"结论"}]}]}`)
	edited, err := client.UpdateComment(creds, "CORE-412", "901", "结论", customADF)
	if err != nil || !strings.Contains(edited.Body, "结论") {
		t.Fatalf("UpdateComment failed: %+v %v", edited, err)
	}
	if lastPutADF == nil || lastPutADF["type"] != "doc" {
		t.Fatalf("expected ADF doc body on PUT, got %+v", lastPutADF)
	}
	if len(edited.BodyADF) == 0 {
		t.Fatalf("expected BodyADF preserved on response")
	}

	if err := client.DeleteComment(creds, "CORE-412", "901"); err != nil || deletedID != "901" {
		t.Fatalf("DeleteComment failed: %v deleted=%s", err, deletedID)
	}
}

func TestSprintDiscoveryEpicsLeaveResolutionAndAttachments(t *testing.T) {
	var seenTransitionFields map[string]any
	var externalSawAuth atomic.Bool
	var sawUnscopedEpicDump atomic.Bool

	// External media server to verify Authorization header is stripped on redirects
	mediaSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			externalSawAuth.Store(true)
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("PNGDATA"))
	}))
	defer mediaSrv.Close()

	const sampleUUID = "4f190a82-945d-4be6-cb21-9a815fb7f100"

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "customfield_10020", "name": "Sprint", "schema": map[string]any{"custom": "com.pyxis.greenhopper.jira:gh-sprint"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/search/jql":
			jql := r.URL.Query().Get("jql")
			switch {
			case strings.Contains(jql, "issuetype = Epic") && !strings.Contains(jql, "key in (") && !strings.Contains(jql, "summary ~") && !strings.Contains(jql, "text ~"):
				sawUnscopedEpicDump.Store(true)
				_ = json.NewEncoder(w).Encode(map[string]any{"issues": []map[string]any{}})
			case strings.Contains(jql, "issuetype = Epic") && strings.Contains(jql, "summary ~"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issues": []map[string]any{
						{
							"id": "2099", "key": "EP-NEW",
							"fields": map[string]any{
								"summary":   "新搜索出的平台专项",
								"status":    map[string]any{"name": "进行中", "statusCategory": map[string]any{"key": "indeterminate"}},
								"issuetype": map[string]any{"name": "Epic", "hierarchyLevel": 1},
							},
						},
					},
				})
			case strings.Contains(jql, "key in (") && strings.Contains(jql, "issuetype = Epic"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issues": []map[string]any{
						{
							"id": "2001", "key": "EP-1",
							"fields": map[string]any{
								"summary":   "云平台稳定性专项",
								"status":    map[string]any{"name": "进行中", "statusCategory": map[string]any{"key": "indeterminate"}},
								"issuetype": map[string]any{"name": "Epic", "hierarchyLevel": 1},
							},
						},
						{
							"id": "2002", "key": "EP-LEAVE",
							"fields": map[string]any{
								"summary":     "团队休假",
								"status":      map[string]any{"name": "进行中", "statusCategory": map[string]any{"key": "indeterminate"}},
								"issuetype":   map[string]any{"name": "Epic", "hierarchyLevel": 1},
								"description": BuildADFFromText("请假请不要记在这里，请记到 HR-100"),
							},
						},
					},
				})
			case r.URL.Query().Get("fields") == "parent":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issues": []map[string]any{
						{
							"id": "1001", "key": "CORE-1",
							"fields": map[string]any{
								"parent": map[string]any{
									"key":    "EP-1",
									"fields": map[string]any{"issuetype": map[string]any{"name": "Epic", "hierarchyLevel": 1}},
								},
							},
						},
						{
							"id": "1002", "key": "CORE-2",
							"fields": map[string]any{
								"parent": map[string]any{
									"key":    "EP-LEAVE",
									"fields": map[string]any{"issuetype": map[string]any{"name": "Epic", "hierarchyLevel": 1}},
								},
							},
						},
					},
				})
			case strings.Contains(jql, "EP-LEAVE") || strings.Contains(jql, "HR-100"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issues": []map[string]any{
						{
							"id": "2003", "key": "HR-100",
							"fields": map[string]any{
								"summary":   "带薪休假工时登记",
								"status":    map[string]any{"name": "进行中", "statusCategory": map[string]any{"key": "indeterminate"}},
								"issuetype": map[string]any{"name": "Task", "hierarchyLevel": 0},
							},
						},
					},
				})
			case strings.Contains(jql, "id in ("):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issues": []map[string]any{
						{
							"id": "3001", "key": "PUB-9",
							"fields": map[string]any{
								"summary":   "公共例会",
								"status":    map[string]any{"name": "进行中", "statusCategory": map[string]any{"key": "indeterminate"}},
								"issuetype": map[string]any{"name": "Task", "hierarchyLevel": 0},
								"assignee":  map[string]any{"accountId": "someone-else"},
							},
						},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issues": []map[string]any{
						{
							"id": "1001", "key": "CORE-1",
							"fields": map[string]any{
								"summary":           "普通任务",
								"status":            map[string]any{"name": "待开始", "statusCategory": map[string]any{"key": "new"}},
								"issuetype":         map[string]any{"name": "Task"},
								"customfield_10020": []map[string]any{{"name": "Sprint 1", "state": "closed"}},
							},
						},
						{
							"id": "1002", "key": "CORE-2",
							"fields": map[string]any{
								"summary":           "冲刺任务",
								"status":            map[string]any{"name": "进行中", "statusCategory": map[string]any{"key": "indeterminate"}},
								"issuetype":         map[string]any{"name": "Story"},
								"customfield_10020": []map[string]any{{"name": "Sprint 2", "state": "active"}},
							},
						},
					},
					"nextPageToken": "tok-2",
					"isLast":        false,
				})
			}
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/worklogs/user/acc-1"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"tempoWorklogId": 88, "issue": map[string]any{"id": 3001}, "timeSpentSeconds": 3600, "startDate": "2026-12-29", "startTime": "10:00:00"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-2/transitions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"transitions": []map[string]any{
					{
						"id": "51", "name": "Done", "hasScreen": true,
						"to": map[string]any{"name": "已完成", "statusCategory": map[string]any{"key": "done"}},
						"fields": map[string]any{
							"resolution": map[string]any{
								"name": "Resolution", "required": true,
								"schema":        map[string]any{"type": "resolution"},
								"allowedValues": []map[string]any{{"id": "10000", "name": "Done"}, {"id": "10001", "name": "Won't Do"}},
							},
						},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-2/transitions":
			var p map[string]any
			_ = json.NewDecoder(r.Body).Decode(&p)
			seenTransitionFields, _ = p["fields"].(map[string]any)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "1002", "key": "CORE-2",
				"fields": map[string]any{
					"summary": "冲刺任务",
					"status":  map[string]any{"name": "已完成", "statusCategory": map[string]any{"key": "done"}},
					"attachment": []map[string]any{
						{"id": "555", "mimeType": "image/png"},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-2/attachments":
			if r.Header.Get("X-Atlassian-Token") != "no-check" {
				t.Fatalf("missing X-Atlassian-Token header")
			}
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "555", "filename": "shot.png", "mimeType": "image/png", "size": 7},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/attachment/content/555":
			w.Header().Set("Location", mediaSrv.URL+"/file/"+sampleUUID+"/binary?token=xyz")
			w.WriteHeader(http.StatusSeeOther)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-2/comment":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 1,
				"comments": []map[string]any{
					{
						"id":     "c1",
						"author": map[string]any{"accountId": "acc-1", "displayName": "Dev"},
						"body": map[string]any{
							"version": 1, "type": "doc",
							"content": []map[string]any{
								{"type": "mediaSingle", "content": []map[string]any{{"type": "media", "attrs": map[string]any{"id": sampleUUID, "type": "file"}}}},
							},
						},
						"created": "2026-12-31T10:00:00Z", "updated": "2026-12-31T10:00:00Z",
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	// Trust both test TLS servers via transport? Actually ts.Client() trusts ts, so overwrite mediaSrv URL check by letting transport trust mediaSrv too.
	client := NewClientWithBase(ts.URL)
	tr := ts.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.InsecureSkipVerify = true
	client.httpClient = &http.Client{
		Transport: tr,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	creds := Creds{JiraURL: ts.URL, JiraEmail: "dev@acme.com", JiraToken: "jt", TempoToken: "tt", AccountID: "acc-1"}

	// 1. Open scope sorts active sprint first
	openPage, err := client.SearchIssuesWithOptions(creds, IssueSearchOptions{Scope: "open"})
	if err != nil || len(openPage.Issues) != 2 || openPage.Issues[0].Key != "CORE-2" || !openPage.Issues[0].IsActiveSprint || openPage.Issues[0].SprintName != "Sprint 2" {
		t.Fatalf("expected active Sprint issue sorted first, got %+v err=%v", openPage, err)
	}

	// 2. Epics scope (Option 1): NO unscoped site-wide Epic dump on empty query;
	// surfaces parent Epics + Leave task + recent Tempo public items.
	epicsPage, err := client.SearchIssuesWithOptions(creds, IssueSearchOptions{Scope: "epics"})
	if err != nil {
		t.Fatalf("epics search failed: %v", err)
	}
	if sawUnscopedEpicDump.Load() {
		t.Fatalf("empty-query epics scope MUST NOT run an unscoped site-wide Epic query")
	}
	keys := make([]string, 0, len(epicsPage.Issues))
	for _, it := range epicsPage.Issues {
		keys = append(keys, it.Key+":"+it.HintLabel)
	}
	joined := strings.Join(keys, ",")
	if strings.Contains(joined, "EP-LEAVE") || !strings.Contains(joined, "HR-100:休假任务") || !strings.Contains(joined, "EP-1:") || !strings.Contains(joined, "PUB-9:近期工时") {
		t.Fatalf("unexpected flat epics list: %s", joined)
	}

	// 2b. Live Epic search with query finds new Epics from Jira.
	liveEpics, err := client.SearchIssuesWithOptions(creds, IssueSearchOptions{Scope: "epics", Query: "新搜索"})
	if err != nil {
		t.Fatalf("live epics search failed: %v", err)
	}
	foundLive := false
	for _, it := range liveEpics.Issues {
		if it.Key == "EP-NEW" && it.IsEpic {
			foundLive = true
		}
	}
	if !foundLive {
		t.Fatalf("expected live search to return EP-NEW, got %+v", liveEpics.Issues)
	}

	// 3. Transitions include fields and submit fields payload
	transitions, err := client.GetIssueTransitions(creds, "CORE-2")
	if err != nil || len(transitions) != 1 || !transitions[0].HasScreen || len(transitions[0].Fields) != 1 || transitions[0].Fields[0].Key != "resolution" {
		t.Fatalf("unexpected transition fields: %+v err=%v", transitions, err)
	}
	if _, err := client.TransitionIssue(creds, "CORE-2", "51", map[string]any{"resolution": map[string]any{"id": "10000"}}); err != nil {
		t.Fatalf("TransitionIssue with fields failed: %v", err)
	}
	if seenTransitionFields == nil || seenTransitionFields["resolution"] == nil {
		t.Fatalf("expected resolution field forwarded, got %+v", seenTransitionFields)
	}

	// 4. Upload attachment + parse Media UUID + proxy strips auth on external redirect + ListComments mediaUrlMap
	uploaded, err := client.UploadAttachment(creds, "CORE-2", "shot.png", "image/png", bytes.NewBufferString("PNGDATA"))
	if err != nil || uploaded.MediaID != sampleUUID || uploaded.AttachmentID != "555" {
		t.Fatalf("UploadAttachment failed: %+v err=%v", uploaded, err)
	}
	stream, ct, err := client.ProxyAttachmentContent(creds, "CORE-2", "555")
	if err != nil || ct != "image/png" {
		t.Fatalf("ProxyAttachmentContent failed: ct=%s err=%v", ct, err)
	}
	_ = stream.Close()
	if externalSawAuth.Load() {
		t.Fatalf("Authorization header MUST NOT be forwarded to external media host")
	}
	cList, err := client.ListComments(creds, "CORE-2")
	if err != nil || cList.MediaURLMap[sampleUUID] != "/api/issues/CORE-2/attachments/555/content" {
		t.Fatalf("expected mediaUrlMap resolved, got %+v err=%v", cList.MediaURLMap, err)
	}
}

func TestAttachmentsListUploadNonImageAndDelete(t *testing.T) {
	var deletedID string
	var mediaProbeCalled bool
	var uploadedMIME string
	jiraSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-9/attachments":
			if err := r.ParseMultipartForm(4 << 20); err != nil {
				t.Errorf("parse multipart: %v", err)
			}
			_, hdr, err := r.FormFile("file")
			if err != nil {
				t.Errorf("missing file part: %v", err)
			} else {
				uploadedMIME = hdr.Header.Get("Content-Type")
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "888", "filename": "report.pdf", "mimeType": "application/pdf", "size": 123},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/attachment/content/888":
			mediaProbeCalled = true
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-9":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"fields": map[string]any{
					"attachment": []map[string]any{
						{"id": "101", "filename": "old.log", "mimeType": "text/plain", "size": 10, "created": "2026-12-01T10:00:00Z", "author": map[string]any{"displayName": "Alice", "accountId": "a1"}},
						{"id": "888", "filename": "report.pdf", "mimeType": "application/pdf", "size": 123, "created": "2026-12-31T10:00:00Z", "author": map[string]any{"displayName": "Bob", "accountId": "b1"}},
					},
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/rest/api/3/attachment/888":
			deletedID = "888"
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer jiraSrv.Close()

	client := NewClient()
	client.httpClient = jiraSrv.Client()
	creds := Creds{JiraURL: jiraSrv.URL, JiraEmail: "dev@example.com", JiraToken: "tok", AccountID: "a1"}

	// Non-image PDF upload auto-detects MIME and skips mediaUUID probe
	res, err := client.UploadAttachment(creds, "CORE-9", "report.pdf", "", bytes.NewBufferString("%PDF-1.4"))
	if err != nil {
		t.Fatalf("UploadAttachment PDF failed: %v", err)
	}
	if res.AttachmentID != "888" || res.MediaID != "" {
		t.Fatalf("unexpected upload result: %+v", res)
	}
	if !strings.HasPrefix(uploadedMIME, "application/pdf") {
		t.Fatalf("expected detected PDF MIME, got %q", uploadedMIME)
	}
	if mediaProbeCalled {
		t.Fatalf("should NOT probe mediaUUID for non-image PDF upload")
	}

	// List attachments returns newest-first
	list, err := client.ListAttachments(creds, "CORE-9")
	if err != nil || len(list) != 2 {
		t.Fatalf("ListAttachments failed: %+v err=%v", list, err)
	}
	if list[0].ID != "888" || list[0].ContentURL != "/api/issues/CORE-9/attachments/888/content" {
		t.Fatalf("expected newest first with contentUrl, got %+v", list)
	}

	// Delete attachment
	if err := client.DeleteAttachment(creds, "888"); err != nil {
		t.Fatalf("DeleteAttachment failed: %v", err)
	}
	if deletedID != "888" {
		t.Fatalf("expected deleted ID 888, got %q", deletedID)
	}
}
