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
