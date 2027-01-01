package jiratempo

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tempodesk/internal/types"
)

func TestTransitionValidationAndEditMetaMatching(t *testing.T) {
	var putReceived map[string]any
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "customfield_10020", "name": "Sprint", "schema": map[string]any{"custom": "com.pyxis.greenhopper.jira:gh-sprint"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue/CORE-1/transitions":
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"errorMessages": []string{"Field 'Task' cannot be empty when closing issue"},
				"errors":        map[string]string{},
			})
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
					"priority": map[string]any{
						"name":   "Priority",
						"schema": map[string]any{"type": "priority"},
						"allowedValues": []map[string]any{
							{"id": "1", "name": "High"},
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "1001",
				"key": "CORE-1",
				"fields": map[string]any{
					"summary":  "Cache fix",
					"status":   map[string]any{"name": "In Progress", "statusCategory": map[string]any{"key": "indeterminate"}},
					"priority": map[string]any{"id": "1", "name": "High"},
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/3/issue/CORE-1":
			_ = json.NewDecoder(r.Body).Decode(&putReceived)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "a@b.com", JiraToken: "tok", TempoToken: "tt", AccountID: "acc-1"}

	_, err := client.TransitionIssue(creds, "CORE-1", "51", nil)
	verr, ok := err.(*TransitionValidationError)
	if !ok {
		t.Fatalf("expected *TransitionValidationError, got %T: %v", err, err)
	}
	editFields, err := client.GetIssueEditFields(creds, "CORE-1")
	if err != nil {
		t.Fatalf("GetIssueEditFields failed: %v", err)
	}
	matched := MatchMissingEditFields(verr, editFields)
	if len(matched) != 1 || matched[0].Key != "customfield_task" || !matched[0].Required {
		t.Fatalf("unexpected matched fields: %+v", matched)
	}
	if _, err := client.UpdateIssueFields(creds, "CORE-1", map[string]any{"customfield_task": map[string]any{"id": "10"}}); err != nil {
		t.Fatalf("UpdateIssueFields failed: %v", err)
	}
	if putReceived["fields"] == nil {
		t.Fatalf("expected PUT fields payload, got %#v", putReceived)
	}
}

func TestRecommendedSprintsAndCreateIssueFallback(t *testing.T) {
	var createCalls int
	var agileSprintAssigned string
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "customfield_10020", "name": "Sprint", "schema": map[string]any{"custom": "com.pyxis.greenhopper.jira:gh-sprint"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/search/jql":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues": []map[string]any{
					{
						"id":  "1001",
						"key": "CORE-1",
						"fields": map[string]any{
							"project": map[string]any{"key": "CORE"},
							"customfield_10020": []map[string]any{
								{"id": 100, "name": "Core Platform Sprint 24", "state": "active", "originBoardId": 7},
							},
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/agile/1.0/board/7/sprint":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"values": []map[string]any{
					{"id": 100, "name": "Core Platform Sprint 24", "state": "active", "originBoardId": 7},
					{"id": 101, "name": "Core Platform Sprint 25", "state": "future", "originBoardId": 7},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/agile/1.0/board":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"values": []map[string]any{
					{"id": 7},
					{"id": 9},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/agile/1.0/board/9/sprint":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"values": []map[string]any{
					{"id": 200, "name": "Mobile App Release 3", "state": "active", "originBoardId": 9},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue":
			createCalls++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			fields := body["fields"].(map[string]any)
			if _, hasSprint := fields["customfield_10020"]; hasSprint {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"errors": map[string]string{"customfield_10020": "Field cannot be set. It is not on the appropriate screen"},
				})
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "5555", "key": "CORE-555"})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/agile/1.0/sprint/100/issue":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			agileSprintAssigned = strings.Join([]string{"100"}, "")
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-555":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "5555",
				"key": "CORE-555",
				"fields": map[string]any{
					"summary": "New task",
					"status":  map[string]any{"name": "To Do", "statusCategory": map[string]any{"key": "new"}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "a@b.com", JiraToken: "tok", TempoToken: "tt", AccountID: "acc-1"}

	sprints, err := client.GetRecommendedSprints(creds, "CORE", "")
	if err != nil {
		t.Fatalf("GetRecommendedSprints failed: %v", err)
	}
	if len(sprints) != 3 {
		t.Fatalf("expected 3 sprints, got %+v", sprints)
	}
	if sprints[0].ID != 100 || !sprints[0].Recommended || sprints[0].MatchReason != "当前进行中" {
		t.Fatalf("expected active team sprint first, got %+v", sprints[0])
	}
	if sprints[1].ID != 101 || !sprints[1].Recommended || sprints[1].MatchReason != "下一期" {
		t.Fatalf("expected next team sprint second, got %+v", sprints[1])
	}
	if sprints[2].Recommended {
		t.Fatalf("expected unrelated board sprint not recommended, got %+v", sprints[2])
	}

	created, err := client.CreateIssue(creds, types.JiraCreateIssueInput{
		ProjectKey:  "CORE",
		IssueTypeID: "10001",
		Summary:     "New task",
		Description: "Hello **world**",
		SprintID:    100,
		EpicKey:     "CORE-10",
		AssignToMe:  true,
	})
	if err != nil {
		t.Fatalf("CreateIssue failed: %v", err)
	}
	if created.Key != "CORE-555" || createCalls != 2 || agileSprintAssigned != "100" {
		t.Fatalf("unexpected create fallback result: key=%s calls=%d agile=%s", created.Key, createCalls, agileSprintAssigned)
	}
}

func TestMatchMissingEditFieldsBilingualAndDoneHistory(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/search/jql" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues": []map[string]any{
					{
						"id":  "805083",
						"key": "DEMO-101",
						"fields": map[string]any{
							"customfield_10822": map[string]any{"id": "10921", "value": "架构设计"},
							"customfield_11477": nil,
						},
					},
					{
						"id":  "800498",
						"key": "DEMO-102",
						"fields": map[string]any{
							"customfield_10822": map[string]any{"id": "10921", "value": "架构设计"},
							"customfield_11477": nil,
						},
					},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "a@b.com", JiraToken: "tok", TempoToken: "tt", AccountID: "acc-1"}

	editFields := []types.JiraTransitionField{
		{Key: "customfield_11689", Name: "APP团队", SchemaType: "array", AllowedValues: []types.JiraFieldOption{{ID: "1", Value: "Mobile App"}}},
		{Key: "customfield_11776", Name: "BU", SchemaType: "array", AllowedValues: []types.JiraFieldOption{{ID: "2", Value: "Dept-A"}}},
		{Key: "customfield_10021", Name: "Flagged", SchemaType: "array", AllowedValues: []types.JiraFieldOption{{ID: "3", Value: "Impediment"}}},
		{Key: "customfield_11688", Name: "云团队", SchemaType: "array", AllowedValues: []types.JiraFieldOption{{ID: "4", Value: "Platform Team"}}},
		{Key: "customfield_11477", Name: "二级任务类型", SchemaType: "option", AllowedValues: []types.JiraFieldOption{{ID: "5", Value: "需求分析"}}},
		{Key: "customfield_10822", Name: "任务类型", SchemaType: "option", AllowedValues: []types.JiraFieldOption{{ID: "10920", Value: "需求分析"}, {ID: "10921", Value: "架构设计"}}},
		{Key: "customfield_10828", Name: "实际完成日期", SchemaType: "date"},
	}
	verr := &TransitionValidationError{
		Message:       "Field 'Task' cannot be empty",
		ErrorMessages: []string{"Field 'Task' cannot be empty"},
		ErrorFields:   map[string]string{},
	}

	got := client.MatchMissingEditFieldsForIssue(creds, "DEMO-205", verr, editFields)
	if len(got) != 1 || got[0].Key != "customfield_10822" || got[0].Name != "任务类型" || !got[0].Required {
		t.Fatalf("expected ONLY 任务类型 (customfield_10822), got: %+v", got)
	}

	// Also verify when error message gives zero keyword clue, history alone picks customfield_10822
	genericErr := &TransitionValidationError{
		Message:       "Workflow validation failed",
		ErrorMessages: []string{"Workflow validation failed"},
	}
	got2 := client.MatchMissingEditFieldsForIssue(creds, "DEMO-205", genericErr, editFields)
	if len(got2) != 1 || got2[0].Key != "customfield_10822" {
		t.Fatalf("expected history fallback to pick ONLY customfield_10822, got: %+v", got2)
	}
}

func TestFormatHoursToJiraDuration(t *testing.T) {
	cases := []struct {
		hours float64
		want  string
	}{
		{7.5, "7h 30m"},
		{2, "2h"},
		{0.5, "30m"},
		{0, ""},
		{-1, ""},
		{10, "10h"},
		{24, "24h"},
		{1.25, "1h 15m"},
	}
	for _, tc := range cases {
		got := FormatHoursToJiraDuration(tc.hours)
		if got != tc.want {
			t.Errorf("FormatHoursToJiraDuration(%v) = %q, want %q", tc.hours, got, tc.want)
		}
		if strings.Contains(got, "d") {
			t.Errorf("FormatHoursToJiraDuration(%v) emitted forbidden 'd': %q", tc.hours, got)
		}
	}
}

func TestIgnoreFixVersionsAndCreateMetaIncludesTaskType(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-1/editmeta":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"fields": map[string]any{
					"fixVersions":       map[string]any{"name": "修复版本", "schema": map[string]any{"type": "array"}},
					"versions":          map[string]any{"name": "影响版本", "schema": map[string]any{"type": "array"}},
					"customfield_10822": map[string]any{"name": "任务类型", "schema": map[string]any{"type": "option"}},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "1001", "key": "CORE-1", "fields": map[string]any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/project/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"values": []map[string]any{{"id": "1", "key": "CORE", "name": "Core"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/search/jql":
			_ = json.NewEncoder(w).Encode(map[string]any{"issues": []map[string]any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/createmeta/CORE/issuetypes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issueTypes": []map[string]any{{"id": "10001", "name": "Task"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/createmeta/CORE/issuetypes/10001":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"fields": []map[string]any{
					{"fieldId": "customfield_alpha", "name": "Alpha", "required": true, "schema": map[string]any{"type": "string"}},
					{"fieldId": "customfield_10822", "name": "任务类型", "required": false, "schema": map[string]any{"type": "option"}, "allowedValues": []map[string]any{{"id": "10", "value": "开发"}}},
					{"fieldId": "customfield_opt", "name": "Optional", "required": false, "schema": map[string]any{"type": "string"}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "a@b.com", JiraToken: "tok", TempoToken: "tt", AccountID: "acc-1"}

	editFields, err := client.GetIssueEditFields(creds, "CORE-1")
	if err != nil {
		t.Fatalf("GetIssueEditFields failed: %v", err)
	}
	if len(editFields) != 1 || editFields[0].Key != "customfield_10822" {
		t.Fatalf("expected fixVersions/versions ignored and only customfield_10822 kept, got %+v", editFields)
	}

	meta, err := client.GetCreateMeta(creds, "CORE", "10001")
	if err != nil {
		t.Fatalf("GetCreateMeta failed: %v", err)
	}
	if len(meta.RequiredFields) != 2 {
		t.Fatalf("expected 2 required fields (任务类型 + Alpha), got %+v", meta.RequiredFields)
	}
	if meta.RequiredFields[0].Key != "customfield_10822" || !meta.RequiredFields[0].Required {
		t.Fatalf("expected 任务类型 forced required and sorted first, got %+v", meta.RequiredFields)
	}
}

func TestGetIssueWorklogsMultiUserAndPagination(t *testing.T) {
	var tsURL string
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-5":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "5005",
				"key": "CORE-5",
				"fields": map[string]any{
					"summary":      "Paginated task",
					"status":       map[string]any{"name": "In Progress"},
					"timetracking": map[string]any{"originalEstimateSeconds": 10800, "timeSpentSeconds": 9000},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/worklogs/issue/5005":
			if r.URL.Query().Get("page") == "2" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": []map[string]any{
						{
							"tempoWorklogId":   30,
							"issue":            map[string]any{"id": 5005},
							"author":           map[string]any{"accountId": "acc-1"},
							"timeSpentSeconds": 3600,
							"startDate":        "2026-12-31",
							"startTime":        "14:00:00",
							"description":      "Newest",
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"tempoWorklogId":   10,
						"issue":            map[string]any{"id": 5005},
						"author":           map[string]any{"accountId": "acc-1"},
						"timeSpentSeconds": 1800,
						"startDate":        "2026-12-30",
						"startTime":        "09:00:00",
						"description":      "Older",
					},
					{
						"tempoWorklogId":   20,
						"issue":            map[string]any{"id": 5005},
						"author":           map[string]any{"accountId": "acc-other"},
						"timeSpentSeconds": 3600,
						"startDate":        "2026-12-31",
						"startTime":        "10:00:00",
						"description":      "Other user",
					},
				},
				"metadata": map[string]any{"next": tsURL + "/worklogs/issue/5005?page=2"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	tsURL = ts.URL

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "a@b.com", JiraToken: "tok", TempoToken: "tt", AccountID: "acc-1"}

	sum, err := client.GetIssueWorklogs(creds, "CORE-5")
	if err != nil {
		t.Fatalf("GetIssueWorklogs failed: %v", err)
	}
	if sum.IssueID != 5005 || sum.OriginalEstimateSeconds != 10800 {
		t.Fatalf("unexpected header fields: %+v", sum)
	}
	if sum.AllTotalSeconds != 9000 || sum.AllCount != 3 {
		t.Fatalf("expected all=9000/3, got %d/%d", sum.AllTotalSeconds, sum.AllCount)
	}
	if sum.MyTotalSeconds != 5400 || sum.MyCount != 2 || len(sum.Items) != 2 {
		t.Fatalf("expected my=5400/2, got %d/%d items=%d", sum.MyTotalSeconds, sum.MyCount, len(sum.Items))
	}
	if sum.Items[0].ID != 30 || sum.Items[1].ID != 10 {
		t.Fatalf("expected descending sort [30, 10], got %+v", sum.Items)
	}
}

func TestUpdateIssuePlanningAndFieldsAndBacklogFallback(t *testing.T) {
	var puts []map[string]any
	var sprintAgileCalled bool
	var backlogCalled bool
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "customfield_10020", "name": "Sprint", "schema": map[string]any{"custom": "com.pyxis.greenhopper.jira:gh-sprint"}},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/3/issue/CORE-2":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			captured := map[string]any{}
			if f, ok := body["fields"].(map[string]any); ok {
				for k, v := range f {
					captured[k] = v
				}
			}
			if upd, ok := body["update"].(map[string]any); ok {
				if ttList, ok := upd["timetracking"].([]any); ok && len(ttList) > 0 {
					if editObj, ok := ttList[0].(map[string]any)["edit"].(map[string]any); ok {
						captured["timetracking"] = editObj
					}
				}
			}
			puts = append(puts, captured)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/agile/1.0/sprint/77/issue":
			sprintAgileCalled = true
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"errorMessages": []string{"not permitted"}})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/agile/1.0/backlog/issue":
			backlogCalled = true
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"errorMessages": []string{"not permitted"}})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "1002",
				"key": "CORE-2",
				"fields": map[string]any{
					"summary":      "Planned task",
					"status":       map[string]any{"name": "In Progress"},
					"timetracking": map[string]any{"originalEstimateSeconds": 5400},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "a@b.com", JiraToken: "tok", TempoToken: "tt", AccountID: "acc-1"}

	// Assign epic, estimate 1.5h, sprint 77 (agile 400 -> PUT fallback)
	epic := "CORE-99"
	est := 1.5
	sp := int64(77)
	if _, err := client.UpdateIssuePlanningAndFields(creds, "CORE-2", types.JiraUpdateIssueInput{
		EpicKey:               &epic,
		OriginalEstimateHours: &est,
		SprintID:              &sp,
	}); err != nil {
		t.Fatalf("update assign failed: %v", err)
	}
	if !sprintAgileCalled || len(puts) != 2 {
		t.Fatalf("expected agile call + 2 PUTs (fields + sprint fallback), got agile=%v puts=%#v", sprintAgileCalled, puts)
	}
	if puts[0]["parent"].(map[string]any)["key"] != "CORE-99" || puts[0]["timetracking"].(map[string]any)["originalEstimate"] != "1h 30m" {
		t.Fatalf("unexpected first PUT: %#v", puts[0])
	}
	if puts[1]["customfield_10020"].(float64) != 77 {
		t.Fatalf("expected sprint fallback PUT 77, got %#v", puts[1])
	}

	// Clear epic, clear estimate, move to backlog (agile 400 -> PUT nil fallback)
	puts = nil
	emptyEpic := ""
	zeroEst := 0.0
	zeroSprint := int64(0)
	if _, err := client.UpdateIssuePlanningAndFields(creds, "CORE-2", types.JiraUpdateIssueInput{
		EpicKey:               &emptyEpic,
		OriginalEstimateHours: &zeroEst,
		SprintID:              &zeroSprint,
	}); err != nil {
		t.Fatalf("update clear failed: %v", err)
	}
	if !backlogCalled || len(puts) != 2 {
		t.Fatalf("expected backlog call + 2 PUTs, got backlog=%v puts=%#v", backlogCalled, puts)
	}
	if puts[0]["parent"] != nil || puts[0]["timetracking"].(map[string]any)["originalEstimate"] != "" {
		t.Fatalf("unexpected clear PUT: %#v", puts[0])
	}
	if val, exists := puts[1]["customfield_10020"]; !exists || val != nil {
		t.Fatalf("expected sprint nil fallback PUT, got %#v", puts[1])
	}
}

func TestCreateIssueDefersTimetrackingAndSprint(t *testing.T) {
	var createCalls int
	var postCreateTT map[string]any
	var sprintAssigned bool
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "customfield_10020", "name": "Sprint", "schema": map[string]any{"custom": "com.pyxis.greenhopper.jira:gh-sprint"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/rest/api/3/issue":
			createCalls++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			fields := body["fields"].(map[string]any)
			if _, hasSprint := fields["customfield_10020"]; hasSprint {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"errors": map[string]string{"customfield_10020": "Field cannot be set"},
				})
				return
			}
			if _, hasTT := fields["timetracking"]; hasTT {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"errors": map[string]string{"timetracking": "Field timetracking cannot be set"},
				})
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "8888", "key": "CORE-888"})
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/3/issue/CORE-888":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			postCreateTT = map[string]any{}
			if f, ok := body["fields"].(map[string]any); ok {
				for k, v := range f {
					postCreateTT[k] = v
				}
			}
			if upd, ok := body["update"].(map[string]any); ok {
				if ttList, ok := upd["timetracking"].([]any); ok && len(ttList) > 0 {
					if editObj, ok := ttList[0].(map[string]any)["edit"].(map[string]any); ok {
						postCreateTT["timetracking"] = editObj
					}
				}
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/rest/agile/1.0/sprint/55/issue":
			sprintAssigned = true
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-888":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "8888",
				"key": "CORE-888",
				"fields": map[string]any{
					"summary":      "Deferred task",
					"status":       map[string]any{"name": "To Do"},
					"timetracking": map[string]any{"originalEstimateSeconds": 14400},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "a@b.com", JiraToken: "tok", TempoToken: "tt", AccountID: "acc-1"}

	iss, err := client.CreateIssue(creds, types.JiraCreateIssueInput{
		ProjectKey:            "CORE",
		Summary:               "Deferred task",
		SprintID:              55,
		OriginalEstimateHours: 4,
	})
	if err != nil {
		t.Fatalf("CreateIssue failed: %v", err)
	}
	if iss.Key != "CORE-888" || createCalls != 3 || !sprintAssigned {
		t.Fatalf("expected 3 POST attempts + sprint assigned, got key=%s calls=%d sprint=%v", iss.Key, createCalls, sprintAssigned)
	}
	tt, _ := postCreateTT["timetracking"].(map[string]any)
	if tt["originalEstimate"] != "4h" {
		t.Fatalf("expected deferred timetracking PUT '4h', got %#v", postCreateTT)
	}
}

func TestUpdateIssueFieldsTimetrackingRemainingEstimateFallback(t *testing.T) {
	type putRecord struct {
		useUpdate bool
		tt        map[string]any
		acceptLng string
		fields    map[string]any
	}
	var puts []putRecord
	var snapshot map[string]any
	var rejectAllExcept func(r putRecord) bool

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-9":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":  "9009",
				"key": "CORE-9",
				"fields": map[string]any{
					"summary":      "Estimate fallback",
					"status":       map[string]any{"name": "In Progress"},
					"timetracking": snapshot,
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/3/issue/CORE-9":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			rec := putRecord{acceptLng: r.Header.Get("Accept-Language")}
			if f, ok := body["fields"].(map[string]any); ok {
				rec.fields = f
				if tt, ok := f["timetracking"].(map[string]any); ok {
					rec.tt = tt
				}
			}
			if upd, ok := body["update"].(map[string]any); ok {
				if ttList, ok := upd["timetracking"].([]any); ok && len(ttList) > 0 {
					if editObj, ok := ttList[0].(map[string]any)["edit"].(map[string]any); ok {
						rec.useUpdate = true
						rec.tt = editObj
					}
				}
			}
			puts = append(puts, rec)
			if rejectAllExcept != nil && !rejectAllExcept(rec) {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"errorMessages": []string{},
					"errors": map[string]string{
						"timetracking_remainingestimate": "为剩余估计量指定一个有效值",
					},
				})
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "a@b.com", JiraToken: "tok", TempoToken: "tt", AccountID: "acc-1"}

	// Case 1: Primary update.timetracking edit succeeds in 1 PUT
	puts = nil
	snapshot = map[string]any{"timeSpentSeconds": 95400}
	rejectAllExcept = func(r putRecord) bool {
		return r.useUpdate && r.tt["originalEstimate"] == "22h 30m"
	}
	if _, err := client.UpdateIssueFields(creds, "CORE-9", map[string]any{
		"timetracking": map[string]string{"originalEstimate": "22h 30m"},
	}); err != nil {
		t.Fatalf("case 1 failed: %v", err)
	}
	if len(puts) != 1 || !puts[0].useUpdate || puts[0].tt["originalEstimate"] != "22h 30m" {
		t.Fatalf("case 1 expected single update.timetracking edit, got %+v", puts)
	}

	// Case 2: Localized Chinese remainingEstimate ("2小时") must be rebuilt from seconds as ASCII "2h" with Accept-Language: en-US
	puts = nil
	snapshot = map[string]any{
		"timeSpentSeconds":         3600,
		"remainingEstimateSeconds": 7200,
		"remainingEstimate":        "2小时",
	}
	rejectAllExcept = func(r putRecord) bool {
		return r.tt["remainingEstimate"] != nil
	}
	if _, err := client.UpdateIssueFields(creds, "CORE-9", map[string]any{
		"timetracking": map[string]string{"originalEstimate": "22h 30m"},
	}); err != nil {
		t.Fatalf("case 2 failed: %v", err)
	}
	if len(puts) != 2 {
		t.Fatalf("case 2 expected 2 PUTs, got %+v", puts)
	}
	if puts[1].tt["remainingEstimate"] != "2h" || puts[1].acceptLng != "en-US" {
		t.Fatalf("case 2 expected ASCII '2h' with en-US, got %+v", puts[1])
	}

	// Case 3: When timeSpent=26.5h and all zero remaining candidates fail, ladder tries "0h" first and falls back to remainingEstimate=originalEstimate ("22h 30m")
	puts = nil
	snapshot = map[string]any{
		"timeSpentSeconds":         95400,
		"remainingEstimateSeconds": 0,
		"remainingEstimate":        "",
	}
	rejectAllExcept = func(r putRecord) bool {
		return r.useUpdate && r.tt["remainingEstimate"] == "22h 30m"
	}
	if _, err := client.UpdateIssueFields(creds, "CORE-9", map[string]any{
		"timetracking": map[string]string{"originalEstimate": "22h 30m"},
	}); err != nil {
		t.Fatalf("case 3 failed: %v", err)
	}
	if len(puts) < 3 || puts[1].tt["remainingEstimate"] != "0h" || puts[len(puts)-1].tt["remainingEstimate"] != "22h 30m" {
		t.Fatalf("case 3 unexpected fallback ladder: %+v", puts)
	}

	// Case 4: Summary update sets fields.summary and rejects blank summary
	puts = nil
	rejectAllExcept = nil
	newTitle := "  Updated issue title  "
	if _, err := client.UpdateIssuePlanningAndFields(creds, "CORE-9", types.JiraUpdateIssueInput{
		Summary: &newTitle,
	}); err != nil {
		t.Fatalf("case 4 summary update failed: %v", err)
	}
	if len(puts) != 1 || puts[0].useUpdate || puts[0].fields["summary"] != "Updated issue title" {
		t.Fatalf("case 4 unexpected summary PUT: %+v", puts)
	}
	blankTitle := "   "
	if _, err := client.UpdateIssuePlanningAndFields(creds, "CORE-9", types.JiraUpdateIssueInput{
		Summary: &blankTitle,
	}); err == nil {
		t.Fatalf("case 4 expected error on blank summary")
	}
}

func TestFindMissingDoneFieldsIgnoresOptionalSubTaskType(t *testing.T) {
	hasTaskType := true
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/field":
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-12/editmeta":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"fields": map[string]any{
					"customfield_10822": map[string]any{
						"name":          "任务类型",
						"schema":        map[string]any{"type": "option"},
						"allowedValues": []map[string]any{{"id": "10", "value": "开发"}},
					},
					"customfield_11477": map[string]any{
						"name":          "二级任务类型",
						"schema":        map[string]any{"type": "option"},
						"allowedValues": []map[string]any{{"id": "20", "value": "接口"}},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/issue/CORE-12":
			fields := map[string]any{
				"customfield_11477": nil,
			}
			if hasTaskType {
				fields["customfield_10822"] = map[string]any{"id": "10", "value": "开发"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "1012", "key": "CORE-12", "fields": fields})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/3/search/jql":
			// Even if 1 out of 5 Done issues happened to fill the optional secondary field, it must NOT be forced.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issues": []map[string]any{
					{"id": "1", "key": "CORE-1", "fields": map[string]any{"customfield_11477": map[string]any{"id": "20"}}},
					{"id": "2", "key": "CORE-2", "fields": map[string]any{}},
					{"id": "3", "key": "CORE-3", "fields": map[string]any{}},
					{"id": "4", "key": "CORE-4", "fields": map[string]any{}},
					{"id": "5", "key": "CORE-5", "fields": map[string]any{}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := NewClientWithBase(ts.URL)
	client.httpClient = ts.Client()
	creds := Creds{JiraURL: ts.URL, JiraEmail: "a@b.com", JiraToken: "tok", TempoToken: "tt", AccountID: "acc-1"}

	// Case 1: 任务类型 already set, 二级任务类型 empty -> nil
	if got := client.FindMissingDoneFields(creds, "CORE-12"); len(got) != 0 {
		t.Fatalf("expected no missing Done fields when 任务类型 is already set, got %+v", got)
	}

	// Case 2: 任务类型 empty -> returns ONLY 任务类型
	hasTaskType = false
	got := client.FindMissingDoneFields(creds, "CORE-12")
	if len(got) != 1 || got[0].Key != "customfield_10822" || !got[0].Required {
		t.Fatalf("expected ONLY 任务类型 (customfield_10822), got %+v", got)
	}
}
