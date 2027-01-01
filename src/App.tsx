import { useCallback, useEffect, useRef, useState } from 'react';
import { getDesktopApi } from './api/client';
import { ApiError } from './api/httpClient';
import { getTodayLocalDate, getWeekBounds, shiftWeek } from './shared/dateUtils';
import type {
  IssueScope,
  JiraCreateIssueInput,
  JiraIssue,
  JiraTransition,
  MCPStatus,
  SaveSettingsInput,
  SettingsView as SettingsData,
  WeekSummary,
  WorklogItem,
} from './shared/types';
import { Sidebar, type NavTab } from './components/Sidebar';
import { OverviewView } from './components/OverviewView';
import { TasksView, type EpicFilter, type TaskFilter, type TaskView } from './components/TasksView';
import { SettingsView } from './components/SettingsView';
import { LogWorkModal, type LogWorkModalState } from './components/LogWorkModal';
import { IssueCommentsModal } from './components/IssueCommentsModal';
import { TransitionFieldsModal } from './components/TransitionFieldsModal';
import { CreateIssueModal } from './components/CreateIssueModal';

interface ToastState {
  id: number;
  message: string;
  tone: 'ok' | 'error';
}

interface PendingTransitionState {
  issueKey: string;
  issue?: JiraIssue;
  transition: JiraTransition;
  mode: 'transition' | 'edit' | 'edit-only';
  hintMessage?: string;
  myLoggedSeconds?: number;
}

const ALL_SCOPE_PAGE_SIZE = 10;

const DEFAULT_SETTINGS_FALLBACK: SettingsData = {
  jiraUrl: '',
  jiraEmail: '',
  accountId: '',
  displayName: '',
  avatarUrl: '',
  dailyTargetHours: 7.5,
  overtimeTargetHours: 8.5,
  reminderEnabled: true,
  reminderTimes: ['17:30', '18:30'],
  workdaysOnly: true,
  autoLaunch: false,
  pinnedIssues: [],
  hasJiraToken: false,
  hasTempoToken: false,
};

function resolveSelectedDateForWeek(targetWeekStart: string, preferredDate?: string): string {
  const bounds = getWeekBounds(targetWeekStart);
  if (preferredDate && preferredDate >= bounds.weekStart && preferredDate <= bounds.weekEnd) {
    return preferredDate;
  }
  const today = getTodayLocalDate();
  return today >= bounds.weekStart && today <= bounds.weekEnd ? today : bounds.weekStart;
}

function mergeIssueMetadata(it: JiraIssue, updated: JiraIssue): JiraIssue {
  return {
    ...it,
    summary: updated.summary || it.summary,
    status: updated.status,
    statusCategory: updated.statusCategory,
    updated: updated.updated,
    epicKey: updated.epicKey,
    epicSummary: updated.epicSummary,
    sprintId: updated.sprintId,
    sprintName: updated.sprintName,
    isActiveSprint: updated.isActiveSprint,
    originalEstimateSeconds: updated.originalEstimateSeconds,
    timeSpentSeconds: updated.timeSpentSeconds,
  };
}

function patchIssueData(list: JiraIssue[], updated: JiraIssue): JiraIssue[] {
  const upperKey = updated.key.toUpperCase();
  return list.map((it) => (it.key.toUpperCase() === upperKey ? mergeIssueMetadata(it, updated) : it));
}

export function App() {
  const apiRef = useRef(getDesktopApi());
  const api = apiRef.current;

  const [activeTab, setActiveTab] = useState<NavTab>('overview');
  const [settings, setSettings] = useState<SettingsData>(DEFAULT_SETTINGS_FALLBACK);

  const initialToday = getTodayLocalDate();
  const [weekStart, setWeekStart] = useState(() => getWeekBounds(initialToday).weekStart);
  const [selectedDate, setSelectedDate] = useState(initialToday);

  const [weekSummary, setWeekSummary] = useState<WeekSummary | null>(null);
  const [weekLoading, setWeekLoading] = useState(true);
  const [weekRefreshing, setWeekRefreshing] = useState(false);
  const [weekError, setWeekError] = useState<string | null>(null);

  const weekCacheRef = useRef<Map<string, WeekSummary>>(new Map());
  const weekReqSeqRef = useRef(0);
  const weekSummaryRef = useRef<WeekSummary | null>(null);
  weekSummaryRef.current = weekSummary;
  const displayNameRef = useRef(settings.displayName);
  displayNameRef.current = settings.displayName;

  // Task views state (decoupled primary view + independent per-view filters)
  const [activeTaskView, setActiveTaskView] = useState<TaskView>('tasks');
  const [taskFilter, setTaskFilter] = useState<TaskFilter>('open');
  const [epicFilter, setEpicFilter] = useState<EpicFilter>('all');

  const [issues, setIssues] = useState<JiraIssue[]>([]);
  const [unfilteredOpenIssues, setUnfilteredOpenIssues] = useState<JiraIssue[]>([]);
  const [issuesLoading, setIssuesLoading] = useState(false);
  const [issuesError, setIssuesError] = useState<string | null>(null);

  const [allIssues, setAllIssues] = useState<JiraIssue[]>([]);
  const [allNextPageToken, setAllNextPageToken] = useState<string | null>(null);
  const [allLoading, setAllLoading] = useState(false);
  const [allLoadingMore, setAllLoadingMore] = useState(false);
  const [allError, setAllError] = useState<string | null>(null);

  const [epicIssues, setEpicIssues] = useState<JiraIssue[]>([]);
  const [epicLoading, setEpicLoading] = useState(false);
  const [epicError, setEpicError] = useState<string | null>(null);

  const [recentIssues, setRecentIssues] = useState<JiraIssue[]>([]);

  const [modalState, setModalState] = useState<LogWorkModalState | null>(null);
  const [createIssueOpen, setCreateIssueOpen] = useState(false);
  const [commentModalIssue, setCommentModalIssue] = useState<JiraIssue | null>(null);
  const [pendingTransition, setPendingTransition] = useState<PendingTransitionState | null>(null);
  const [mcpStatus, setMcpStatus] = useState<MCPStatus | null>(null);
  const [worklogsRefreshKey, setWorklogsRefreshKey] = useState(0);

  const [toast, setToast] = useState<ToastState | null>(null);
  const toastTimerRef = useRef<number | null>(null);

  const showToast = useCallback((message: string, tone: 'ok' | 'error' = 'ok') => {
    if (toastTimerRef.current) window.clearTimeout(toastTimerRef.current);
    setToast({ id: Date.now(), message, tone });
    toastTimerRef.current = window.setTimeout(() => setToast(null), 2400);
  }, []);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current) window.clearTimeout(toastTimerRef.current);
    };
  }, []);

  const loadSettings = useCallback(async () => {
    try {
      const data = await api.getSettings();
      setSettings(data);
    } catch (err) {
      showToast(err instanceof Error ? err.message : '加载设置失败', 'error');
    }
  }, [api, showToast]);

  const loadMCPStatus = useCallback(async () => {
    try {
      const st = await api.getMCPStatus();
      setMcpStatus(st);
    } catch {
      // ignore if unavailable
    }
  }, [api]);

  const prefetchPrevWeek = useCallback(
    (anchorWeekStart: string) => {
      const prevWeekStart = shiftWeek(anchorWeekStart, -1);
      if (weekCacheRef.current.has(prevWeekStart)) return;
      api
        .getWeekWorklogs(prevWeekStart)
        .then((summary) => {
          weekCacheRef.current.set(prevWeekStart, summary);
        })
        .catch(() => {
          // silent background prefetch
        });
    },
    [api],
  );

  const loadWeek = useCallback(
    async (
      targetWeekStart: string,
      options?: { silent?: boolean; nextSelectedDate?: string; switchWeek?: boolean },
    ) => {
      const reqSeq = ++weekReqSeqRef.current;
      const shouldSilent = Boolean(options?.silent || weekSummaryRef.current);

      if (shouldSilent) {
        setWeekRefreshing(true);
      } else {
        setWeekLoading(true);
      }
      setWeekError(null);

      try {
        const summary = await api.getWeekWorklogs(targetWeekStart);
        weekCacheRef.current.set(targetWeekStart, summary);
        if (reqSeq !== weekReqSeqRef.current) return;

        if (options?.switchWeek) {
          setWeekStart(targetWeekStart);
          setSelectedDate(resolveSelectedDateForWeek(targetWeekStart, options.nextSelectedDate));
        } else if (options?.nextSelectedDate) {
          setSelectedDate(options.nextSelectedDate);
        }
        setWeekSummary(summary);
        if (!displayNameRef.current) {
          void loadSettings();
        }
        prefetchPrevWeek(targetWeekStart);
      } catch (err) {
        if (reqSeq !== weekReqSeqRef.current) return;
        setWeekError(err instanceof Error ? err.message : '无法加载工时数据');
      } finally {
        if (reqSeq === weekReqSeqRef.current) {
          setWeekLoading(false);
          setWeekRefreshing(false);
        }
      }
    },
    [api, loadSettings, prefetchPrevWeek],
  );

  const navigateToWeek = useCallback(
    (targetWeekStart: string, preferredDate?: string) => {
      const cached = weekCacheRef.current.get(targetWeekStart);
      if (cached) {
        setWeekStart(targetWeekStart);
        setWeekSummary(cached);
        setSelectedDate(resolveSelectedDateForWeek(targetWeekStart, preferredDate));
        setWeekError(null);
        void loadWeek(targetWeekStart, { silent: true });
      } else {
        void loadWeek(targetWeekStart, {
          silent: true,
          switchWeek: true,
          nextSelectedDate: preferredDate,
        });
      }
    },
    [loadWeek],
  );

  const loadIssuesByScope = useCallback(
    async (query = '', scope: IssueScope = 'open') => {
      if (scope === 'all') {
        setAllLoading(true);
        setAllError(null);
        try {
          const page = await api.searchIssues(query, null, 'all', ALL_SCOPE_PAGE_SIZE);
          setAllIssues(page.issues);
          setAllNextPageToken(page.nextPageToken);
        } catch (err) {
          setAllError(err instanceof Error ? err.message : '无法加载全部任务');
        } finally {
          setAllLoading(false);
        }
        return;
      }

      if (scope === 'epics') {
        setEpicLoading(true);
        setEpicError(null);
        try {
          const page = await api.searchIssues(query, null, 'epics');
          setEpicIssues(page.issues);
        } catch (err) {
          setEpicError(err instanceof Error ? err.message : '无法加载 Epic 列表');
        } finally {
          setEpicLoading(false);
        }
        return;
      }

      setIssuesLoading(true);
      setIssuesError(null);
      try {
        const page = await api.searchIssues(query, null, 'open');
        setIssues(page.issues);
        if (!query.trim()) {
          setUnfilteredOpenIssues(page.issues);
        }
      } catch (err) {
        setIssuesError(err instanceof Error ? err.message : '无法加载 Jira 任务列表');
      } finally {
        setIssuesLoading(false);
      }
    },
    [api],
  );

  const handleLoadMoreAll = useCallback(
    async (query = '') => {
      if (!allNextPageToken || allLoadingMore) return;
      setAllLoadingMore(true);
      setAllError(null);
      try {
        const page = await api.searchIssues(query, allNextPageToken, 'all', ALL_SCOPE_PAGE_SIZE);
        setAllIssues((prev) => {
          const existingKeys = new Set(prev.map((i) => i.key.toUpperCase()));
          const additions = page.issues.filter((i) => !existingKeys.has(i.key.toUpperCase()));
          return [...prev, ...additions];
        });
        setAllNextPageToken(page.nextPageToken);
      } catch (err) {
        setAllError(err instanceof Error ? err.message : '加载更多任务失败');
      } finally {
        setAllLoadingMore(false);
      }
    },
    [allLoadingMore, allNextPageToken, api],
  );

  const loadRecentIssues = useCallback(async () => {
    try {
      const list = await api.getRecentIssues();
      setRecentIssues(list);
    } catch {
      // silent fallback
    }
  }, [api]);

  // Initial load
  useEffect(() => {
    void loadSettings();
    void loadMCPStatus();
    void loadWeek(weekStart);
    void loadIssuesByScope('', 'open');
    void loadIssuesByScope('', 'epics');
    void loadRecentIssues();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const openQuickLog = useCallback(
    (date?: string, suggestedHours?: number) => {
      setModalState({
        mode: 'create',
        initialDate: date ?? selectedDate,
        initialHours: suggestedHours,
      });
    },
    [selectedDate],
  );

  const jumpToToday = useCallback(() => {
    const today = getTodayLocalDate();
    const todayWeekStart = getWeekBounds(today).weekStart;
    if (todayWeekStart !== weekStart) {
      navigateToWeek(todayWeekStart, today);
    } else {
      setSelectedDate(today);
      void loadWeek(todayWeekStart, { silent: true });
    }
    setActiveTab('overview');
  }, [loadWeek, navigateToWeek, weekStart]);

  // Refresh MCP live connections when entering Settings tab (prunes idle sessions)
  useEffect(() => {
    if (activeTab === 'settings') {
      void loadMCPStatus();
    }
  }, [activeTab, loadMCPStatus]);

  // Go/SSE tray event listeners
  useEffect(() => {
    const unsubToday = api.onFocusToday(() => {
      jumpToToday();
    });
    const unsubQuickLog = api.onOpenQuickLog(() => {
      openQuickLog(getTodayLocalDate());
    });
    const unsubRefresh = api.onRefreshRequested(() => {
      void loadWeek(weekStart, { silent: true });
      void loadIssuesByScope('', 'open');
      void loadRecentIssues();
    });
    const unsubMCPStatus = api.onMCPStatusChanged(() => {
      void loadMCPStatus();
    });
    return () => {
      unsubToday();
      unsubQuickLog();
      unsubRefresh();
      unsubMCPStatus();
    };
  }, [
    api,
    jumpToToday,
    loadIssuesByScope,
    loadMCPStatus,
    loadRecentIssues,
    loadWeek,
    openQuickLog,
    weekStart,
  ]);

  // Global keyboard shortcut: Cmd/Ctrl + N opens quick log modal
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'n' && !e.shiftKey && !e.altKey) {
        e.preventDefault();
        openQuickLog(selectedDate);
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [openQuickLog, selectedDate]);

  const handleShiftWeek = (deltaWeeks: number) => {
    const nextWeekStart = shiftWeek(weekStart, deltaWeeks);
    navigateToWeek(nextWeekStart);
  };

  const handleCreateWorklog = async (payload: {
    issueKeyOrId: string;
    issueId?: number;
    startDate: string;
    startTime?: string;
    timeSpentSeconds: number;
    description: string;
  }) => {
    await api.createWorklog(payload);
    const targetBounds = getWeekBounds(payload.startDate);
    weekCacheRef.current.delete(targetBounds.weekStart);
    const todayWeekStart = getWeekBounds(getTodayLocalDate()).weekStart;
    if (todayWeekStart !== targetBounds.weekStart) {
      weekCacheRef.current.delete(todayWeekStart);
    }
    if (targetBounds.weekStart !== weekStart) {
      await loadWeek(targetBounds.weekStart, {
        silent: true,
        switchWeek: true,
        nextSelectedDate: payload.startDate,
      });
    } else {
      setSelectedDate(payload.startDate);
      await loadWeek(weekStart, { silent: true });
    }
    setWorklogsRefreshKey((k) => k + 1);
    void loadRecentIssues();
    showToast('已记录工时');
  };

  const handleUpdateWorklog = async (payload: {
    id: number;
    startDate: string;
    startTime?: string;
    timeSpentSeconds: number;
    description: string;
  }) => {
    await api.updateWorklog(payload);
    const targetBounds = getWeekBounds(payload.startDate);
    weekCacheRef.current.delete(weekStart);
    weekCacheRef.current.delete(targetBounds.weekStart);
    if (targetBounds.weekStart !== weekStart) {
      await loadWeek(targetBounds.weekStart, {
        silent: true,
        switchWeek: true,
        nextSelectedDate: payload.startDate,
      });
    } else {
      setSelectedDate(payload.startDate);
      await loadWeek(weekStart, { silent: true });
    }
    setWorklogsRefreshKey((k) => k + 1);
    showToast('已更新工时记录');
  };

  const handleDeleteWorklog = async (id: number) => {
    try {
      await api.deleteWorklog(id);
      weekCacheRef.current.delete(weekStart);
      await loadWeek(weekStart, { silent: true });
      setWorklogsRefreshKey((k) => k + 1);
      void loadRecentIssues();
      showToast('已删除工时记录');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '删除失败', 'error');
    }
  };

  const handleTogglePin = async (issue: JiraIssue) => {
    const exists = settings.pinnedIssues.some(
      (p) => p.key.toUpperCase() === issue.key.toUpperCase(),
    );
    const nextPinned = exists
      ? settings.pinnedIssues.filter((p) => p.key.toUpperCase() !== issue.key.toUpperCase())
      : [issue, ...settings.pinnedIssues];

    setSettings((prev) => ({ ...prev, pinnedIssues: nextPinned }));
    try {
      const saved = await api.saveSettings({ pinnedIssues: nextPinned });
      setSettings(saved);
    } catch (err) {
      setSettings((prev) => ({ ...prev, pinnedIssues: settings.pinnedIssues }));
      showToast(err instanceof Error ? err.message : '更新置顶状态失败', 'error');
    }
  };

  const handleSaveSettings = async (input: SaveSettingsInput): Promise<SettingsData> => {
    const saved = await api.saveSettings(input);
    setSettings(saved);
    weekCacheRef.current.clear();
    await loadWeek(weekStart, { silent: true });
    await loadIssuesByScope('', 'open');
    void loadIssuesByScope('', 'epics');
    void loadRecentIssues();
    return saved;
  };

  const handleSendTestReminder = async () => {
    try {
      await api.sendTestReminder();
      showToast('已发送测试提醒');
    } catch (err) {
      showToast(err instanceof Error ? err.message : '发送测试提醒失败', 'error');
    }
  };

  const handleSearchEpics = useCallback(
    (q: string) => api.searchIssues(q, null, 'epics', 30).then((p) => p.issues),
    [api],
  );

  const handleLoadTransitions = useCallback(
    (issueKey: string) => api.getIssueTransitions(issueKey),
    [api],
  );

  const syncIssueAcrossLists = useCallback(
    (updated: JiraIssue, persistPinned = true) => {
      const upperKey = updated.key.toUpperCase();
      setIssues((prev) => patchIssueData(prev, updated));
      setUnfilteredOpenIssues((prev) => patchIssueData(prev, updated));
      setAllIssues((prev) => patchIssueData(prev, updated));
      setEpicIssues((prev) => patchIssueData(prev, updated));
      setRecentIssues((prev) => patchIssueData(prev, updated));

      setCommentModalIssue((prev) =>
        prev && prev.key.toUpperCase() === upperKey ? mergeIssueMetadata(prev, updated) : prev,
      );

      if (persistPinned && settings.pinnedIssues.some((p) => p.key.toUpperCase() === upperKey)) {
        const nextPinned = patchIssueData(settings.pinnedIssues, updated);
        setSettings((prev) => ({ ...prev, pinnedIssues: nextPinned }));
        void api
          .saveSettings({ pinnedIssues: nextPinned })
          .then((saved) => setSettings(saved))
          .catch(() => {
            // keep local optimistic metadata update
          });
      }
    },
    [api, settings.pinnedIssues],
  );

  const executeTransition = useCallback(
    async (
      issueKey: string,
      transitionId: string,
      fields?: Record<string, unknown>,
      editFields?: Record<string, unknown>,
      meta?: { toStatus?: string; toStatusCategory?: string },
    ) => {
      const updated = await api.transitionIssue(issueKey, transitionId, fields, editFields, meta);
      syncIssueAcrossLists(updated);
      showToast(`${issueKey} 状态已切至「${updated.status}」`);
    },
    [api, showToast, syncIssueAcrossLists],
  );

  const handleTransitionSelect = useCallback(
    async (issueKey: string, transition: JiraTransition) => {
      const meta = {
        toStatus: transition.toStatus,
        toStatusCategory: transition.toStatusCategory,
      };
      if (transition.fields && transition.fields.length > 0) {
        setPendingTransition({ issueKey, transition, mode: 'transition' });
        return;
      }
      try {
        await executeTransition(issueKey, transition.id, undefined, undefined, meta);
      } catch (err) {
        if (
          err instanceof ApiError &&
          err.code === 'FIELDS_REQUIRED' &&
          err.requiredEditFields &&
          err.requiredEditFields.length > 0
        ) {
          const req = err.requiredEditFields;
          const isStandardDonePrecheck = req.every((f) => {
            if (f.key === 'timetracking' || f.schemaType === 'estimate') return true;
            const ln = f.name.trim().toLowerCase();
            return ln === '任务类型' || ln === 'task' || ln === 'task type';
          });
          setPendingTransition({
            issueKey,
            mode: 'edit',
            myLoggedSeconds: err.myLoggedSeconds,
            hintMessage: isStandardDonePrecheck
              ? undefined
              : req.length === 1
                ? `需填写「${req[0].name}」`
                : '需补全以下字段',
            transition: {
              ...transition,
              fields: req,
            },
          });
          return;
        }
        showToast(err instanceof Error ? err.message : '切换状态失败', 'error');
        throw err;
      }
    },
    [executeTransition, showToast],
  );

  const handleOpenEditFields = useCallback(
    async (issue: JiraIssue) => {
      try {
        const [detail, wlSummary] = await Promise.all([
          api.getIssueDetail(issue.key),
          api.getIssueWorklogs(issue.key).catch(() => null),
        ]);
        syncIssueAcrossLists(detail, false);
        const fields = detail.editFields ?? [];
        setPendingTransition({
          issueKey: detail.key,
          issue: detail,
          myLoggedSeconds: wlSummary?.myTotalSeconds,
          mode: 'edit-only',
          transition: {
            id: '__edit__',
            name: '编辑字段',
            toStatus: detail.status,
            toStatusCategory: detail.statusCategory,
            fields,
          },
        });
      } catch (err) {
        showToast(err instanceof Error ? err.message : '获取可编辑字段失败', 'error');
      }
    },
    [api, showToast, syncIssueAcrossLists],
  );

  const handleCreateIssue = useCallback(
    async (input: JiraCreateIssueInput) => {
      const created = await api.createIssue(input);
      setIssues((prev) => [created, ...prev.filter((i) => i.key !== created.key)]);
      setUnfilteredOpenIssues((prev) => [created, ...prev.filter((i) => i.key !== created.key)]);
      setAllIssues((prev) => [created, ...prev.filter((i) => i.key !== created.key)]);
      void loadSettings();
      showToast(`已创建 ${created.key}`);
    },
    [api, loadSettings, showToast],
  );

  const handleToggleMCP = useCallback(
    async (enabled: boolean) => {
      const st = await api.toggleMCP(enabled);
      setMcpStatus(st);
      setSettings((prev) => ({ ...prev, mcpEnabled: st.enabled, mcpPort: st.port }));
      if (enabled && st.running) {
        showToast('已开启本地 MCP 服务');
      } else if (!enabled) {
        showToast('已关闭本地 MCP 服务');
      } else if (st.error) {
        showToast(st.error, 'error');
      }
      return st;
    },
    [api, showToast],
  );

  const handleSyncMCP = useCallback(async () => {
    const st = await api.syncMCPClients();
    setMcpStatus(st);
    const syncedCount = (st.syncedClients ?? []).filter((c) => c.status === 'synced').length;
    showToast(syncedCount > 0 ? `已同步 ${syncedCount} 个 AI 客户端` : '已完成配置同步');
    return st;
  }, [api, showToast]);

  const getDayTotalSeconds = useCallback(
    (date: string): number => {
      const targetWeekStart = getWeekBounds(date).weekStart;
      const summary =
        weekSummary?.weekStart === targetWeekStart
          ? weekSummary
          : weekCacheRef.current.get(targetWeekStart);
      return summary?.days.find((d) => d.date === date)?.totalSeconds ?? 0;
    },
    [weekSummary],
  );

  const targetSecondsPerDay =
    weekSummary?.targetSecondsPerDay ?? Math.round(settings.dailyTargetHours * 3600);
  const overtimeTargetSeconds = Math.round((settings.overtimeTargetHours || 8.5) * 3600);

  return (
    <div className="h-screen w-screen overflow-hidden flex bg-[#F5F5F3] text-[#18181B]">
      {/* Left Navigation Rail */}
      <Sidebar
        activeTab={activeTab}
        onSelectTab={setActiveTab}
        onOpenQuickLog={() => openQuickLog(selectedDate)}
        todayTotalSeconds={weekSummary?.todayTotalSeconds ?? 0}
        targetSecondsPerDay={targetSecondsPerDay}
        displayName={settings.displayName}
        jiraEmail={settings.jiraEmail}
        isConfigured={Boolean(
          settings.jiraUrl && settings.jiraEmail && settings.hasJiraToken && settings.hasTempoToken,
        )}
      />

      {/* Main Content Area */}
      <main className="flex-1 min-w-0 h-full overflow-hidden">
        {activeTab === 'overview' && (
          <OverviewView
            weekSummary={weekSummary}
            selectedDate={selectedDate}
            loading={weekLoading}
            refreshing={weekRefreshing}
            error={weekError}
            onSelectDate={setSelectedDate}
            onShiftWeek={handleShiftWeek}
            onJumpToday={jumpToToday}
            onRefresh={() => void loadWeek(weekStart, { silent: true })}
            overtimeTargetSeconds={overtimeTargetSeconds}
            onGoToSettings={() => setActiveTab('settings')}
            onAddLog={(date, suggestedHours) => openQuickLog(date, suggestedHours)}
            onEditLog={(item: WorklogItem) =>
              setModalState({
                mode: 'edit',
                initialDate: item.startDate,
                editingItem: item,
              })
            }
            onDeleteLog={handleDeleteWorklog}
          />
        )}

        {activeTab === 'tasks' && (
          <TasksView
            activeView={activeTaskView}
            onChangeView={setActiveTaskView}
            taskFilter={taskFilter}
            onChangeTaskFilter={setTaskFilter}
            epicFilter={epicFilter}
            onChangeEpicFilter={setEpicFilter}
            openIssues={issues}
            openLoading={issuesLoading}
            openError={issuesError}
            allIssues={allIssues}
            allNextPageToken={allNextPageToken}
            allLoading={allLoading}
            allLoadingMore={allLoadingMore}
            allError={allError}
            epicIssues={epicIssues}
            epicLoading={epicLoading}
            epicError={epicError}
            pinnedIssues={settings.pinnedIssues}
            onSearch={(q, scope) => void loadIssuesByScope(q, scope)}
            onLoadMoreAll={(q) => void handleLoadMoreAll(q)}
            onTogglePin={(issue) => void handleTogglePin(issue)}
            onLogForIssue={(issue) =>
              setModalState({
                mode: 'create',
                initialDate: selectedDate,
                initialIssue: issue,
              })
            }
            onLoadTransitions={handleLoadTransitions}
            onTransitionIssue={handleTransitionSelect}
            onOpenComments={(issue) => setCommentModalIssue(issue)}
            onOpenCreateIssue={() => setCreateIssueOpen(true)}
          />
        )}

        {activeTab === 'settings' && (
          <SettingsView
            settings={settings}
            mcpStatus={mcpStatus}
            onSave={handleSaveSettings}
            onTestConnection={async (input) => {
              const res = await api.testConnection(input);
              if (res.ok) {
                void loadSettings();
              }
              return res;
            }}
            onSendTestReminder={handleSendTestReminder}
            onToggleMCP={handleToggleMCP}
            onSyncMCP={handleSyncMCP}
          />
        )}
      </main>

      {/* Create / Edit Worklog Modal (kept independent from Jira comments/status) */}
      {modalState && (
        <LogWorkModal
          state={modalState}
          issues={unfilteredOpenIssues.length > 0 ? unfilteredOpenIssues : issues}
          pinnedIssues={settings.pinnedIssues}
          recentIssues={recentIssues}
          epicIssues={epicIssues}
          targetSecondsPerDay={targetSecondsPerDay}
          overtimeTargetSeconds={overtimeTargetSeconds}
          getDayTotalSeconds={getDayTotalSeconds}
          onSearchEpics={handleSearchEpics}
          onClose={() => setModalState(null)}
          onSubmitCreate={handleCreateWorklog}
          onSubmitUpdate={handleUpdateWorklog}
        />
      )}

      {/* Create Jira Issue Modal */}
      {createIssueOpen && (
        <CreateIssueModal
          epicIssues={epicIssues}
          onLoadCreateMeta={(pk, it) => api.getCreateMeta(pk, it)}
          onLoadSprints={(pk, q) => api.getRecommendedSprints(pk, q)}
          onSearchEpics={handleSearchEpics}
          onClose={() => setCreateIssueOpen(false)}
          onSubmit={handleCreateIssue}
        />
      )}

      {/* Jira Rich Comments & Status Modal */}
      {commentModalIssue && (
        <IssueCommentsModal
          issue={commentModalIssue}
          currentAccountId={settings.accountId}
          worklogsRefreshKey={worklogsRefreshKey}
          onClose={() => setCommentModalIssue(null)}
          onLoadTransitions={handleLoadTransitions}
          onSelectTransition={handleTransitionSelect}
          onOpenEditFields={(iss) => void handleOpenEditFields(iss)}
          onLoadComments={(key) => api.getIssueComments(key)}
          onLoadWorklogs={(key) => api.getIssueWorklogs(key)}
          onLogWorkForIssue={(iss) =>
            setModalState({
              mode: 'create',
              initialDate: selectedDate,
              initialIssue: iss,
            })
          }
          onEditWorklog={(item) =>
            setModalState({
              mode: 'edit',
              initialDate: item.startDate,
              editingItem: item,
            })
          }
          onDeleteWorklog={handleDeleteWorklog}
          onLoadAttachments={(key) => api.listIssueAttachments(key)}
          onUploadAttachment={(key, file) => api.uploadIssueAttachment(key, file)}
          onDeleteAttachment={(key, id) => api.deleteIssueAttachment(key, id)}
          onUploadImage={(file) => api.uploadIssueAttachment(commentModalIssue.key, file)}
          onCreateComment={(key, body, bodyAdf) => api.createIssueComment(key, body, bodyAdf)}
          onUpdateComment={(key, id, body, bodyAdf) =>
            api.updateIssueComment(key, id, body, bodyAdf)
          }
          onDeleteComment={(key, id) => api.deleteIssueComment(key, id)}
          onToast={showToast}
        />
      )}

      {/* Jira Transition Screen / Missing Fields / Field Editor Modal */}
      {pendingTransition && (
        <TransitionFieldsModal
          issueKey={pendingTransition.issueKey}
          issue={pendingTransition.issue}
          transition={pendingTransition.transition}
          mode={pendingTransition.mode}
          hintMessage={pendingTransition.hintMessage}
          epicIssues={epicIssues}
          onSearchEpics={handleSearchEpics}
          onLoadSprints={(pk, q) => api.getRecommendedSprints(pk, q)}
          myLoggedSeconds={pendingTransition.myLoggedSeconds}
          onClose={() => setPendingTransition(null)}
          onSubmitEdit={async (input) => {
            if (Object.keys(input).length === 0) return;
            const updated = await api.updateIssueFields(pendingTransition.issueKey, input);
            syncIssueAcrossLists(updated);
            setWorklogsRefreshKey((k) => k + 1);
            showToast(`已更新 ${pendingTransition.issueKey} 字段`);
          }}
          onSubmit={async (fields) => {
            const meta = {
              toStatus: pendingTransition.transition.toStatus,
              toStatusCategory: pendingTransition.transition.toStatusCategory,
            };
            if (pendingTransition.mode === 'edit-only') {
              const updated = await api.updateIssueFields(pendingTransition.issueKey, { fields });
              syncIssueAcrossLists(updated);
              showToast(`已更新 ${pendingTransition.issueKey} 字段`);
              return;
            }
            if (pendingTransition.mode === 'edit') {
              await executeTransition(
                pendingTransition.issueKey,
                pendingTransition.transition.id,
                undefined,
                fields,
                meta,
              );
              return;
            }
            await executeTransition(
              pendingTransition.issueKey,
              pendingTransition.transition.id,
              fields,
              undefined,
              meta,
            );
          }}
        />
      )}

      {/* Elevated Centered Toast inside main content area */}
      {toast && (
        <div
          key={toast.id}
          role="status"
          aria-live="polite"
          className={`fixed left-[calc(192px+(100%-192px)/2)] -translate-x-1/2 z-[95] h-[34px] px-3.5 rounded-full bg-[#18181B] ring-1 ring-white/10 text-white shadow-[0_10px_28px_-4px_rgba(24,24,27,0.28),0_2px_6px_rgba(24,24,27,0.12)] flex items-center gap-2 text-[12.5px] font-medium whitespace-nowrap ${
            activeTab === 'settings' ? 'bottom-[13px]' : 'bottom-4'
          }`}
        >
          <span
            className={`w-[6.5px] h-[6.5px] rounded-full shrink-0 ${
              toast.tone === 'ok' ? 'bg-[#34D399]' : 'bg-[#F87171]'
            }`}
          />
          <span>{toast.message}</span>
        </div>
      )}
    </div>
  );
}

export default App;
