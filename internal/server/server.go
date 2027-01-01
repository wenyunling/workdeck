package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"tempodesk/internal/dateutil"
	"tempodesk/internal/jiratempo"
	"tempodesk/internal/mcp"
	"tempodesk/internal/store"
	"tempodesk/internal/types"
)

type Callbacks struct {
	OnProgress   func(todaySeconds, targetSeconds int)
	OnAutoLaunch func(enabled bool)
	OnNotify     func(title, body string)
}

type Server struct {
	store     *store.Store
	client    *jiratempo.Client
	distFS    fs.FS
	callbacks Callbacks
	mcp       *mcp.Manager

	sseMu   sync.Mutex
	clients map[chan string]struct{}
}

func New(st *store.Store, distFS fs.FS, cb Callbacks) *Server {
	return NewWithClient(st, jiratempo.NewClient(), distFS, cb)
}

func NewWithClient(st *store.Store, client *jiratempo.Client, distFS fs.FS, cb Callbacks) *Server {
	s := &Server{
		store:     st,
		client:    client,
		distFS:    distFS,
		callbacks: cb,
		clients:   make(map[chan string]struct{}),
	}
	s.mcp = mcp.NewManager(mcp.BuildTools(mcp.BackendDeps{
		GetCredsAndSettings: s.activeCreds,
		Client:              client,
		OnMutate: func() {
			s.RefreshProgressAsync()
			s.BroadcastEvent("refresh")
		},
		SaveCreatePrefs: func(projectKey, issueTypeID string) {
			in := types.SaveSettingsInput{}
			if projectKey != "" {
				in.LastCreateProjectKey = &projectKey
			}
			if issueTypeID != "" {
				in.LastCreateIssueTypeID = &issueTypeID
			}
			if in.LastCreateProjectKey != nil || in.LastCreateIssueTypeID != nil {
				_, _ = s.store.SaveSettings(in)
			}
		},
	}))
	s.mcp.SetOnClientsChanged(func() {
		s.BroadcastEvent("mcp-status")
	})
	return s
}

func (s *Server) StartMCPFromSettings() {
	settings := s.store.LoadSettings()
	if settings.MCPEnabled {
		port := settings.MCPPort
		if port <= 0 {
			port = mcp.DefaultPort
		}
		go func() {
			_ = s.mcp.SetEnabled(true, port)
		}()
	}
}

func (s *Server) StopMCP() {
	if s.mcp != nil {
		_ = s.mcp.Stop()
	}
}

func (s *Server) BroadcastEvent(name string) {
	s.sseMu.Lock()
	defer s.sseMu.Unlock()
	for ch := range s.clients {
		select {
		case ch <- name:
		default:
		}
	}
}

func (s *Server) activeCreds() (types.TempoSettings, jiratempo.Creds) {
	cfg := s.store.LoadFullConfig()
	return cfg.Settings, jiratempo.Creds{
		JiraURL:    cfg.Settings.JiraURL,
		JiraEmail:  cfg.Settings.JiraEmail,
		JiraToken:  cfg.Secrets.JiraToken,
		TempoToken: cfg.Secrets.TempoToken,
		AccountID:  cfg.Settings.AccountID,
	}
}

func (s *Server) FetchTodaySeconds() (int, error) {
	_, creds := s.activeCreds()
	return s.client.GetTodayTotalSeconds(creds, "")
}

func (s *Server) RefreshProgressAsync() {
	go func() {
		settings := s.store.LoadSettings()
		target := int(settings.DailyTargetHours * 3600)
		today, err := s.FetchTodaySeconds()
		if err != nil {
			return
		}
		if s.callbacks.OnProgress != nil {
			s.callbacks.OnProgress(today, target)
		}
	}()
}

func (s *Server) notifyProgress(today, target int) {
	if s.callbacks.OnProgress != nil {
		s.callbacks.OnProgress(today, target)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload != nil {
		_ = json.NewEncoder(w).Encode(payload)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/connection/test", s.handleTestConnection)
	mux.HandleFunc("/api/issues", s.handleIssues)
	mux.HandleFunc("/api/issues/recent", s.handleRecentIssues)
	mux.HandleFunc("/api/issues/", s.handleIssueSubroute)
	mux.HandleFunc("/api/jira/projects", s.handleJiraProjects)
	mux.HandleFunc("/api/jira/createmeta", s.handleJiraCreateMeta)
	mux.HandleFunc("/api/jira/sprints", s.handleJiraSprints)
	mux.HandleFunc("/api/mcp/status", s.handleMCPStatus)
	mux.HandleFunc("/api/mcp/toggle", s.handleMCPToggle)
	mux.HandleFunc("/api/mcp/sync", s.handleMCPSync)
	mux.HandleFunc("/api/worklogs/week", s.handleWorklogsWeek)
	mux.HandleFunc("/api/worklogs", s.handleWorklogsCreate)
	mux.HandleFunc("/api/worklogs/", s.handleWorklogByID)
	mux.HandleFunc("/api/reminder/test", s.handleReminderTest)

	if s.distFS != nil {
		fileServer := http.FileServer(http.FS(s.distFS))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			p := strings.TrimPrefix(r.URL.Path, "/")
			if p == "" {
				p = "index.html"
			}
			if _, err := fs.Stat(s.distFS, p); err != nil {
				// SPA fallback
				r2 := r.Clone(r.Context())
				r2.URL.Path = "/"
				fileServer.ServeHTTP(w, r2)
				return
			}
			fileServer.ServeHTTP(w, r)
		})
	}
	return mux
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan string, 8)
	s.sseMu.Lock()
	s.clients[ch] = struct{}{}
	s.sseMu.Unlock()
	defer func() {
		s.sseMu.Lock()
		delete(s.clients, ch)
		s.sseMu.Unlock()
	}()

	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	for {
		select {
		case evt := <-ch:
			_, _ = fmt.Fprintf(w, "event: %s\ndata: {}\n\n", evt)
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, store.ToSettingsView(s.store.LoadFullConfig()))
	case http.MethodPut:
		var input types.SaveSettingsInput
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "无效的设置参数")
			return
		}
		next, err := s.store.SaveSettings(input)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.callbacks.OnAutoLaunch != nil {
			s.callbacks.OnAutoLaunch(next.Settings.AutoLaunch)
		}
		s.RefreshProgressAsync()
		writeJSON(w, http.StatusOK, store.ToSettingsView(next))
	default:
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
	}
}

func (s *Server) handleTestConnection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	var override types.TestConnectionInput
	_ = json.NewDecoder(r.Body).Decode(&override)

	_, creds := s.activeCreds()
	merged := jiratempo.Creds{
		JiraURL:    firstNonEmpty(override.JiraURL, creds.JiraURL),
		JiraEmail:  firstNonEmpty(override.JiraEmail, creds.JiraEmail),
		JiraToken:  firstNonEmpty(override.JiraToken, creds.JiraToken),
		TempoToken: firstNonEmpty(override.TempoToken, creds.TempoToken),
	}
	res := s.client.TestConnection(merged)
	if res.OK && res.AccountID != "" {
		acc, name, avatar := res.AccountID, res.DisplayName, res.AvatarURL
		_, _ = s.store.SaveSettings(types.SaveSettingsInput{
			AccountID:   &acc,
			DisplayName: &name,
			AvatarURL:   &avatar,
		})
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleIssues(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var input types.JiraCreateIssueInput
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "无效的创建任务参数")
			return
		}
		_, creds := s.activeCreds()
		created, err := s.client.CreateIssue(creds, input)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		pk := strings.ToUpper(strings.TrimSpace(input.ProjectKey))
		it := strings.TrimSpace(input.IssueTypeID)
		saveIn := types.SaveSettingsInput{}
		if pk != "" {
			saveIn.LastCreateProjectKey = &pk
		}
		if it != "" {
			saveIn.LastCreateIssueTypeID = &it
		}
		if saveIn.LastCreateProjectKey != nil || saveIn.LastCreateIssueTypeID != nil {
			_, _ = s.store.SaveSettings(saveIn)
		}
		s.BroadcastEvent("refresh")
		writeJSON(w, http.StatusCreated, created)
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	scope := r.URL.Query().Get("scope")
	query := r.URL.Query().Get("query")
	token := r.URL.Query().Get("nextPageToken")
	maxResults := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("maxResults")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			maxResults = n
		}
	}
	_, creds := s.activeCreds()
	page, err := s.client.SearchIssuesWithOptions(creds, jiratempo.IssueSearchOptions{
		Scope:         scope,
		Query:         query,
		NextPageToken: token,
		MaxResults:    maxResults,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleJiraProjects(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	_, creds := s.activeCreds()
	projects, err := s.client.GetCreateProjects(creds)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, projects)
}

func (s *Server) handleJiraCreateMeta(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	settings, creds := s.activeCreds()
	pk := strings.TrimSpace(r.URL.Query().Get("projectKey"))
	if pk == "" {
		pk = settings.LastCreateProjectKey
	}
	it := strings.TrimSpace(r.URL.Query().Get("issueTypeId"))
	if it == "" && pk == settings.LastCreateProjectKey {
		it = settings.LastCreateIssueTypeID
	}
	meta, err := s.client.GetCreateMeta(creds, pk, it)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, meta)
}

func (s *Server) handleJiraSprints(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	_, creds := s.activeCreds()
	pk := strings.TrimSpace(r.URL.Query().Get("projectKey"))
	q := strings.TrimSpace(r.URL.Query().Get("query"))
	sprints, err := s.client.GetRecommendedSprints(creds, pk, q)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sprints)
}

func (s *Server) handleMCPStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	writeJSON(w, http.StatusOK, s.mcp.Status())
}

func (s *Server) handleMCPToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	var input struct {
		Enabled bool `json:"enabled"`
		Port    int  `json:"port,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "无效的 MCP 参数")
		return
	}
	port := input.Port
	if port < 1024 || port > 65535 {
		port = s.store.LoadSettings().MCPPort
	}
	if port < 1024 || port > 65535 {
		port = mcp.DefaultPort
	}
	en := input.Enabled
	_, _ = s.store.SaveSettings(types.SaveSettingsInput{
		MCPEnabled: &en,
		MCPPort:    &port,
	})
	status := s.mcp.SetEnabled(en, port)
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleMCPSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	writeJSON(w, http.StatusOK, s.mcp.ResyncClients())
}

func (s *Server) handleRecentIssues(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	_, creds := s.activeCreds()
	items, err := s.client.GetRecentLoggedIssues(creds, 180)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func isDoneStatusHint(toStatus, toStatusCategory string) bool {
	if strings.EqualFold(strings.TrimSpace(toStatusCategory), "done") {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(toStatus)) {
	case "done", "完成", "已完成", "已关闭", "closed", "resolved":
		return true
	}
	return false
}

func hasPositiveTimetracking(val any) bool {
	if val == nil {
		return false
	}
	switch x := val.(type) {
	case map[string]string:
		return strings.TrimSpace(x["originalEstimate"]) != ""
	case map[string]any:
		if oe, ok := x["originalEstimate"].(string); ok {
			return strings.TrimSpace(oe) != ""
		}
	}
	return false
}

func (s *Server) handleIssueSubroute(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/issues/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) < 1 || strings.TrimSpace(parts[0]) == "" {
		writeError(w, http.StatusBadRequest, "无效的任务接口路径")
		return
	}
	issueKey := strings.TrimSpace(parts[0])
	_, creds := s.activeCreds()

	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
			return
		}
		detail, err := s.client.GetIssueDetail(creds, issueKey)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, detail)
		return
	}

	resource := parts[1]

	switch resource {
	case "worklogs":
		if len(parts) != 2 {
			writeError(w, http.StatusBadRequest, "无效的工时接口路径")
			return
		}
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
			return
		}
		summary, err := s.client.GetIssueWorklogs(creds, issueKey)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, summary)

	case "fields":
		if len(parts) != 2 {
			writeError(w, http.StatusBadRequest, "无效的字段接口路径")
			return
		}
		switch r.Method {
		case http.MethodGet:
			list, err := s.client.GetIssueEditFields(creds, issueKey)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, list)
		case http.MethodPut:
			var input types.JiraUpdateIssueInput
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				writeError(w, http.StatusBadRequest, "无效的字段更新参数")
				return
			}
			updated, err := s.client.UpdateIssuePlanningAndFields(creds, issueKey, input)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, updated)
		default:
			writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		}

	case "transitions":
		if len(parts) != 2 {
			writeError(w, http.StatusBadRequest, "无效的状态流转路径")
			return
		}
		switch r.Method {
		case http.MethodGet:
			list, err := s.client.GetIssueTransitions(creds, issueKey)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, list)
		case http.MethodPost:
			var input types.JiraTransitionInput
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				writeError(w, http.StatusBadRequest, "无效的状态流转参数")
				return
			}
			editFields := input.EditFields
			if len(editFields) > 0 {
				if rawTT, exists := editFields["timetracking"]; exists {
					if norm, ok := jiratempo.NormalizeTimetrackingField(rawTT); ok {
						copied := make(map[string]any, len(editFields))
						for k, v := range editFields {
							copied[k] = v
						}
						copied["timetracking"] = norm
						editFields = copied
					}
				}
			}

			isDoneTarget := isDoneStatusHint(input.ToStatus, input.ToStatusCategory)
			if strings.TrimSpace(input.ToStatus) == "" && strings.TrimSpace(input.ToStatusCategory) == "" && strings.TrimSpace(input.TransitionID) != "" {
				if transitions, tErr := s.client.GetIssueTransitions(creds, issueKey); tErr == nil {
					for _, tr := range transitions {
						if tr.ID == input.TransitionID {
							isDoneTarget = isDoneStatusHint(tr.ToStatus, tr.ToStatusCategory)
							break
						}
					}
				}
			}

			if isDoneTarget && !hasPositiveTimetracking(editFields["timetracking"]) {
				if detail, dErr := s.client.GetIssueDetail(creds, issueKey); dErr == nil && !detail.IsEpic && detail.OriginalEstimateSeconds <= 0 {
					myLoggedSeconds := 0
					if wl, wErr := s.client.GetIssueWorklogs(creds, issueKey); wErr == nil {
						myLoggedSeconds = wl.MyTotalSeconds
					}
					requiredEditFields := []types.JiraTransitionField{
						{
							Key:        "timetracking",
							Name:       "预期工时",
							Required:   true,
							SchemaType: "estimate",
						},
					}
					seen := map[string]bool{"timetracking": true}
					for _, mf := range s.client.FindMissingDoneFields(creds, issueKey) {
						if !seen[mf.Key] {
							seen[mf.Key] = true
							requiredEditFields = append(requiredEditFields, mf)
						}
					}
					writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
						"code":               "FIELDS_REQUIRED",
						"error":              "完成任务前请填写预期工时",
						"requiredEditFields": requiredEditFields,
						"myLoggedSeconds":    myLoggedSeconds,
					})
					return
				}
			}

			if len(editFields) > 0 {
				if _, err := s.client.UpdateIssueFields(creds, issueKey, editFields); err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
			}
			updated, err := s.client.TransitionIssue(creds, issueKey, input.TransitionID, input.Fields)
			if err != nil {
				var verr *jiratempo.TransitionValidationError
				if errors.As(err, &verr) {
					editFieldsList, eErr := s.client.GetIssueEditFields(creds, issueKey)
					var matched []types.JiraTransitionField
					if eErr == nil && len(editFieldsList) > 0 {
						matched = s.client.MatchMissingEditFieldsForIssue(creds, issueKey, verr, editFieldsList)
					}
					resp := map[string]any{
						"error":              verr.Message,
						"code":               "FIELDS_REQUIRED",
						"requiredEditFields": matched,
					}
					if isDoneTarget && !hasPositiveTimetracking(editFields["timetracking"]) {
						if detail, dErr := s.client.GetIssueDetail(creds, issueKey); dErr == nil && !detail.IsEpic && detail.OriginalEstimateSeconds <= 0 {
							withTT := []types.JiraTransitionField{
								{
									Key:        "timetracking",
									Name:       "预期工时",
									Required:   true,
									SchemaType: "estimate",
								},
							}
							for _, m := range matched {
								if m.Key != "timetracking" {
									withTT = append(withTT, m)
								}
							}
							matched = withTT
							resp["requiredEditFields"] = matched
							myLoggedSeconds := 0
							if wl, wErr := s.client.GetIssueWorklogs(creds, issueKey); wErr == nil {
								myLoggedSeconds = wl.MyTotalSeconds
							}
							resp["myLoggedSeconds"] = myLoggedSeconds
						}
					}
					if len(matched) > 0 {
						writeJSON(w, http.StatusUnprocessableEntity, resp)
						return
					}
				}
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, updated)
		default:
			writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		}

	case "attachments":
		if len(parts) == 2 {
			switch r.Method {
			case http.MethodGet:
				items, err := s.client.ListAttachments(creds, issueKey)
				if err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				writeJSON(w, http.StatusOK, items)
			case http.MethodPost:
				r.Body = http.MaxBytesReader(w, r.Body, 52<<20)
				if err := r.ParseMultipartForm(16 << 20); err != nil {
					writeError(w, http.StatusBadRequest, "附件过大或格式无效（最大 50MB）")
					return
				}
				file, header, err := r.FormFile("file")
				if err != nil {
					writeError(w, http.StatusBadRequest, "未检测到上传的文件")
					return
				}
				defer file.Close()
				filename := filepath.Base(header.Filename)
				if filename == "." || filename == "" {
					filename = "attachment"
				}
				mimeType := header.Header.Get("Content-Type")
				if mimeType == "" || mimeType == "application/octet-stream" {
					if detected := mime.TypeByExtension(filepath.Ext(filename)); detected != "" {
						mimeType = detected
					}
				}
				uploaded, err := s.client.UploadAttachment(creds, issueKey, filename, mimeType, file)
				if err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				writeJSON(w, http.StatusCreated, uploaded)
			default:
				writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
			}
			return
		}
		if len(parts) == 3 && r.Method == http.MethodDelete {
			attID := strings.TrimSpace(parts[2])
			if err := s.client.DeleteAttachment(creds, attID); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if len(parts) == 4 && parts[3] == "content" && r.Method == http.MethodGet {
			attID := strings.TrimSpace(parts[2])
			stream, contentType, err := s.client.ProxyAttachmentContent(creds, issueKey, attID)
			if err != nil {
				writeError(w, http.StatusBadGateway, err.Error())
				return
			}
			defer stream.Close()
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "private, max-age=300")
			if r.URL.Query().Get("download") == "1" {
				dlName := filepath.Base(strings.TrimSpace(r.URL.Query().Get("filename")))
				if dlName == "." || dlName == "" {
					dlName = "attachment"
				}
				dlName = strings.NewReplacer(`"`, "_", "\r", "", "\n", "").Replace(dlName)
				asciiFallback := strings.Map(func(rn rune) rune {
					if rn >= 0x20 && rn <= 0x7E && rn != '"' && rn != '\\' && rn != ';' {
						return rn
					}
					return '_'
				}, dlName)
				if strings.Trim(asciiFallback, "_") == "" {
					ext := filepath.Ext(dlName)
					asciiFallback = "attachment" + ext
				}
				w.Header().Set(
					"Content-Disposition",
					fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, asciiFallback, url.PathEscape(dlName)),
				)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = io.Copy(w, stream)
			return
		}
		writeError(w, http.StatusBadRequest, "无效的附件接口路径")

	case "comments":
		if len(parts) == 2 {
			switch r.Method {
			case http.MethodGet:
				res, err := s.client.ListComments(creds, issueKey)
				if err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				writeJSON(w, http.StatusOK, res)
			case http.MethodPost:
				var input types.JiraCommentInput
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
					writeError(w, http.StatusBadRequest, "无效的评论参数")
					return
				}
				created, err := s.client.CreateComment(creds, issueKey, input.Body, input.BodyADF)
				if err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				writeJSON(w, http.StatusCreated, created)
			default:
				writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
			}
			return
		}

		if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
			commentID := strings.TrimSpace(parts[2])
			switch r.Method {
			case http.MethodPut:
				var input types.JiraCommentInput
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
					writeError(w, http.StatusBadRequest, "无效的评论更新参数")
					return
				}
				updated, err := s.client.UpdateComment(creds, issueKey, commentID, input.Body, input.BodyADF)
				if err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				writeJSON(w, http.StatusOK, updated)
			case http.MethodDelete:
				if err := s.client.DeleteComment(creds, issueKey, commentID); err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				w.WriteHeader(http.StatusNoContent)
			default:
				writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
			}
			return
		}
		writeError(w, http.StatusBadRequest, "无效的评论接口路径")

	default:
		writeError(w, http.StatusNotFound, "未找到对应的任务接口")
	}
}

func (s *Server) handleWorklogsWeek(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	anchor := r.URL.Query().Get("weekStart")
	if anchor == "" {
		anchor = dateutil.TodayLocalDate()
	}
	settings, creds := s.activeCreds()
	summary, accountID, err := s.client.GetWeekWorklogs(creds, anchor, settings.DailyTargetHours, "")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if (accountID != "" && accountID != settings.AccountID) || settings.DisplayName == "" {
		saveIn := types.SaveSettingsInput{}
		if accountID != "" && accountID != settings.AccountID {
			acc := accountID
			saveIn.AccountID = &acc
		}
		if settings.DisplayName == "" {
			if resolvedID, name, avatar, mErr := s.client.ResolveMyself(creds); mErr == nil {
				if resolvedID != "" {
					saveIn.AccountID = &resolvedID
				}
				if name != "" {
					saveIn.DisplayName = &name
				}
				if avatar != "" {
					saveIn.AvatarURL = &avatar
				}
			}
		}
		if saveIn.AccountID != nil || saveIn.DisplayName != nil || saveIn.AvatarURL != nil {
			_, _ = s.store.SaveSettings(saveIn)
		}
	}
	s.notifyProgress(summary.TodayTotalSeconds, summary.TargetSecondsPerDay)
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleWorklogsCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	var input types.WorklogCreateInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "无效的工时参数")
		return
	}
	_, creds := s.activeCreds()
	created, err := s.client.CreateWorklog(creds, input)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.RefreshProgressAsync()
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleWorklogByID(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.URL.Path, "/api/worklogs/")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "无效的工时记录 ID")
		return
	}
	_, creds := s.activeCreds()
	switch r.Method {
	case http.MethodPut:
		var input types.WorklogUpdateInput
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "无效的更新参数")
			return
		}
		input.ID = id
		updated, err := s.client.UpdateWorklog(creds, input)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.RefreshProgressAsync()
		writeJSON(w, http.StatusOK, updated)
	case http.MethodDelete:
		if err := s.client.DeleteWorklog(creds, id); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.RefreshProgressAsync()
		w.WriteHeader(http.StatusNoContent)
	default:
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
	}
}

func (s *Server) handleReminderTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		return
	}
	settings := s.store.LoadSettings()
	target := int(settings.DailyTargetHours * 3600)
	today, err := s.FetchTodaySeconds()
	if err != nil {
		today = 0
	}
	remaining := target - today
	if remaining < 0 {
		remaining = 0
	}
	body := fmt.Sprintf("测试提醒：今日已达标（%s / %s），实际到点时不会打扰。", dateutil.FormatHoursFixed(today), dateutil.FormatHoursFixed(target))
	if remaining > 0 {
		body = fmt.Sprintf("测试提醒：今日已记 %s / %s，还差 %s。", dateutil.FormatHoursFixed(today), dateutil.FormatHoursFixed(target), dateutil.FormatHoursFixed(remaining))
	}
	if s.callbacks.OnNotify != nil {
		s.callbacks.OnNotify("Workdeck · 提醒测试", body)
	}
	w.WriteHeader(http.StatusNoContent)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return strings.TrimSpace(b)
}
