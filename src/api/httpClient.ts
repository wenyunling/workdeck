import type {
  DesktopApi,
  IssueScope,
  IssueWorklogsSummary,
  JiraAttachment,
  JiraAttachmentUploadResult,
  JiraComment,
  JiraCommentList,
  JiraCreateIssueInput,
  JiraCreateMeta,
  JiraIssue,
  JiraIssueDetail,
  JiraIssuePage,
  JiraSprintOption,
  JiraTransition,
  JiraTransitionField,
  JiraUpdateIssueInput,
  MCPStatus,
  SaveSettingsInput,
  SettingsView,
  TestConnectionResult,
  WeekSummary,
  WorklogCreateInput,
  WorklogItem,
  WorklogUpdateInput,
} from '../shared/types';

export class ApiError extends Error {
  status: number;
  code?: string;
  requiredEditFields?: JiraTransitionField[];
  myLoggedSeconds?: number;

  constructor(
    message: string,
    status: number,
    code?: string,
    requiredEditFields?: JiraTransitionField[],
    myLoggedSeconds?: number,
  ) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.requiredEditFields = requiredEditFields;
    this.myLoggedSeconds = myLoggedSeconds;
  }
}

async function requestJson<T>(url: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = {
    Accept: 'application/json',
  };
  if (init?.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  const res = await fetch(url, {
    ...init,
    headers: {
      ...headers,
      ...(init?.headers as Record<string, string> | undefined),
    },
  });

  if (res.status === 204) {
    return undefined as T;
  }

  let data: unknown = null;
  const text = await res.text();
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      if (!res.ok) {
        throw new ApiError(text, res.status);
      }
      return undefined as T;
    }
  }

  if (!res.ok) {
    const rec = data && typeof data === 'object' ? (data as Record<string, unknown>) : null;
    const msg =
      rec && typeof rec.error === 'string' ? rec.error : `请求失败（HTTP ${res.status}）`;
    const code = rec && typeof rec.code === 'string' ? rec.code : undefined;
    const requiredEditFields =
      rec && Array.isArray(rec.requiredEditFields)
        ? (rec.requiredEditFields as JiraTransitionField[])
        : undefined;
    const myLoggedSeconds =
      rec && typeof rec.myLoggedSeconds === 'number' && Number.isFinite(rec.myLoggedSeconds)
        ? rec.myLoggedSeconds
        : undefined;
    throw new ApiError(msg, res.status, code, requiredEditFields, myLoggedSeconds);
  }
  return data as T;
}

class EventHub {
  private source: EventSource | null = null;
  private listeners: Record<string, Set<() => void>> = {
    'focus-today': new Set(),
    'open-quick-log': new Set(),
    refresh: new Set(),
    'mcp-status': new Set(),
  };

  private ensureConnected(): void {
    if (this.source || typeof EventSource === 'undefined') return;
    const es = new EventSource('/api/events');
    for (const name of Object.keys(this.listeners)) {
      es.addEventListener(name, () => {
        for (const cb of this.listeners[name]) {
          try {
            cb();
          } catch {
            // keep other listeners running
          }
        }
      });
    }
    this.source = es;
  }

  subscribe(
    eventName: 'focus-today' | 'open-quick-log' | 'refresh' | 'mcp-status',
    callback: () => void,
  ): () => void {
    this.ensureConnected();
    const set = this.listeners[eventName];
    set.add(callback);
    return () => {
      set.delete(callback);
    };
  }
}

export function createHttpApi(): DesktopApi {
  const hub = new EventHub();

  return {
    getSettings: () => requestJson<SettingsView>('/api/settings'),
    saveSettings: (input: SaveSettingsInput) =>
      requestJson<SettingsView>('/api/settings', {
        method: 'PUT',
        body: JSON.stringify(input),
      }),
    testConnection: (input) =>
      requestJson<TestConnectionResult>('/api/connection/test', {
        method: 'POST',
        body: JSON.stringify(input ?? {}),
      }),
    searchIssues: (
      query = '',
      nextPageToken = null,
      scope: IssueScope = 'open',
      maxResults?: number,
    ) => {
      const params = new URLSearchParams();
      if (scope && scope !== 'open') params.set('scope', scope);
      if (query) params.set('query', query);
      if (nextPageToken) params.set('nextPageToken', nextPageToken);
      if (maxResults && maxResults > 0) params.set('maxResults', String(maxResults));
      const qs = params.toString();
      return requestJson<JiraIssuePage>(`/api/issues${qs ? `?${qs}` : ''}`);
    },
    getRecentIssues: () => requestJson<JiraIssue[]>('/api/issues/recent'),
    getIssueDetail: (issueKey: string) =>
      requestJson<JiraIssueDetail>(`/api/issues/${encodeURIComponent(issueKey)}`),
    getIssueWorklogs: (issueKey: string) =>
      requestJson<IssueWorklogsSummary>(`/api/issues/${encodeURIComponent(issueKey)}/worklogs`),
    getIssueTransitions: (issueKey: string) =>
      requestJson<JiraTransition[]>(`/api/issues/${encodeURIComponent(issueKey)}/transitions`),
    transitionIssue: (
      issueKey: string,
      transitionId: string,
      fields?: Record<string, unknown>,
      editFields?: Record<string, unknown>,
      meta?: { toStatus?: string; toStatusCategory?: string },
    ) => {
      const body: Record<string, unknown> = { transitionId };
      if (meta?.toStatus) body.toStatus = meta.toStatus;
      if (meta?.toStatusCategory) body.toStatusCategory = meta.toStatusCategory;
      if (fields && Object.keys(fields).length > 0) body.fields = fields;
      if (editFields && Object.keys(editFields).length > 0) body.editFields = editFields;
      return requestJson<JiraIssue>(`/api/issues/${encodeURIComponent(issueKey)}/transitions`, {
        method: 'POST',
        body: JSON.stringify(body),
      });
    },
    getIssueEditFields: (issueKey: string) =>
      requestJson<JiraTransitionField[]>(`/api/issues/${encodeURIComponent(issueKey)}/fields`),
    updateIssueFields: (issueKey: string, input: JiraUpdateIssueInput) =>
      requestJson<JiraIssue>(`/api/issues/${encodeURIComponent(issueKey)}/fields`, {
        method: 'PUT',
        body: JSON.stringify(input),
      }),
    getCreateMeta: (projectKey = '', issueTypeId = '') => {
      const params = new URLSearchParams();
      if (projectKey) params.set('projectKey', projectKey);
      if (issueTypeId) params.set('issueTypeId', issueTypeId);
      const qs = params.toString();
      return requestJson<JiraCreateMeta>(`/api/jira/createmeta${qs ? `?${qs}` : ''}`);
    },
    getRecommendedSprints: (projectKey = '', query = '') => {
      const params = new URLSearchParams();
      if (projectKey) params.set('projectKey', projectKey);
      if (query) params.set('query', query);
      const qs = params.toString();
      return requestJson<JiraSprintOption[]>(`/api/jira/sprints${qs ? `?${qs}` : ''}`);
    },
    createIssue: (input: JiraCreateIssueInput) =>
      requestJson<JiraIssue>('/api/issues', {
        method: 'POST',
        body: JSON.stringify(input),
      }),
    getMCPStatus: () => requestJson<MCPStatus>('/api/mcp/status'),
    toggleMCP: (enabled: boolean, port?: number) =>
      requestJson<MCPStatus>('/api/mcp/toggle', {
        method: 'POST',
        body: JSON.stringify(port ? { enabled, port } : { enabled }),
      }),
    syncMCPClients: () =>
      requestJson<MCPStatus>('/api/mcp/sync', {
        method: 'POST',
      }),
    getIssueComments: (issueKey: string) =>
      requestJson<JiraCommentList>(`/api/issues/${encodeURIComponent(issueKey)}/comments`),
    listIssueAttachments: (issueKey: string) =>
      requestJson<JiraAttachment[]>(`/api/issues/${encodeURIComponent(issueKey)}/attachments`),
    uploadIssueAttachment: async (issueKey: string, file: File): Promise<JiraAttachmentUploadResult> => {
      const form = new FormData();
      form.append('file', file, file.name || 'attachment');
      const res = await fetch(`/api/issues/${encodeURIComponent(issueKey)}/attachments`, {
        method: 'POST',
        body: form,
      });
      const text = await res.text();
      let data: unknown = null;
      if (text) {
        try {
          data = JSON.parse(text);
        } catch {
          // ignore parse error below
        }
      }
      if (!res.ok) {
        const msg =
          data && typeof data === 'object' && 'error' in data && typeof (data as { error?: unknown }).error === 'string'
            ? (data as { error: string }).error
            : `上传附件失败（HTTP ${res.status}）`;
        throw new Error(msg);
      }
      return data as JiraAttachmentUploadResult;
    },
    deleteIssueAttachment: (issueKey: string, attachmentId: string) =>
      requestJson<void>(
        `/api/issues/${encodeURIComponent(issueKey)}/attachments/${encodeURIComponent(attachmentId)}`,
        {
          method: 'DELETE',
        },
      ),
    createIssueComment: (issueKey: string, body: string, bodyAdf?: unknown) =>
      requestJson<JiraComment>(`/api/issues/${encodeURIComponent(issueKey)}/comments`, {
        method: 'POST',
        body: JSON.stringify(bodyAdf !== undefined ? { body, bodyAdf } : { body }),
      }),
    updateIssueComment: (issueKey: string, commentId: string, body: string, bodyAdf?: unknown) =>
      requestJson<JiraComment>(
        `/api/issues/${encodeURIComponent(issueKey)}/comments/${encodeURIComponent(commentId)}`,
        {
          method: 'PUT',
          body: JSON.stringify(bodyAdf !== undefined ? { body, bodyAdf } : { body }),
        },
      ),
    deleteIssueComment: (issueKey: string, commentId: string) =>
      requestJson<void>(
        `/api/issues/${encodeURIComponent(issueKey)}/comments/${encodeURIComponent(commentId)}`,
        {
          method: 'DELETE',
        },
      ),
    getWeekWorklogs: (weekStart: string) => {
      const params = new URLSearchParams({ weekStart });
      return requestJson<WeekSummary>(`/api/worklogs/week?${params.toString()}`);
    },
    createWorklog: (input: WorklogCreateInput) =>
      requestJson<WorklogItem>('/api/worklogs', {
        method: 'POST',
        body: JSON.stringify(input),
      }),
    updateWorklog: (input: WorklogUpdateInput) =>
      requestJson<WorklogItem>(`/api/worklogs/${encodeURIComponent(String(input.id))}`, {
        method: 'PUT',
        body: JSON.stringify(input),
      }),
    deleteWorklog: (id: number) =>
      requestJson<void>(`/api/worklogs/${encodeURIComponent(String(id))}`, {
        method: 'DELETE',
      }),
    sendTestReminder: () =>
      requestJson<void>('/api/reminder/test', {
        method: 'POST',
      }),
    onFocusToday: (cb) => hub.subscribe('focus-today', cb),
    onOpenQuickLog: (cb) => hub.subscribe('open-quick-log', cb),
    onRefreshRequested: (cb) => hub.subscribe('refresh', cb),
    onMCPStatusChanged: (cb) => hub.subscribe('mcp-status', cb),
  };
}
