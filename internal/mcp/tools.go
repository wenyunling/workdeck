package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"tempodesk/internal/dateutil"
	"tempodesk/internal/jiratempo"
	"tempodesk/internal/types"
)

type BackendDeps struct {
	GetCredsAndSettings func() (types.TempoSettings, jiratempo.Creds)
	Client              *jiratempo.Client
	OnMutate            func()
	SaveCreatePrefs     func(projectKey, issueTypeID string)
}

func strArg(args map[string]any, key string) string {
	if v, ok := args[key]; ok && v != nil {
		return strings.TrimSpace(fmt.Sprint(v))
	}
	return ""
}

func int64Arg(args map[string]any, key string) int64 {
	v, ok := args[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return int64(math.Round(n))
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

func floatArg(args map[string]any, key string) (float64, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

func boolArg(args map[string]any, key string, def bool) bool {
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

func mapArg(args map[string]any, key string) map[string]any {
	if v, ok := args[key].(map[string]any); ok {
		return v
	}
	return nil
}

// translateWSLPathToWindows maps WSL paths such as "/mnt/d/foo.pdf" or "/home/user/a.log"
// to Windows-accessible paths ("D:\foo.pdf", "\\wsl.localhost\<distro>\home\user\a.log").
func translateWSLPathToWindows(rawPath string, distros []string, existsFn func(string) bool) string {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return ""
	}
	if existsFn != nil && existsFn(p) {
		return p
	}
	// Match /mnt/<drive>/<rest>
	if len(p) >= 6 && strings.HasPrefix(p, "/mnt/") && ((p[5] >= 'a' && p[5] <= 'z') || (p[5] >= 'A' && p[5] <= 'Z')) && (len(p) == 6 || p[6] == '/') {
		drive := strings.ToUpper(string(p[5]))
		rest := ""
		if len(p) > 7 {
			rest = strings.ReplaceAll(p[7:], "/", `\`)
		}
		candidate := drive + `:\` + rest
		if existsFn == nil || existsFn(candidate) {
			return candidate
		}
	}
	// Match POSIX path inside a WSL distro (/home/..., /tmp/..., etc.)
	if strings.HasPrefix(p, "/") {
		rel := strings.ReplaceAll(strings.TrimPrefix(p, "/"), "/", `\`)
		for _, distro := range distros {
			d := strings.TrimSpace(distro)
			if d == "" || strings.HasPrefix(strings.ToLower(d), "docker-desktop") {
				continue
			}
			for _, prefix := range []string{`\\wsl.localhost\`, `\\wsl$\`} {
				candidate := prefix + d + `\` + rel
				if existsFn != nil && existsFn(candidate) {
					return candidate
				}
			}
		}
	}
	return p
}

func resolveLocalUploadPath(rawPath string) string {
	exists := func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && !fi.IsDir()
	}
	if runtime.GOOS != "windows" {
		return strings.TrimSpace(rawPath)
	}
	return translateWSLPathToWindows(rawPath, listWSLDistros(), exists)
}

func objSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func readOnlyAnnotations() *ToolAnnotations {
	return &ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: false,
		IdempotentHint:  true,
		OpenWorldHint:   true,
	}
}

func writeAnnotations(idempotent bool) *ToolAnnotations {
	return &ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: false,
		IdempotentHint:  idempotent,
		OpenWorldHint:   true,
	}
}

func destructiveAnnotations() *ToolAnnotations {
	return &ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: true,
		IdempotentHint:  true,
		OpenWorldHint:   true,
	}
}

func BuildTools(deps BackendDeps) []ToolDef {
	notify := func() {
		if deps.OnMutate != nil {
			deps.OnMutate()
		}
	}

	return []ToolDef{
		// ---- Tempo Worklogs ----
		{
			Name:        "get_week_worklogs",
			Description: "Query the user's Tempo worklogs for the week containing weekStart (YYYY-MM-DD, defaults to today), including China statutory holiday targets.",
			Annotations: readOnlyAnnotations(),
			InputSchema: objSchema(map[string]any{
				"weekStart": map[string]any{"type": "string", "description": "Any date in the target week (YYYY-MM-DD). Defaults to today."},
			}),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				settings, creds := deps.GetCredsAndSettings()
				anchor := strArg(args, "weekStart")
				if anchor == "" {
					anchor = dateutil.TodayLocalDate()
				}
				summary, _, err := deps.Client.GetWeekWorklogs(creds, anchor, settings.DailyTargetHours, "")
				return summary, err
			},
		},
		{
			Name:        "log_work",
			Description: "Create a Tempo worklog on a Jira issue. Accepts hours (e.g. 2.5) or timeSpentSeconds.",
			Annotations: writeAnnotations(false),
			InputSchema: objSchema(map[string]any{
				"issueKeyOrId":     map[string]any{"type": "string", "description": "Jira issue key (e.g. CORE-412) or numeric issue ID."},
				"startDate":        map[string]any{"type": "string", "description": "YYYY-MM-DD. Defaults to today."},
				"startTime":        map[string]any{"type": "string", "description": "Optional HH:mm."},
				"hours":            map[string]any{"type": "number", "description": "Duration in hours (e.g. 1.5, 2.5)."},
				"timeSpentSeconds": map[string]any{"type": "integer", "description": "Alternative to hours."},
				"description":      map[string]any{"type": "string", "description": "Worklog description."},
			}, "issueKeyOrId"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				sec := int(int64Arg(args, "timeSpentSeconds"))
				if sec <= 0 {
					if h, ok := floatArg(args, "hours"); ok && h > 0 {
						sec = int(math.Round(h * 3600))
					}
				}
				if sec <= 0 {
					return nil, errors.New("请提供 hours 或 timeSpentSeconds（> 0）")
				}
				sd := strArg(args, "startDate")
				if sd == "" {
					sd = dateutil.TodayLocalDate()
				}
				item, err := deps.Client.CreateWorklog(creds, types.WorklogCreateInput{
					IssueKeyOrID:     strArg(args, "issueKeyOrId"),
					StartDate:        sd,
					StartTime:        strArg(args, "startTime"),
					TimeSpentSeconds: sec,
					Description:      strArg(args, "description"),
				})
				if err != nil {
					return nil, err
				}
				notify()
				return item, nil
			},
		},
		{
			Name:        "update_worklog",
			Description: "Update an existing Tempo worklog by numeric ID.",
			Annotations: writeAnnotations(true),
			InputSchema: objSchema(map[string]any{
				"id":               map[string]any{"type": "integer", "description": "Tempo worklog ID."},
				"startDate":        map[string]any{"type": "string", "description": "YYYY-MM-DD."},
				"startTime":        map[string]any{"type": "string", "description": "Optional HH:mm."},
				"hours":            map[string]any{"type": "number", "description": "Duration in hours."},
				"timeSpentSeconds": map[string]any{"type": "integer", "description": "Alternative to hours."},
				"description":      map[string]any{"type": "string", "description": "Worklog description."},
			}, "id", "startDate"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				sec := int(int64Arg(args, "timeSpentSeconds"))
				if sec <= 0 {
					if h, ok := floatArg(args, "hours"); ok && h > 0 {
						sec = int(math.Round(h * 3600))
					}
				}
				item, err := deps.Client.UpdateWorklog(creds, types.WorklogUpdateInput{
					ID:               int64Arg(args, "id"),
					StartDate:        strArg(args, "startDate"),
					StartTime:        strArg(args, "startTime"),
					TimeSpentSeconds: sec,
					Description:      strArg(args, "description"),
				})
				if err != nil {
					return nil, err
				}
				notify()
				return item, nil
			},
		},
		{
			Name:        "delete_worklog",
			Description: "Delete a Tempo worklog by numeric ID.",
			Annotations: destructiveAnnotations(),
			InputSchema: objSchema(map[string]any{
				"id": map[string]any{"type": "integer", "description": "Tempo worklog ID."},
			}, "id"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				id := int64Arg(args, "id")
				if err := deps.Client.DeleteWorklog(creds, id); err != nil {
					return nil, err
				}
				notify()
				return map[string]any{"deleted": true, "id": id}, nil
			},
		},

		// ---- Jira Issues ----
		{
			Name:        "list_my_issues",
			Description: "List or search Jira issues assigned to the user, or recent/searchable Epics and leave tasks.",
			Annotations: readOnlyAnnotations(),
			InputSchema: objSchema(map[string]any{
				"scope":      map[string]any{"type": "string", "enum": []string{"open", "all", "epics"}, "description": "open (default), all (includes Done), or epics."},
				"query":      map[string]any{"type": "string", "description": "Optional keyword or issue key filter."},
				"maxResults": map[string]any{"type": "integer", "description": "Max items to return (default 20)."},
			}),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				maxR := int(int64Arg(args, "maxResults"))
				if maxR <= 0 {
					maxR = 20
				}
				return deps.Client.SearchIssuesWithOptions(creds, jiratempo.IssueSearchOptions{
					Scope:      strArg(args, "scope"),
					Query:      strArg(args, "query"),
					MaxResults: maxR,
				})
			},
		},
		{
			Name:        "get_issue",
			Description: "Get full metadata, description, and editable fields for a Jira issue.",
			Annotations: readOnlyAnnotations(),
			InputSchema: objSchema(map[string]any{
				"issueKey": map[string]any{"type": "string", "description": "Jira issue key, e.g. CORE-412."},
			}, "issueKey"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				return deps.Client.GetIssueDetail(creds, strArg(args, "issueKey"))
			},
		},
		{
			Name:        "get_issue_worklogs",
			Description: "Get worklog summary (my total, all users total, original estimate, and my worklog items) for a Jira issue.",
			Annotations: readOnlyAnnotations(),
			InputSchema: objSchema(map[string]any{
				"issueKey": map[string]any{"type": "string", "description": "Jira issue key or numeric issue ID."},
			}, "issueKey"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				return deps.Client.GetIssueWorklogs(creds, strArg(args, "issueKey"))
			},
		},
		{
			Name:        "get_create_meta",
			Description: "Get available Jira projects, issue types, and required custom fields for creating a new issue.",
			Annotations: readOnlyAnnotations(),
			InputSchema: objSchema(map[string]any{
				"projectKey":  map[string]any{"type": "string", "description": "Optional Jira project key."},
				"issueTypeId": map[string]any{"type": "string", "description": "Optional issue type ID."},
			}),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				settings, creds := deps.GetCredsAndSettings()
				pk := strArg(args, "projectKey")
				if pk == "" {
					pk = settings.LastCreateProjectKey
				}
				it := strArg(args, "issueTypeId")
				if it == "" {
					it = settings.LastCreateIssueTypeID
				}
				return deps.Client.GetCreateMeta(creds, pk, it)
			},
		},
		{
			Name:        "get_recommended_sprints",
			Description: "Get active and future Sprints recommended based on similarity to the user's recent work.",
			Annotations: readOnlyAnnotations(),
			InputSchema: objSchema(map[string]any{
				"projectKey": map[string]any{"type": "string", "description": "Optional Jira project key."},
				"query":      map[string]any{"type": "string", "description": "Optional keyword filter."},
			}),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				return deps.Client.GetRecommendedSprints(creds, strArg(args, "projectKey"), strArg(args, "query"))
			},
		},
		{
			Name:        "create_issue",
			Description: "Create a new Jira issue. Description supports Markdown (auto-converted to Jira ADF). Automatically falls back to agile Sprint API if Sprint isn't on the create screen.",
			Annotations: writeAnnotations(false),
			InputSchema: objSchema(map[string]any{
				"projectKey":    map[string]any{"type": "string", "description": "Jira project key."},
				"issueTypeId":   map[string]any{"type": "string", "description": "Issue type ID from get_create_meta."},
				"issueTypeName": map[string]any{"type": "string", "description": "Alternative to issueTypeId (e.g. Task, Bug, Story)."},
				"summary":       map[string]any{"type": "string", "description": "Issue title."},
				"description":   map[string]any{"type": "string", "description": "Markdown description."},
				"assignToMe":    map[string]any{"type": "boolean", "description": "Defaults to true."},
				"epicKey":               map[string]any{"type": "string", "description": "Optional parent Epic key."},
				"sprintId":              map[string]any{"type": "integer", "description": "Optional Sprint ID from get_recommended_sprints."},
				"originalEstimateHours": map[string]any{"type": "number", "description": "Optional original estimate in hours (e.g. 2.5, 7.5)."},
				"fields":                map[string]any{"type": "object", "description": "Additional required custom fields map."},
			}, "projectKey", "summary"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				in := types.JiraCreateIssueInput{
					ProjectKey:    strArg(args, "projectKey"),
					IssueTypeID:   strArg(args, "issueTypeId"),
					IssueTypeName: strArg(args, "issueTypeName"),
					Summary:       strArg(args, "summary"),
					Description:   strArg(args, "description"),
					AssignToMe:    boolArg(args, "assignToMe", true),
					EpicKey:       strArg(args, "epicKey"),
					SprintID:      int64Arg(args, "sprintId"),
					Fields:        mapArg(args, "fields"),
				}
				if h, ok := floatArg(args, "originalEstimateHours"); ok && h > 0 {
					in.OriginalEstimateHours = h
				}
				iss, err := deps.Client.CreateIssue(creds, in)
				if err != nil {
					return nil, err
				}
				if deps.SaveCreatePrefs != nil {
					deps.SaveCreatePrefs(strings.ToUpper(in.ProjectKey), in.IssueTypeID)
				}
				notify()
				return iss, nil
			},
		},
		{
			Name:        "get_issue_edit_fields",
			Description: "List editable fields (with allowedValues and currentValue) on a Jira issue via editmeta.",
			Annotations: readOnlyAnnotations(),
			InputSchema: objSchema(map[string]any{
				"issueKey": map[string]any{"type": "string", "description": "Jira issue key."},
			}, "issueKey"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				return deps.Client.GetIssueEditFields(creds, strArg(args, "issueKey"))
			},
		},
		{
			Name:        "update_issue_fields",
			Description: "Update title (summary), planning fields (epicKey, sprintId, originalEstimateHours), and/or custom fields on a Jira issue. Pass epicKey=\"\" to clear parent, sprintId=0 to move to backlog, or originalEstimateHours<=0 to clear estimate.",
			Annotations: writeAnnotations(true),
			InputSchema: objSchema(map[string]any{
				"issueKey":              map[string]any{"type": "string", "description": "Jira issue key."},
				"summary":               map[string]any{"type": "string", "description": "Optional updated issue summary/title."},
				"fields":                map[string]any{"type": "object", "description": "Jira field update payload, e.g. {\"customfield_12345\": {\"id\": \"10\"}}."},
				"epicKey":               map[string]any{"type": "string", "description": "Optional parent Epic key. Empty string clears parent."},
				"sprintId":              map[string]any{"type": "integer", "description": "Optional Sprint ID. 0 moves issue to backlog."},
				"originalEstimateHours": map[string]any{"type": "number", "description": "Optional original estimate in hours. <= 0 clears estimate."},
			}, "issueKey"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				in := types.JiraUpdateIssueInput{
					Fields: mapArg(args, "fields"),
				}
				hasAny := len(in.Fields) > 0
				if v, ok := args["summary"]; ok && v != nil {
					sum := strings.TrimSpace(fmt.Sprint(v))
					in.Summary = &sum
					hasAny = true
				}
				if v, ok := args["epicKey"]; ok && v != nil {
					ek := strings.TrimSpace(fmt.Sprint(v))
					in.EpicKey = &ek
					hasAny = true
				}
				if v, ok := args["sprintId"]; ok && v != nil {
					sid := int64Arg(args, "sprintId")
					in.SprintID = &sid
					hasAny = true
				}
				if h, ok := floatArg(args, "originalEstimateHours"); ok {
					in.OriginalEstimateHours = &h
					hasAny = true
				}
				if !hasAny {
					return nil, errors.New("请至少提供 summary、fields、epicKey、sprintId 或 originalEstimateHours 之一")
				}
				iss, err := deps.Client.UpdateIssuePlanningAndFields(creds, strArg(args, "issueKey"), in)
				if err != nil {
					return nil, err
				}
				notify()
				return iss, nil
			},
		},
		{
			Name:        "get_issue_transitions",
			Description: "List available status transitions for a Jira issue.",
			Annotations: readOnlyAnnotations(),
			InputSchema: objSchema(map[string]any{
				"issueKey": map[string]any{"type": "string", "description": "Jira issue key."},
			}, "issueKey"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				return deps.Client.GetIssueTransitions(creds, strArg(args, "issueKey"))
			},
		},
		{
			Name:        "transition_issue",
			Description: "Transition a Jira issue by transitionId or target status name (toStatus, e.g. Done). Optionally applies editFields before transitioning, and returns requiredEditFields if Jira rejects due to an empty workflow validator field.",
			Annotations: writeAnnotations(false),
			InputSchema: objSchema(map[string]any{
				"issueKey":     map[string]any{"type": "string", "description": "Jira issue key."},
				"transitionId": map[string]any{"type": "string", "description": "Transition ID from get_issue_transitions."},
				"toStatus":     map[string]any{"type": "string", "description": "Alternative target status name (case-insensitive)."},
				"fields":       map[string]any{"type": "object", "description": "Transition screen fields."},
				"editFields":   map[string]any{"type": "object", "description": "Issue fields updated via PUT before executing the transition."},
			}, "issueKey"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				key := strArg(args, "issueKey")
				tid := strArg(args, "transitionId")
				if tid == "" {
					targetStatus := strings.ToLower(strArg(args, "toStatus"))
					if targetStatus == "" {
						return nil, errors.New("请提供 transitionId 或 toStatus")
					}
					list, err := deps.Client.GetIssueTransitions(creds, key)
					if err != nil {
						return nil, err
					}
					for _, t := range list {
						if strings.EqualFold(t.ToStatus, targetStatus) || strings.EqualFold(t.Name, targetStatus) {
							tid = t.ID
							break
						}
					}
					if tid == "" {
						return nil, fmt.Errorf("未找到目标状态「%s」对应的流转", strArg(args, "toStatus"))
					}
				}
				if ef := mapArg(args, "editFields"); len(ef) > 0 {
					if _, err := deps.Client.UpdateIssueFields(creds, key, ef); err != nil {
						return nil, err
					}
				}
				iss, err := deps.Client.TransitionIssue(creds, key, tid, mapArg(args, "fields"))
				if err != nil {
					var verr *jiratempo.TransitionValidationError
					if errors.As(err, &verr) {
						editFields, _ := deps.Client.GetIssueEditFields(creds, key)
						matched := deps.Client.MatchMissingEditFieldsForIssue(creds, key, verr, editFields)
						return map[string]any{
							"code":               "FIELDS_REQUIRED",
							"error":              verr.Message,
							"requiredEditFields": matched,
							"hint":               "Please retry transition_issue with editFields populated using the allowedValues above.",
						}, nil
					}
					return nil, err
				}
				notify()
				return iss, nil
			},
		},

		// ---- Jira Comments ----
		{
			Name:        "list_issue_comments",
			Description: "List comments on a Jira issue.",
			Annotations: readOnlyAnnotations(),
			InputSchema: objSchema(map[string]any{
				"issueKey": map[string]any{"type": "string", "description": "Jira issue key."},
			}, "issueKey"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				return deps.Client.ListComments(creds, strArg(args, "issueKey"))
			},
		},
		{
			Name:        "add_issue_comment",
			Description: "Add a Markdown comment to a Jira issue (auto-converted to rich Jira ADF).",
			Annotations: writeAnnotations(false),
			InputSchema: objSchema(map[string]any{
				"issueKey": map[string]any{"type": "string", "description": "Jira issue key."},
				"markdown": map[string]any{"type": "string", "description": "Comment content in Markdown."},
			}, "issueKey", "markdown"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				md := strArg(args, "markdown")
				c, err := deps.Client.CreateComment(creds, strArg(args, "issueKey"), md, jiratempo.MarkdownToADF(md))
				if err != nil {
					return nil, err
				}
				notify()
				return c, nil
			},
		},
		{
			Name:        "update_issue_comment",
			Description: "Update an existing Jira comment with Markdown content.",
			Annotations: writeAnnotations(true),
			InputSchema: objSchema(map[string]any{
				"issueKey":  map[string]any{"type": "string", "description": "Jira issue key."},
				"commentId": map[string]any{"type": "string", "description": "Comment ID."},
				"markdown":  map[string]any{"type": "string", "description": "Updated comment in Markdown."},
			}, "issueKey", "commentId", "markdown"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				md := strArg(args, "markdown")
				c, err := deps.Client.UpdateComment(creds, strArg(args, "issueKey"), strArg(args, "commentId"), md, jiratempo.MarkdownToADF(md))
				if err != nil {
					return nil, err
				}
				notify()
				return c, nil
			},
		},
		{
			Name:        "delete_issue_comment",
			Description: "Delete a Jira comment by ID.",
			Annotations: destructiveAnnotations(),
			InputSchema: objSchema(map[string]any{
				"issueKey":  map[string]any{"type": "string", "description": "Jira issue key."},
				"commentId": map[string]any{"type": "string", "description": "Comment ID."},
			}, "issueKey", "commentId"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				if err := deps.Client.DeleteComment(creds, strArg(args, "issueKey"), strArg(args, "commentId")); err != nil {
					return nil, err
				}
				notify()
				return map[string]any{"deleted": true}, nil
			},
		},

		// ---- Jira Attachments ----
		{
			Name:        "list_issue_attachments",
			Description: "List file attachments on a Jira issue (newest first).",
			Annotations: readOnlyAnnotations(),
			InputSchema: objSchema(map[string]any{
				"issueKey": map[string]any{"type": "string", "description": "Jira issue key."},
			}, "issueKey"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				return deps.Client.ListAttachments(creds, strArg(args, "issueKey"))
			},
		},
		{
			Name:        "upload_issue_attachment",
			Description: "Upload any file (up to 50 MB) as an attachment on a Jira issue. Accepts either a local filePath (supports Windows and WSL2 paths such as /mnt/d/... or /home/...) or contentBase64 with filename.",
			Annotations: writeAnnotations(false),
			InputSchema: objSchema(map[string]any{
				"issueKey":      map[string]any{"type": "string", "description": "Jira issue key."},
				"filePath":      map[string]any{"type": "string", "description": "Local file path to upload (Windows or WSL2 path)."},
				"contentBase64": map[string]any{"type": "string", "description": "Alternative base64-encoded file contents."},
				"filename":      map[string]any{"type": "string", "description": "Override filename (required when using contentBase64)."},
				"mimeType":      map[string]any{"type": "string", "description": "Optional MIME type (auto-detected from extension if omitted)."},
			}, "issueKey"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				issueKey := strArg(args, "issueKey")
				rawPath := strArg(args, "filePath")
				b64 := strArg(args, "contentBase64")
				filename := strArg(args, "filename")
				mimeType := strArg(args, "mimeType")

				if rawPath == "" && b64 == "" {
					return nil, errors.New("请提供 filePath 或 contentBase64")
				}

				if rawPath != "" {
					resolved := resolveLocalUploadPath(rawPath)
					fi, err := os.Stat(resolved)
					if err != nil {
						return nil, fmt.Errorf("无法读取文件 %q：%s", rawPath, err.Error())
					}
					if fi.IsDir() {
						return nil, fmt.Errorf("路径 %q 是目录，请提供具体文件路径", rawPath)
					}
					if fi.Size() > jiratempo.MaxAttachmentSize {
						return nil, errors.New("附件大小不能超过 50MB")
					}
					f, err := os.Open(resolved)
					if err != nil {
						return nil, fmt.Errorf("打开文件失败：%s", err.Error())
					}
					defer f.Close()
					if filename == "" {
						filename = filepath.Base(resolved)
					}
					res, err := deps.Client.UploadAttachment(creds, issueKey, filename, mimeType, f)
					if err != nil {
						return nil, err
					}
					notify()
					return res, nil
				}

				// contentBase64 branch
				if filename == "" {
					return nil, errors.New("使用 contentBase64 上传时必须提供 filename")
				}
				decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(b64, "\n", ""))
				if err != nil {
					return nil, fmt.Errorf("contentBase64 不是有效的 Base64 数据：%s", err.Error())
				}
				if int64(len(decoded)) > jiratempo.MaxAttachmentSize {
					return nil, errors.New("附件大小不能超过 50MB")
				}
				res, err := deps.Client.UploadAttachment(creds, issueKey, filename, mimeType, bytes.NewReader(decoded))
				if err != nil {
					return nil, err
				}
				notify()
				return res, nil
			},
		},
		{
			Name:        "delete_issue_attachment",
			Description: "Delete a Jira file attachment by numeric attachmentId.",
			Annotations: destructiveAnnotations(),
			InputSchema: objSchema(map[string]any{
				"attachmentId": map[string]any{"type": "string", "description": "Jira attachment ID."},
				"issueKey":     map[string]any{"type": "string", "description": "Optional Jira issue key for reference."},
			}, "attachmentId"),
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				_, creds := deps.GetCredsAndSettings()
				attID := strArg(args, "attachmentId")
				if err := deps.Client.DeleteAttachment(creds, attID); err != nil {
					return nil, err
				}
				notify()
				return map[string]any{"deleted": true, "attachmentId": attID}, nil
			},
		},
	}
}
