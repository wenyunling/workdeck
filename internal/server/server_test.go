package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tempodesk/internal/jiratempo"
	"tempodesk/internal/store"
	"tempodesk/internal/types"
)

func newTestServer(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *httptest.Server) {
	t.Helper()
	upstream := httptest.NewTLSServer(handler)
	t.Cleanup(upstream.Close)

	st := store.New(t.TempDir())
	urlStr := upstream.URL
	email := "dev@demo.com"
	jt := "sec1"
	tt := "sec2"
	acc := "acc-1"
	if _, err := st.SaveSettings(types.SaveSettingsInput{
		JiraURL:    &urlStr,
		JiraEmail:  &email,
		JiraToken:  &jt,
		TempoToken: &tt,
		AccountID:  &acc,
	}); err != nil {
		t.Fatalf("seed settings failed: %v", err)
	}

	client := jiratempo.NewClientWithBase(upstream.URL)
	client.SetHTTPClient(upstream.Client())
	srv := NewWithClient(st, client, nil, Callbacks{})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, upstream
}

func TestServerSettingsCRUDAndHolidayWeek(t *testing.T) {
	ts, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/worklogs/user/acc-1"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"tempoWorklogId": 101, "issue": map[string]any{"id": 1001}, "timeSpentSeconds": 7200, "startDate": "2026-12-30", "startTime": "09:30:00", "description": "开发"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/search/jql":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues": []map[string]any{
					{"id": "1001", "key": "CORE-1", "fields": map[string]any{"summary": "核心任务"}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/worklogs":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"tempoWorklogId": 501})
		case r.Method == http.MethodPut && r.URL.Path == "/worklogs/501":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tempoWorklogId": 501, "issue": map[string]any{"id": 1001},
				"startDate": "2026-12-30", "startTime": "11:30:00",
				"timeSpentSeconds": 5400, "description": "已更新",
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/worklogs/501":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})

	// GET /api/settings verifies saved tokens & absence of mockMode
	resp, err := http.Get(ts.URL + "/api/settings")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/settings failed: %v %v", resp, err)
	}
	var view types.SettingsView
	_ = json.NewDecoder(resp.Body).Decode(&view)
	resp.Body.Close()
	if !view.HasJiraToken || !view.HasTempoToken {
		t.Fatalf("expected tokens saved: %+v", view)
	}

	// GET holiday week 2026-12-28..2027-01-03
	resp, err = http.Get(ts.URL + "/api/worklogs/week?weekStart=2026-12-28")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET week failed: %v %v", resp, err)
	}
	var week types.WeekSummary
	_ = json.NewDecoder(resp.Body).Decode(&week)
	resp.Body.Close()
	if week.WorkdayCount != 4 || week.WeekTargetSeconds != 4*27000 {
		t.Fatalf("expected holiday-aware 4 workdays / 30h target, got %+v", week)
	}

	// Create -> Update -> Delete worklog
	createBody := `{"issueKeyOrId":"1001","issueId":1001,"startDate":"2026-12-30","startTime":"11:00","timeSpentSeconds":3600,"description":"Go 单元测试"}`
	resp, err = http.Post(ts.URL+"/api/worklogs", "application/json", bytes.NewBufferString(createBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/worklogs failed: %v %v", resp, err)
	}
	var created types.WorklogItem
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	if created.ID != 501 {
		t.Fatalf("unexpected created item: %+v", created)
	}

	updBody := `{"startDate":"2026-12-30","startTime":"11:30","timeSpentSeconds":5400,"description":"已更新"}`
	req, _ := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/api/worklogs/%d", ts.URL, created.ID), bytes.NewBufferString(updBody))
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/worklogs/%d failed: %v %v", created.ID, resp, err)
	}
	resp.Body.Close()

	req, _ = http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/api/worklogs/%d", ts.URL, created.ID), nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /api/worklogs/%d failed: %v %v", created.ID, resp, err)
	}
	resp.Body.Close()
}

func TestServerIssueTransitionsAndADFComments(t *testing.T) {
	var seenPostADF map[string]any
	var seenPutADF map[string]any
	ts, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-412/transitions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"transitions": []map[string]any{
					{"id": "31", "name": "提交评审", "to": map[string]any{"name": "代码评审", "statusCategory": map[string]any{"key": "indeterminate"}}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-412/transitions":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-412":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "10412", "key": "CORE-412",
				"fields": map[string]any{
					"summary": "缓存优化",
					"status":  map[string]any{"name": "代码评审", "statusCategory": map[string]any{"key": "indeterminate"}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-412/comment":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			seenPostADF, _ = body["body"].(map[string]any)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "901", "author": map[string]any{"accountId": "acc-1", "displayName": "Dev"},
				"body": body["body"], "created": "2026-12-31T10:00:00Z", "updated": "2026-12-31T10:00:00Z",
			})
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/3/issue/CORE-412/comment/901":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			seenPutADF, _ = body["body"].(map[string]any)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "901", "author": map[string]any{"accountId": "acc-1", "displayName": "Dev"},
				"body": body["body"], "created": "2026-12-31T10:00:00Z", "updated": "2026-12-31T10:01:00Z",
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/rest/api/3/issue/CORE-412/comment/901":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})

	resp, err := http.Post(ts.URL+"/api/issues/CORE-412/transitions", "application/json", bytes.NewBufferString(`{"transitionId":"31"}`))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST transition failed: %v %v", resp, err)
	}
	resp.Body.Close()

	// POST comment with rich ADF passthrough
	postBody := `{"body":"结论","bodyAdf":{"version":1,"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"结论"}]}]}}`
	resp, err = http.Post(ts.URL+"/api/issues/CORE-412/comments", "application/json", bytes.NewBufferString(postBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST comment failed: %v %v", resp, err)
	}
	resp.Body.Close()
	if seenPostADF == nil || seenPostADF["type"] != "doc" {
		t.Fatalf("expected ADF passthrough on POST, got %+v", seenPostADF)
	}

	// PUT comment with rich ADF passthrough
	putBody := `{"body":"新结论","bodyAdf":{"version":1,"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"新结论","marks":[{"type":"strong"}]}]}]}}`
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/issues/CORE-412/comments/901", bytes.NewBufferString(putBody))
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT comment failed: %v %v", resp, err)
	}
	resp.Body.Close()
	if seenPutADF == nil || seenPutADF["type"] != "doc" {
		t.Fatalf("expected ADF passthrough on PUT, got %+v", seenPutADF)
	}

	req, _ = http.NewRequest(http.MethodDelete, ts.URL+"/api/issues/CORE-412/comments/901", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE comment failed: %v %v", resp, err)
	}
	resp.Body.Close()
}

func TestServerRecentIssuesAndTransitionFields(t *testing.T) {
	ts, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/worklogs/user/acc-1"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"tempoWorklogId": 1, "issue": map[string]any{"id": 1001}, "timeSpentSeconds": 3600, "startDate": "2026-12-30", "startTime": "09:00:00"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/search/jql":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues": []map[string]any{
					{"id": "1001", "key": "CORE-1", "fields": map[string]any{"summary": "核心任务", "status": map[string]any{"name": "进行中"}}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-1/transitions":
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if payload["fields"] == nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "1001", "key": "CORE-1",
				"fields": map[string]any{"summary": "核心任务", "status": map[string]any{"name": "已完成", "statusCategory": map[string]any{"key": "done"}}},
			})
		default:
			http.NotFound(w, r)
		}
	})

	resp, err := http.Get(ts.URL + "/api/issues/recent")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/issues/recent failed: %v %v", resp, err)
	}
	var recent []types.JiraIssue
	_ = json.NewDecoder(resp.Body).Decode(&recent)
	resp.Body.Close()
	if len(recent) != 1 || recent[0].Key != "CORE-1" {
		t.Fatalf("unexpected recent issues: %+v", recent)
	}

	resp, err = http.Post(ts.URL+"/api/issues/CORE-1/transitions", "application/json", bytes.NewBufferString(`{"transitionId":"51","fields":{"resolution":{"id":"10000"}}}`))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST transition with fields failed: %v %v", resp, err)
	}
	resp.Body.Close()
}

func TestServerDone422InterceptAndCreateAndMCPStatus(t *testing.T) {
	taskFieldSet := false
	ts, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-1/editmeta":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"fields": map[string]any{
					"customfield_task": map[string]any{
						"name":   "Task",
						"schema": map[string]any{"type": "option"},
						"allowedValues": []map[string]any{
							{"id": "10", "value": "Feature"},
							{"id": "11", "value": "Bugfix"},
						},
					},
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/3/issue/CORE-1":
			taskFieldSet = true
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-1/transitions":
			if !taskFieldSet {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"errorMessages": []string{"Field 'Task' cannot be empty"},
					"errors":        map[string]string{},
				})
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-1":
			statusName := "In Progress"
			statusCat := "indeterminate"
			if taskFieldSet {
				statusName = "Done"
				statusCat = "done"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "1001",
				"key": "CORE-1",
				"fields": map[string]any{
					"summary": "Core task",
					"status":  map[string]any{"name": statusName, "statusCategory": map[string]any{"key": statusCat}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	})

	// 1. First transition attempt without Task field returns 422 FIELDS_REQUIRED
	resp, err := http.Post(ts.URL+"/api/issues/CORE-1/transitions", "application/json", bytes.NewBufferString(`{"transitionId":"51"}`))
	if err != nil {
		t.Fatalf("transition request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", resp.StatusCode)
	}
	var errBody map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&errBody); err != nil {
		t.Fatalf("decode 422 body failed: %v", err)
	}
	if errBody["code"] != "FIELDS_REQUIRED" {
		t.Fatalf("expected FIELDS_REQUIRED, got %#v", errBody)
	}
	reqFields, ok := errBody["requiredEditFields"].([]any)
	if !ok || len(reqFields) != 1 || reqFields[0].(map[string]any)["key"] != "customfield_task" {
		t.Fatalf("unexpected requiredEditFields: %#v", errBody["requiredEditFields"])
	}

	// 2. Retrying with editFields updates field via PUT and succeeds with 200
	resp2, err := http.Post(ts.URL+"/api/issues/CORE-1/transitions", "application/json", bytes.NewBufferString(`{"transitionId":"51","editFields":{"customfield_task":{"id":"10"}}}`))
	if err != nil {
		t.Fatalf("retry transition failed: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on retry, got %d", resp2.StatusCode)
	}
	var updated types.JiraIssue
	_ = json.NewDecoder(resp2.Body).Decode(&updated)
	if updated.Status != "Done" {
		t.Fatalf("expected Done, got %+v", updated)
	}

	// 3. GET /api/mcp/status returns valid JSON with default port 28491
	resp3, err := http.Get(ts.URL + "/api/mcp/status")
	if err != nil {
		t.Fatalf("GET /api/mcp/status failed: %v", err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for mcp status, got %d", resp3.StatusCode)
	}
	var mcpStatus types.MCPStatus
	if err := json.NewDecoder(resp3.Body).Decode(&mcpStatus); err != nil {
		t.Fatalf("decode mcp status failed: %v", err)
	}
	if mcpStatus.Port != 28491 {
		t.Fatalf("expected port 28491, got %+v", mcpStatus)
	}
}

func TestServerAttachmentsCRUDAndDownloadHeader(t *testing.T) {
	var deleted bool
	ts, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-7":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"fields": map[string]any{
					"attachment": []map[string]any{
						{"id": "321", "filename": "测试报告.pdf", "mimeType": "application/pdf", "size": 55, "created": "2026-12-31T08:00:00Z"},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-7/attachments":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "322", "filename": "notes.txt", "mimeType": "text/plain", "size": 5},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/attachment/content/321":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.4"))
		case r.Method == http.MethodDelete && r.URL.Path == "/rest/api/3/attachment/322":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})

	// 1. GET list
	resp, err := http.Get(ts.URL + "/api/issues/CORE-7/attachments")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET attachments failed: %v %v", resp, err)
	}
	var list []types.JiraAttachment
	_ = json.NewDecoder(resp.Body).Decode(&list)
	resp.Body.Close()
	if len(list) != 1 || list[0].ID != "321" || list[0].Filename != "测试报告.pdf" {
		t.Fatalf("unexpected attachments list: %+v", list)
	}

	// 2. POST non-image file
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "notes.txt")
	_, _ = fw.Write([]byte("hello"))
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/issues/CORE-7/attachments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST attachment failed: %v %v", resp, err)
	}
	resp.Body.Close()

	// 3. GET content with download=1 emits RFC 5987 UTF-8 filename
	resp, err = http.Get(ts.URL + "/api/issues/CORE-7/attachments/321/content?download=1&filename=%E6%B5%8B%E8%AF%95%E6%8A%A5%E5%91%8A.pdf")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET download failed: %v %v", resp, err)
	}
	disp := resp.Header.Get("Content-Disposition")
	resp.Body.Close()
	if !strings.HasPrefix(disp, "attachment;") || !strings.Contains(disp, "filename*=UTF-8''") {
		t.Fatalf("expected RFC 5987 attachment Content-Disposition, got %q", disp)
	}

	// 4. DELETE attachment
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/issues/CORE-7/attachments/322", nil)
	resp, err = http.DefaultClient.Do(delReq)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE attachment failed: %v %v", resp, err)
	}
	resp.Body.Close()
	if !deleted {
		t.Fatalf("expected upstream delete called")
	}
}

func TestServerIssueWorklogsPlanningAndDoneEstimateEnforcement(t *testing.T) {
	var epicKey = "CORE-10"
	var sprintID int64 = 100
	var sprintName = "Sprint 1"
	var origEstSec = 0
	var taskTypeSet = false
	var statusName = "In Progress"
	var statusCat = "indeterminate"
	var movedToBacklog = false

	ts, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "customfield_10020", "name": "Sprint", "schema": map[string]any{"custom": "com.pyxis.greenhopper.jira:gh-sprint"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-50":
			fields := map[string]any{
				"summary":      "Implement feature",
				"status":       map[string]any{"name": statusName, "statusCategory": map[string]any{"key": statusCat}},
				"issuetype":    map[string]any{"name": "Task", "hierarchyLevel": 0},
				"timetracking": map[string]any{"originalEstimateSeconds": origEstSec, "timeSpentSeconds": 5400},
			}
			if epicKey != "" {
				fields["parent"] = map[string]any{"key": epicKey, "fields": map[string]any{"summary": "Main Epic"}}
			}
			if sprintID > 0 {
				fields["customfield_10020"] = []map[string]any{{"id": sprintID, "name": sprintName, "state": "active"}}
			}
			if taskTypeSet {
				fields["customfield_task"] = map[string]any{"id": "10", "value": "Feature"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "5050", "key": "CORE-50", "fields": fields})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-50/editmeta":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"fields": map[string]any{
					"customfield_task": map[string]any{
						"name":          "任务类型",
						"schema":        map[string]any{"type": "option"},
						"allowedValues": []map[string]any{{"id": "10", "value": "Feature"}},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/search/jql":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues": []map[string]any{
					{"id": "1", "key": "CORE-1", "fields": map[string]any{"customfield_task": map[string]any{"id": "10", "value": "Feature"}}},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/worklogs/issue/5050":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"tempoWorklogId": 1, "issue": map[string]any{"id": 5050}, "author": map[string]any{"accountId": "acc-1"}, "timeSpentSeconds": 3600, "startDate": "2026-12-30", "startTime": "09:00:00", "description": "mine"},
					{"tempoWorklogId": 2, "issue": map[string]any{"id": 5050}, "author": map[string]any{"accountId": "acc-2"}, "timeSpentSeconds": 1800, "startDate": "2026-12-30", "startTime": "10:00:00", "description": "peer"},
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/3/issue/CORE-50":
			var body struct {
				Fields map[string]any `json:"fields"`
				Update map[string]any `json:"update"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if p, ok := body.Fields["parent"]; ok {
				if p == nil {
					epicKey = ""
				} else if pm, ok := p.(map[string]any); ok {
					epicKey, _ = pm["key"].(string)
				}
			}
			var tt map[string]any
			if ftt, ok := body.Fields["timetracking"].(map[string]any); ok {
				tt = ftt
			}
			if updList, ok := body.Update["timetracking"].([]any); ok && len(updList) > 0 {
				if editObj, ok := updList[0].(map[string]any)["edit"].(map[string]any); ok {
					tt = editObj
				}
			}
			if tt != nil {
				if oe, _ := tt["originalEstimate"].(string); oe == "" {
					origEstSec = 0
				} else if oe == "2h 30m" {
					origEstSec = 9000
				} else if oe == "1h" {
					origEstSec = 3600
				}
			}
			if _, ok := body.Fields["customfield_task"]; ok {
				taskTypeSet = true
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/agile/1.0/backlog/issue":
			movedToBacklog = true
			sprintID = 0
			sprintName = ""
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-50/transitions":
			statusName = "Done"
			statusCat = "done"
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/EPIC-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "9999",
				"key": "EPIC-1",
				"fields": map[string]any{
					"summary":   "Parent Epic",
					"status":    map[string]any{"name": statusName, "statusCategory": map[string]any{"key": statusCat}},
					"issuetype": map[string]any{"name": "Epic", "hierarchyLevel": 1},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/EPIC-1/editmeta":
			_ = json.NewEncoder(w).Encode(map[string]any{"fields": map[string]any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/EPIC-1/transitions":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})

	// 1. GET /api/issues/{key} returns epic/sprint/estimate
	resp, err := http.Get(ts.URL + "/api/issues/CORE-50")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/issues/CORE-50 failed: %v %v", resp, err)
	}
	var detail types.JiraIssueDetail
	_ = json.NewDecoder(resp.Body).Decode(&detail)
	resp.Body.Close()
	if detail.EpicKey != "CORE-10" || detail.EpicSummary != "Main Epic" || detail.SprintID != 100 || detail.TimeSpentSeconds != 5400 {
		t.Fatalf("unexpected issue detail: %+v", detail)
	}

	// 2. GET /api/issues/{key}/worklogs returns my/all totals & items
	resp, err = http.Get(ts.URL + "/api/issues/CORE-50/worklogs")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/issues/CORE-50/worklogs failed: %v %v", resp, err)
	}
	var wl types.IssueWorklogsSummary
	_ = json.NewDecoder(resp.Body).Decode(&wl)
	resp.Body.Close()
	if wl.MyTotalSeconds != 3600 || wl.AllTotalSeconds != 5400 || wl.MyCount != 1 || wl.AllCount != 2 || len(wl.Items) != 1 {
		t.Fatalf("unexpected issue worklogs: %+v", wl)
	}

	// 3. PUT /api/issues/{key}/fields updates epicKey, sprintId=0 (backlog), originalEstimateHours, custom fields
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/issues/CORE-50/fields", bytes.NewBufferString(`{"epicKey":"CORE-20","sprintId":0,"originalEstimateHours":2.5,"fields":{"customfield_note":"hi"}}`))
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/issues/CORE-50/fields failed: %v %v", resp, err)
	}
	var updated types.JiraIssue
	_ = json.NewDecoder(resp.Body).Decode(&updated)
	resp.Body.Close()
	if updated.EpicKey != "CORE-20" || !movedToBacklog || updated.SprintID != 0 || updated.OriginalEstimateSeconds != 9000 {
		t.Fatalf("unexpected planning update result: %+v backlog=%v", updated, movedToBacklog)
	}

	// Reset estimate to 0 to test Done enforcement
	origEstSec = 0

	// 4. POST transition to Done on non-Epic without estimate returns single 422 with BOTH timetracking and customfield_task + myLoggedSeconds
	resp, err = http.Post(ts.URL+"/api/issues/CORE-50/transitions", "application/json", bytes.NewBufferString(`{"transitionId":"51","toStatusCategory":"done"}`))
	if err != nil {
		t.Fatalf("transition request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d", resp.StatusCode)
	}
	var body422 map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body422)
	if body422["code"] != "FIELDS_REQUIRED" || body422["myLoggedSeconds"].(float64) != 3600 {
		t.Fatalf("unexpected 422 payload: %#v", body422)
	}
	reqFields, _ := body422["requiredEditFields"].([]any)
	if len(reqFields) != 2 {
		t.Fatalf("expected 2 requiredEditFields (timetracking + customfield_task), got %#v", reqFields)
	}
	keys := map[string]bool{}
	for _, rf := range reqFields {
		keys[rf.(map[string]any)["key"].(string)] = true
	}
	if !keys["timetracking"] || !keys["customfield_task"] {
		t.Fatalf("expected timetracking and customfield_task, got %#v", reqFields)
	}

	// 5. Retry with editFields containing timetracking (numeric hours) and customfield_task succeeds with 200
	resp2, err := http.Post(ts.URL+"/api/issues/CORE-50/transitions", "application/json", bytes.NewBufferString(`{"transitionId":"51","toStatusCategory":"done","editFields":{"timetracking":1,"customfield_task":{"id":"10"}}}`))
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("retry transition failed: %v %v", resp2, err)
	}
	resp2.Body.Close()
	if !taskTypeSet || origEstSec != 3600 {
		t.Fatalf("expected both timetracking=1h and customfield_task set, got est=%d task=%v", origEstSec, taskTypeSet)
	}

	// 6. POST transition to Done on an Epic does NOT require timetracking
	resp3, err := http.Post(ts.URL+"/api/issues/EPIC-1/transitions", "application/json", bytes.NewBufferString(`{"transitionId":"51","toStatus":"Done"}`))
	if err != nil || resp3.StatusCode != http.StatusOK {
		t.Fatalf("expected Epic transition to succeed with 200, got %v %v", resp3, err)
	}
	resp3.Body.Close()
}
