export type IssueScope = 'open' | 'all' | 'epics';

export interface JiraIssue {
  id: string;
  key: string;
  summary: string;
  status: string;
  statusCategory?: string;
  updated?: string;
  issueType?: string;
  isEpic?: boolean;
  epicKey?: string;
  epicSummary?: string;
  sprintId?: number;
  sprintName?: string;
  isActiveSprint?: boolean;
  originalEstimateSeconds?: number;
  timeSpentSeconds?: number;
  lastLoggedDate?: string;
  hintLabel?: string;
}

export interface JiraIssuePage {
  issues: JiraIssue[];
  nextPageToken: string | null;
}

export interface JiraFieldOption {
  id?: string;
  name?: string;
  value?: string;
}

export interface JiraTransitionField {
  key: string;
  name: string;
  required: boolean;
  schemaType: string;
  schemaItems?: string;
  schemaCustom?: string;
  allowedValues?: JiraFieldOption[];
  defaultValue?: unknown;
  currentValue?: unknown;
}

export interface JiraTransition {
  id: string;
  name: string;
  toStatus: string;
  toStatusCategory?: string;
  hasScreen?: boolean;
  fields?: JiraTransitionField[];
}

export interface JiraProject {
  id: string;
  key: string;
  name: string;
}

export interface JiraIssueType {
  id: string;
  name: string;
  description?: string;
  subtask?: boolean;
  hierarchyLevel?: number;
}

export interface JiraSprintOption {
  id: number;
  name: string;
  state: string;
  boardId?: number;
  recommended?: boolean;
  matchReason?: string;
}

export interface JiraCreateMeta {
  projectKey: string;
  issueTypeId: string;
  projects: JiraProject[];
  issueTypes: JiraIssueType[];
  requiredFields: JiraTransitionField[];
  sprintFieldId?: string;
  supportsEpic: boolean;
  supportsSprint: boolean;
}

export interface JiraCreateIssueInput {
  projectKey: string;
  issueTypeId?: string;
  issueTypeName?: string;
  summary: string;
  description?: string;
  descriptionAdf?: unknown;
  assignToMe?: boolean;
  epicKey?: string;
  sprintId?: number;
  originalEstimateHours?: number;
  fields?: Record<string, unknown>;
}

export interface IssueWorklogsSummary {
  issueKey: string;
  issueId: number;
  myTotalSeconds: number;
  myCount: number;
  allTotalSeconds: number;
  allCount: number;
  originalEstimateSeconds?: number;
  items: WorklogItem[];
}

export interface JiraUpdateIssueInput {
  summary?: string;
  fields?: Record<string, unknown>;
  epicKey?: string; // "" clears parent
  sprintId?: number; // 0 moves to backlog
  originalEstimateHours?: number; // <= 0 clears estimate
}

export interface JiraIssueDetail extends JiraIssue {
  description?: string;
  fields?: Record<string, unknown>;
  editFields?: JiraTransitionField[];
}

export interface MCPClientSyncResult {
  name: string;
  path: string;
  status: 'synced' | 'removed' | 'error';
  error?: string;
}

export interface MCPConnectedClient {
  name: string;
  rawName?: string;
  version?: string;
  connectedAt?: string;
  lastSeenAt?: string;
  sessions?: number;
}

export interface MCPStatus {
  enabled: boolean;
  running: boolean;
  port: number;
  endpoint: string;
  error?: string;
  syncedClients?: MCPClientSyncResult[];
  connectedClients?: MCPConnectedClient[];
}

export interface JiraAttachment {
  id: string;
  filename: string;
  mimeType: string;
  size: number;
  created?: string;
  authorName?: string;
  authorAccountId?: string;
  contentUrl: string;
}

export interface JiraAttachmentUploadResult {
  attachmentId: string;
  mediaId: string;
  filename: string;
  mimeType: string;
  size: number;
  previewUrl: string;
}

export interface JiraComment {
  id: string;
  authorAccountId: string;
  authorName: string;
  body: string;
  bodyAdf?: unknown;
  created: string;
  updated: string;
  hasRichContent?: boolean;
}

export interface JiraCommentList {
  comments: JiraComment[];
  total: number;
  currentAccountId?: string;
  mediaUrlMap?: Record<string, string>;
}

export interface WorklogItem {
  id: number;
  issueId: number;
  issueKey: string;
  issueSummary: string;
  issueType?: string;
  isEpic?: boolean;
  sprintName?: string;
  isActiveSprint?: boolean;
  startDate: string;
  startTime: string;
  timeSpentSeconds: number;
  description: string;
}

export interface DaySummary {
  date: string;
  weekday: number; // 1 = Mon, 7 = Sun
  totalSeconds: number;
  isWorkday: boolean;
  isHoliday?: boolean;
  isMakeupWorkday?: boolean;
  holidayName?: string;
  items: WorklogItem[];
}

export interface WeekSummary {
  weekStart: string;
  weekEnd: string;
  targetSecondsPerDay: number;
  weekTotalSeconds: number;
  workdayCount: number;
  weekTargetSeconds: number;
  todayDate: string;
  todayTotalSeconds: number;
  days: DaySummary[];
}

export interface TempoSettings {
  jiraUrl: string;
  jiraEmail: string;
  accountId: string;
  displayName: string;
  avatarUrl: string;
  dailyTargetHours: number;
  overtimeTargetHours: number;
  reminderEnabled: boolean;
  reminderTimes: string[];
  workdaysOnly: boolean;
  autoLaunch: boolean;
  pinnedIssues: JiraIssue[];
  mcpEnabled?: boolean;
  mcpPort?: number;
  lastCreateProjectKey?: string;
  lastCreateIssueTypeId?: string;
}

export interface SettingsView extends TempoSettings {
  hasJiraToken: boolean;
  hasTempoToken: boolean;
}

export interface SaveSettingsInput extends Partial<TempoSettings> {
  jiraToken?: string;
  tempoToken?: string;
  clearTokens?: boolean;
}

export interface WorklogCreateInput {
  issueKeyOrId: string;
  issueId?: number;
  startDate: string;
  startTime?: string;
  timeSpentSeconds: number;
  description: string;
}

export interface WorklogUpdateInput {
  id: number;
  startDate: string;
  startTime?: string;
  timeSpentSeconds: number;
  description: string;
}

export interface TestConnectionResult {
  ok: boolean;
  accountId?: string;
  displayName?: string;
  avatarUrl?: string;
  jiraOk: boolean;
  tempoOk: boolean;
  message: string;
}

export interface DesktopApi {
  getSettings(): Promise<SettingsView>;
  saveSettings(input: SaveSettingsInput): Promise<SettingsView>;
  testConnection(input?: {
    jiraUrl?: string;
    jiraEmail?: string;
    jiraToken?: string;
    tempoToken?: string;
  }): Promise<TestConnectionResult>;
  searchIssues(
    query?: string,
    nextPageToken?: string | null,
    scope?: IssueScope,
    maxResults?: number,
  ): Promise<JiraIssuePage>;
  getRecentIssues(): Promise<JiraIssue[]>;
  getIssueDetail(issueKey: string): Promise<JiraIssueDetail>;
  getIssueWorklogs(issueKey: string): Promise<IssueWorklogsSummary>;
  getIssueTransitions(issueKey: string): Promise<JiraTransition[]>;
  transitionIssue(
    issueKey: string,
    transitionId: string,
    fields?: Record<string, unknown>,
    editFields?: Record<string, unknown>,
    meta?: { toStatus?: string; toStatusCategory?: string },
  ): Promise<JiraIssue>;
  getIssueEditFields(issueKey: string): Promise<JiraTransitionField[]>;
  updateIssueFields(issueKey: string, input: JiraUpdateIssueInput): Promise<JiraIssue>;
  getCreateMeta(projectKey?: string, issueTypeId?: string): Promise<JiraCreateMeta>;
  getRecommendedSprints(projectKey?: string, query?: string): Promise<JiraSprintOption[]>;
  createIssue(input: JiraCreateIssueInput): Promise<JiraIssue>;
  getMCPStatus(): Promise<MCPStatus>;
  toggleMCP(enabled: boolean, port?: number): Promise<MCPStatus>;
  syncMCPClients(): Promise<MCPStatus>;
  getIssueComments(issueKey: string): Promise<JiraCommentList>;
  listIssueAttachments(issueKey: string): Promise<JiraAttachment[]>;
  uploadIssueAttachment(issueKey: string, file: File): Promise<JiraAttachmentUploadResult>;
  deleteIssueAttachment(issueKey: string, attachmentId: string): Promise<void>;
  createIssueComment(issueKey: string, body: string, bodyAdf?: unknown): Promise<JiraComment>;
  updateIssueComment(
    issueKey: string,
    commentId: string,
    body: string,
    bodyAdf?: unknown,
  ): Promise<JiraComment>;
  deleteIssueComment(issueKey: string, commentId: string): Promise<void>;
  getWeekWorklogs(weekStart: string): Promise<WeekSummary>;
  createWorklog(input: WorklogCreateInput): Promise<WorklogItem>;
  updateWorklog(input: WorklogUpdateInput): Promise<WorklogItem>;
  deleteWorklog(id: number): Promise<void>;
  sendTestReminder(): Promise<void>;
  onFocusToday(callback: () => void): () => void;
  onOpenQuickLog(callback: () => void): () => void;
  onRefreshRequested(callback: () => void): () => void;
  onMCPStatusChanged(callback: () => void): () => void;
}
