import React, { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  Check,
  ChevronDown,
  Loader2,
  MessageSquare,
  Pin,
  Plus,
  RefreshCw,
  Search,
  SearchX,
  X,
} from 'lucide-react';
import type { IssueScope, JiraIssue, JiraTransition } from '../shared/types';
import { formatShortSprintName } from '../shared/dateUtils';
import { StatusDropdown } from './StatusDropdown';

export type TaskView = 'tasks' | 'epics';
export type TaskFilter = 'open' | 'all' | 'pinned';
export type EpicFilter = 'all' | 'pinned';

export function isEpicOrPublic(issue: JiraIssue): boolean {
  return Boolean(
    issue.isEpic || issue.hintLabel === '休假任务' || issue.hintLabel === '近期工时',
  );
}

interface TasksViewProps {
  activeView: TaskView;
  onChangeView: (view: TaskView) => void;
  taskFilter: TaskFilter;
  onChangeTaskFilter: (filter: TaskFilter) => void;
  epicFilter: EpicFilter;
  onChangeEpicFilter: (filter: EpicFilter) => void;
  openIssues: JiraIssue[];
  openLoading: boolean;
  openError: string | null;
  allIssues: JiraIssue[];
  allNextPageToken: string | null;
  allLoading: boolean;
  allLoadingMore: boolean;
  allError: string | null;
  epicIssues: JiraIssue[];
  epicLoading: boolean;
  epicError: string | null;
  pinnedIssues: JiraIssue[];
  onSearch: (query: string, scope: IssueScope) => void;
  onLoadMoreAll: (query: string) => void;
  onTogglePin: (issue: JiraIssue) => void;
  onLogForIssue: (issue: JiraIssue) => void;
  onLoadTransitions: (issueKey: string) => Promise<JiraTransition[]>;
  onTransitionIssue: (issueKey: string, transition: JiraTransition) => Promise<void> | void;
  onOpenComments: (issue: JiraIssue) => void;
  onOpenCreateIssue: () => void;
}

const VIEW_OPTIONS: { id: TaskView; label: string; testId: string }[] = [
  { id: 'tasks', label: '任务', testId: 'tasks-view-tasks' },
  { id: 'epics', label: 'Epic', testId: 'tasks-view-epics' },
];

const TASK_FILTER_OPTIONS: { id: TaskFilter; label: string }[] = [
  { id: 'open', label: '未完成' },
  { id: 'all', label: '全部' },
  { id: 'pinned', label: '置顶' },
];

const EPIC_FILTER_OPTIONS: { id: EpicFilter; label: string }[] = [
  { id: 'all', label: '全部' },
  { id: 'pinned', label: '置顶' },
];

interface MenuCoords {
  top: number;
  left: number;
  minWidth: number;
  openUp: boolean;
}

function isDoneIssue(issue: JiraIssue): boolean {
  return issue.statusCategory === 'done' || /完成|已关闭/.test(issue.status || '');
}

function getHintBadgeClass(hintLabel: string): string {
  if (/休假|请假|leave/i.test(hintLabel)) {
    return 'text-[#166534] bg-[#F0FDF4] border-[#BBF7D0]/80';
  }
  return 'text-[#71717A] bg-[#F4F4F1] border-[rgba(24,24,27,0.08)]';
}

export const TasksView: React.FC<TasksViewProps> = ({
  activeView,
  onChangeView,
  taskFilter,
  onChangeTaskFilter,
  epicFilter,
  onChangeEpicFilter,
  openIssues,
  openLoading,
  openError,
  allIssues,
  allNextPageToken,
  allLoading,
  allLoadingMore,
  allError,
  epicIssues,
  epicLoading,
  epicError,
  pinnedIssues,
  onSearch,
  onLoadMoreAll,
  onTogglePin,
  onLogForIssue,
  onLoadTransitions,
  onTransitionIssue,
  onOpenComments,
  onOpenCreateIssue,
}) => {
  const [taskQuery, setTaskQuery] = useState('');
  const [epicQuery, setEpicQuery] = useState('');
  const [filterOpen, setFilterOpen] = useState(false);
  const [menuCoords, setMenuCoords] = useState<MenuCoords | null>(null);

  const searchInputRef = useRef<HTMLInputElement>(null);
  const debounceRef = useRef<number | null>(null);
  const filterTriggerRef = useRef<HTMLButtonElement>(null);
  const filterMenuRef = useRef<HTMLDivElement>(null);

  const query = activeView === 'tasks' ? taskQuery : epicQuery;
  const currentFilter = activeView === 'tasks' ? taskFilter : epicFilter;
  const isPinnedView = currentFilter === 'pinned';

  const currentScope: IssueScope | null = useMemo(() => {
    if (isPinnedView) return null;
    if (activeView === 'epics') return 'epics';
    return taskFilter === 'all' ? 'all' : 'open';
  }, [activeView, isPinnedView, taskFilter]);

  const pinnedKeySet = useMemo(
    () => new Set(pinnedIssues.map((p) => p.key.toUpperCase())),
    [pinnedIssues],
  );

  const activeFilterLabel = useMemo(() => {
    if (activeView === 'tasks') {
      return TASK_FILTER_OPTIONS.find((o) => o.id === taskFilter)?.label ?? '未完成';
    }
    return EPIC_FILTER_OPTIONS.find((o) => o.id === epicFilter)?.label ?? '全部';
  }, [activeView, epicFilter, taskFilter]);

  // `/` shortcut focuses search input on Tasks view
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) return;
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName?.toLowerCase();
      if (tag === 'input' || tag === 'textarea' || target?.isContentEditable) return;
      e.preventDefault();
      searchInputRef.current?.focus();
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, []);

  useEffect(() => {
    return () => {
      if (debounceRef.current) window.clearTimeout(debounceRef.current);
    };
  }, []);

  const updateFilterCoords = useCallback(() => {
    const el = filterTriggerRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const minWidth = Math.max(116, rect.width);
    const spaceBelow = window.innerHeight - rect.bottom;
    const openUp = spaceBelow < 160 && rect.top > 160;
    let left = rect.right - minWidth;
    if (left < 10) left = 10;
    setMenuCoords({
      top: openUp ? rect.top - 5 : rect.bottom + 5,
      left,
      minWidth,
      openUp,
    });
  }, []);

  useLayoutEffect(() => {
    if (!filterOpen) return;
    updateFilterCoords();
  }, [filterOpen, updateFilterCoords]);

  useEffect(() => {
    if (!filterOpen) return;

    const handleMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (filterTriggerRef.current?.contains(target) || filterMenuRef.current?.contains(target)) {
        return;
      }
      setFilterOpen(false);
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setFilterOpen(false);
      }
    };

    const handleScrollOrResize = (e: Event) => {
      if (filterMenuRef.current && e.target instanceof Node && filterMenuRef.current.contains(e.target)) {
        return;
      }
      setFilterOpen(false);
    };

    document.addEventListener('mousedown', handleMouseDown);
    window.addEventListener('keydown', handleKeyDown, true);
    window.addEventListener('resize', handleScrollOrResize);
    window.addEventListener('scroll', handleScrollOrResize, true);
    return () => {
      document.removeEventListener('mousedown', handleMouseDown);
      window.removeEventListener('keydown', handleKeyDown, true);
      window.removeEventListener('resize', handleScrollOrResize);
      window.removeEventListener('scroll', handleScrollOrResize, true);
    };
  }, [filterOpen]);

  const handleQueryChange = (value: string) => {
    if (activeView === 'tasks') {
      setTaskQuery(value);
    } else {
      setEpicQuery(value);
    }
    if (debounceRef.current) window.clearTimeout(debounceRef.current);
    if (!currentScope) return;
    const scope = currentScope;
    debounceRef.current = window.setTimeout(() => {
      onSearch(value, scope);
    }, 200);
  };

  const handleViewSwitch = (nextView: TaskView) => {
    if (nextView === activeView) return;
    if (debounceRef.current) window.clearTimeout(debounceRef.current);
    setFilterOpen(false);
    onChangeView(nextView);
  };

  const handleSelectTaskFilter = (next: TaskFilter) => {
    setFilterOpen(false);
    if (next === taskFilter) return;
    if (debounceRef.current) window.clearTimeout(debounceRef.current);
    onChangeTaskFilter(next);
    if (next !== 'pinned') {
      onSearch(taskQuery, next);
    }
  };

  const handleSelectEpicFilter = (next: EpicFilter) => {
    setFilterOpen(false);
    if (next === epicFilter) return;
    if (debounceRef.current) window.clearTimeout(debounceRef.current);
    onChangeEpicFilter(next);
    if (next === 'all') {
      onSearch(epicQuery, 'epics');
    }
  };

  const loading =
    activeView === 'epics'
      ? epicFilter === 'pinned'
        ? false
        : epicLoading
      : taskFilter === 'open'
        ? openLoading
        : taskFilter === 'all'
          ? allLoading
          : false;

  const error =
    activeView === 'epics'
      ? epicFilter === 'pinned'
        ? null
        : epicError
      : taskFilter === 'open'
        ? openError
        : taskFilter === 'all'
          ? allError
          : null;

  const visibleIssues = useMemo(() => {
    const q = query.trim().toLowerCase();
    const filterLocal = (list: JiraIssue[]) => {
      if (!q) return list;
      return list.filter(
        (i) =>
          i.key.toLowerCase().includes(q) ||
          i.summary.toLowerCase().includes(q) ||
          i.status.toLowerCase().includes(q),
      );
    };

    if (activeView === 'epics') {
      if (epicFilter === 'pinned') {
        return filterLocal(pinnedIssues.filter(isEpicOrPublic));
      }
      return epicIssues;
    }

    if (taskFilter === 'pinned') {
      return filterLocal(pinnedIssues.filter((i) => !isEpicOrPublic(i)));
    }
    if (taskFilter === 'all') return allIssues;
    return openIssues;
  }, [activeView, allIssues, epicFilter, epicIssues, openIssues, pinnedIssues, query, taskFilter]);

  const handleRefresh = () => {
    if (currentScope) {
      onSearch(query, currentScope);
    }
  };

  const emptyTitle = query.trim()
    ? `未找到匹配“${query.trim()}”的${activeView === 'epics' ? 'Epic' : '任务'}`
    : activeView === 'epics'
      ? epicFilter === 'pinned'
        ? '暂无置顶 Epic'
        : '暂无相关 Epic'
      : taskFilter === 'pinned'
        ? '暂无置顶任务'
        : taskFilter === 'all'
          ? '暂无任务记录'
          : '没有未完成的任务';

  return (
    <div className="h-full flex flex-col desktop-scroll">
      <div className="w-full max-w-[920px] mx-auto px-6 pt-5 pb-5 flex flex-col gap-3">
        {/* Header — single line even at 820×560 */}
        <header className="min-h-[34px] flex items-center justify-between gap-2 flex-nowrap">
          <div className="flex items-baseline gap-2 min-w-0">
            <h1 className="text-[16px] min-[900px]:text-[17px] font-semibold tracking-[-0.02em] text-[#18181B] whitespace-nowrap">
              {activeView === 'epics' ? 'Epic' : '我的任务'}
            </h1>
            <span className="text-[12px] font-mono-num tabular-nums text-[#A1A1AA] shrink-0">
              {visibleIssues.length}
            </span>
          </div>

          <div className="flex items-center gap-1.5 min-[900px]:gap-2 shrink-0 flex-nowrap">
            <button
              type="button"
              data-testid="open-create-issue"
              onClick={onOpenCreateIssue}
              className="surface-control h-[29px] px-2.5 rounded-[8px] hover:bg-[#F4F4F1] text-[#18181B] text-[12px] font-medium inline-flex items-center gap-1 transition-colors duration-120 shrink-0 whitespace-nowrap"
            >
              <Plus className="w-[13px] h-[13px]" strokeWidth={2} />
              <span>新建</span>
            </button>

            {/* 2-segment primary view pill */}
            <div className="inline-flex items-center p-[2.5px] rounded-[8px] bg-[#E8E8E3]/85 border border-[rgba(24,24,27,0.07)] shrink-0">
              {VIEW_OPTIONS.map((opt) => {
                const active = activeView === opt.id;
                return (
                  <button
                    key={opt.id}
                    type="button"
                    data-testid={opt.testId}
                    onClick={() => handleViewSwitch(opt.id)}
                    className={`h-[24px] px-3 rounded-[6px] text-[12px] whitespace-nowrap transition-all duration-120 ${
                      active
                        ? 'bg-white text-[#18181B] font-medium shadow-[0_1px_2px_rgba(24,24,27,0.06)]'
                        : 'text-[#52525B] hover:text-[#18181B]'
                    }`}
                  >
                    {opt.label}
                  </button>
                );
              })}
            </div>

            <button
              type="button"
              aria-label="刷新任务列表"
              title="刷新"
              disabled={loading || isPinnedView}
              onClick={handleRefresh}
              className="surface-control w-[29px] h-[29px] rounded-[8px] hover:bg-[#F4F4F1] text-[#52525B] hover:text-[#18181B] flex items-center justify-center transition-colors duration-120 disabled:opacity-45 shrink-0"
            >
              <RefreshCw
                className={`w-[13.5px] h-[13.5px] ${loading ? 'animate-spin' : ''}`}
                strokeWidth={1.8}
              />
            </button>
          </div>
        </header>

        {/* Toolbar: Spacious Search + Independent Filter Dropdown */}
        <div className="flex items-center gap-2 flex-nowrap">
          <div className="relative flex-1 min-w-0">
            <Search
              className="w-[14px] h-[14px] text-[#A1A1AA] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
              strokeWidth={1.75}
            />
            <input
              ref={searchInputRef}
              type="text"
              data-testid="tasks-search"
              value={query}
              onChange={(e) => handleQueryChange(e.target.value)}
              placeholder={
                activeView === 'epics' ? '搜索或查找新 Epic…' : '搜索任务单号或标题…'
              }
              className="surface-control w-full h-[34px] pl-8 pr-8 rounded-[8px] text-[12.5px] text-[#18181B] placeholder:text-[#9A9AA0] focus:border-[rgba(24,24,27,0.3)] focus:outline-none transition-colors duration-120"
            />
            {query ? (
              <button
                type="button"
                aria-label="清除搜索"
                onClick={() => handleQueryChange('')}
                className="w-[20px] h-[20px] flex items-center justify-center text-[#A1A1AA] hover:text-[#18181B] absolute right-1.5 top-1/2 -translate-y-1/2"
              >
                <X className="w-[13px] h-[13px]" strokeWidth={1.75} />
              </button>
            ) : (
              <kbd className="text-[10.5px] font-mono-num text-[#A1A1AA] border border-[rgba(24,24,27,0.08)] bg-[#F5F5F3] rounded-[4px] px-1.5 leading-[17px] absolute right-2 top-1/2 -translate-y-1/2 pointer-events-none">
                /
              </kbd>
            )}
          </div>

          <button
            ref={filterTriggerRef}
            type="button"
            data-testid="tasks-filter-trigger"
            aria-haspopup="menu"
            aria-expanded={filterOpen}
            onClick={() => {
              if (!filterOpen) updateFilterCoords();
              setFilterOpen((o) => !o);
            }}
            className={`surface-control h-[34px] min-w-[88px] px-3 rounded-[8px] inline-flex items-center justify-between gap-2 text-[12.5px] font-medium whitespace-nowrap shrink-0 transition-colors duration-120 ${
              filterOpen
                ? 'border-[rgba(24,24,27,0.22)] bg-[#FAF9F7] text-[#18181B]'
                : 'text-[#3F3F46] hover:bg-[#F4F4F1] hover:text-[#18181B]'
            }`}
          >
            <span>{activeFilterLabel}</span>
            <ChevronDown
              className={`w-[13px] h-[13px] text-[#A1A1AA] shrink-0 transition-transform duration-120 ${
                filterOpen ? 'rotate-180 text-[#52525B]' : ''
              }`}
              strokeWidth={1.8}
            />
          </button>

          {filterOpen &&
            menuCoords &&
            createPortal(
              <div
                ref={filterMenuRef}
                role="menu"
                data-testid="tasks-filter-menu"
                style={{
                  position: 'fixed',
                  left: menuCoords.left,
                  top: menuCoords.openUp ? undefined : menuCoords.top,
                  bottom: menuCoords.openUp ? window.innerHeight - menuCoords.top : undefined,
                  minWidth: menuCoords.minWidth,
                }}
                className="surface-popover z-[70] rounded-[10px] py-1 overflow-hidden"
              >
                {activeView === 'tasks'
                  ? TASK_FILTER_OPTIONS.map((opt) => {
                      const active = taskFilter === opt.id;
                      return (
                        <button
                          key={opt.id}
                          type="button"
                          role="menuitemradio"
                          aria-checked={active}
                          data-testid={`tasks-filter-option-${opt.id}`}
                          onClick={() => handleSelectTaskFilter(opt.id)}
                          className={`w-full h-[32px] px-3 flex items-center justify-between gap-3 text-[12.5px] text-left transition-colors duration-100 ${
                            active
                              ? 'bg-[#F5F5F3] text-[#18181B] font-medium'
                              : 'text-[#52525B] hover:bg-[#FAF9F7] hover:text-[#18181B]'
                          }`}
                        >
                          <span>{opt.label}</span>
                          {active && (
                            <Check className="w-[13px] h-[13px] text-[#18181B] shrink-0" strokeWidth={2.2} />
                          )}
                        </button>
                      );
                    })
                  : EPIC_FILTER_OPTIONS.map((opt) => {
                      const active = epicFilter === opt.id;
                      return (
                        <button
                          key={opt.id}
                          type="button"
                          role="menuitemradio"
                          aria-checked={active}
                          data-testid={`tasks-filter-option-${opt.id}`}
                          onClick={() => handleSelectEpicFilter(opt.id)}
                          className={`w-full h-[32px] px-3 flex items-center justify-between gap-3 text-[12.5px] text-left transition-colors duration-100 ${
                            active
                              ? 'bg-[#F5F5F3] text-[#18181B] font-medium'
                              : 'text-[#52525B] hover:bg-[#FAF9F7] hover:text-[#18181B]'
                          }`}
                        >
                          <span>{opt.label}</span>
                          {active && (
                            <Check className="w-[13px] h-[13px] text-[#18181B] shrink-0" strokeWidth={2.2} />
                          )}
                        </button>
                      );
                    })}
              </div>,
              document.body,
            )}
        </div>

        {/* Error */}
        {error && (
          <div className="px-3.5 py-2.5 rounded-[9px] border border-[#FECACA] bg-[#FEF2F2] text-[#B91C1C] text-[12.5px] flex items-center justify-between">
            <span>{error}</span>
            <button
              type="button"
              onClick={handleRefresh}
              className="text-[12px] font-medium underline underline-offset-2 ml-3 shrink-0"
            >
              重试
            </button>
          </div>
        )}

        {/* Task List */}
        <section className="surface-card rounded-[12px] overflow-hidden">
          {loading && visibleIssues.length === 0 ? (
            <div className="divide-y divide-[rgba(24,24,27,0.06)]">
              {[0, 1, 2, 3, 4].map((idx) => (
                <div key={idx} className="px-4 py-3 flex items-center gap-3">
                  <div className="w-4 h-4 rounded bg-[#F0F0EC] animate-pulse" />
                  <div className="w-16 h-4 rounded bg-[#F0F0EC] animate-pulse" />
                  <div className="flex-1 h-4 rounded bg-[#F0F0EC] animate-pulse" />
                  <div className="w-14 h-6 rounded bg-[#F0F0EC] animate-pulse" />
                </div>
              ))}
            </div>
          ) : visibleIssues.length === 0 ? (
            <div
              data-testid={query.trim() ? 'tasks-empty-search' : undefined}
              className="py-12 px-4 flex flex-col items-center justify-center text-center"
            >
              <div className="w-[36px] h-[36px] rounded-[10px] bg-[#F4F4F1] border border-[rgba(24,24,27,0.07)] flex items-center justify-center mb-2.5">
                {query.trim() ? (
                  <SearchX className="w-[16px] h-[16px] text-[#A1A1AA]" strokeWidth={1.75} />
                ) : (
                  <Pin className="w-[15px] h-[15px] text-[#A1A1AA]" strokeWidth={1.75} />
                )}
              </div>
              <p className="text-[13px] font-medium text-[#52525B]">{emptyTitle}</p>
              {query.trim() && (
                <button
                  type="button"
                  onClick={() => handleQueryChange('')}
                  className="mt-3 surface-control h-[29px] px-3 rounded-[7px] hover:bg-[#F4F4F1] text-[#52525B] hover:text-[#18181B] text-[12px] font-medium transition-colors duration-120"
                >
                  清空筛选
                </button>
              )}
            </div>
          ) : (
            <>
              <div className="divide-y divide-[rgba(24,24,27,0.06)]">
                {visibleIssues.map((issue) => {
                  const isPinned = pinnedKeySet.has(issue.key.toUpperCase());
                  const isSprint = Boolean(issue.isActiveSprint);
                  const isEpic = Boolean(issue.isEpic);
                  const isDone = activeView === 'tasks' && taskFilter === 'all' && isDoneIssue(issue);

                  return (
                    <div
                      key={issue.id || issue.key}
                      data-testid="task-row"
                      className={`group relative flex items-center gap-2.5 px-3.5 py-2.5 transition-colors duration-120 ${
                        isSprint
                          ? 'bg-[#F4F8FF] hover:bg-[#ECF3FF]'
                          : 'hover:bg-[#FAF9F7]'
                      }`}
                    >
                      {isSprint && (
                        <span
                          aria-hidden="true"
                          className="absolute left-0 top-0 bottom-0 w-[2.5px] bg-[#3B82F6]"
                        />
                      )}

                      <button
                        type="button"
                        aria-label={isPinned ? '取消置顶' : '置顶'}
                        title={isPinned ? '取消置顶' : '置顶'}
                        onClick={() => onTogglePin(issue)}
                        className={`w-[24px] h-[24px] rounded-[6px] shrink-0 flex items-center justify-center transition-all duration-120 ${
                          isPinned
                            ? 'text-[#D4821E] opacity-100 hover:bg-[#FCF6EC]'
                            : 'text-[#A1A1AA] opacity-0 group-hover:opacity-65 hover:!opacity-100 focus:opacity-100 hover:text-[#18181B] hover:bg-[rgba(24,24,27,0.06)]'
                        }`}
                      >
                        <Pin
                          className={`w-[13px] h-[13px] ${isPinned ? 'fill-[#D4821E]' : ''}`}
                          strokeWidth={1.75}
                        />
                      </button>

                      <span
                        className={`w-[80px] shrink-0 font-mono-num text-[11px] font-medium px-1.5 py-[2px] rounded-[5px] text-center border ${
                          isSprint
                            ? 'text-[#3F3F46] bg-white/90 border-black/[0.08]'
                            : 'text-[#3F3F46] bg-[#F4F4F1] border-[rgba(24,24,27,0.07)]'
                        }`}
                      >
                        {issue.key}
                      </span>

                      <div className="flex-1 min-w-0 pr-2 flex items-center gap-2">
                        <button
                          type="button"
                          title="点击查看或撰写评论"
                          onClick={() => onOpenComments(issue)}
                          className={`min-w-0 text-left text-[13px] hover:underline underline-offset-2 decoration-[rgba(24,24,27,0.22)] truncate transition-colors duration-120 ${
                            isDone ? 'text-[#71717A]' : 'text-[#18181B] font-medium'
                          }`}
                        >
                          {issue.summary}
                        </button>

                        {isEpic && (
                          <span className="shrink-0 h-[18px] inline-flex items-center text-[9.5px] font-semibold tracking-[0.04em] text-[#475569] bg-[#F1F5F9] border border-[#CBD5E1]/70 px-1.5 leading-none rounded-[4px]">
                            EPIC
                          </span>
                        )}

                        {issue.hintLabel && (
                          <span
                            className={`shrink-0 h-[18px] inline-flex items-center text-[10px] font-medium border px-1.5 leading-none rounded-[4px] whitespace-nowrap ${getHintBadgeClass(
                              issue.hintLabel,
                            )}`}
                          >
                            {issue.hintLabel}
                          </span>
                        )}

                        {isSprint && (
                          <span
                            title={issue.sprintName || '当前 Sprint'}
                            className="hidden min-[880px]:inline-flex h-[18px] px-1.5 rounded-[4px] bg-[#E8F0FE]/90 text-[#2563EB] text-[10.5px] font-medium leading-none items-center shrink-0 whitespace-nowrap"
                          >
                            {formatShortSprintName(issue.sprintName)}
                          </span>
                        )}
                      </div>

                      <div className="w-[92px] shrink-0 flex items-center justify-start">
                        <StatusDropdown
                          issueKey={issue.key}
                          status={issue.status}
                          statusCategory={issue.statusCategory}
                          size="row"
                          onLoadTransitions={onLoadTransitions}
                          onSelectTransition={onTransitionIssue}
                        />
                      </div>

                      <div className="shrink-0 flex items-center gap-1">
                        <button
                          type="button"
                          data-testid="task-comments-btn"
                          aria-label={`查看 ${issue.key} 评论`}
                          title="查看与撰写评论"
                          onClick={() => onOpenComments(issue)}
                          className="h-[26px] px-2 rounded-[6px] inline-flex items-center gap-1 text-[12px] text-[#71717A] hover:text-[#18181B] hover:bg-[rgba(24,24,27,0.06)] focus:text-[#18181B] focus:bg-[rgba(24,24,27,0.06)] transition-colors duration-120 whitespace-nowrap"
                        >
                          <MessageSquare className="w-[12.5px] h-[12.5px]" strokeWidth={1.75} />
                          <span className="hidden min-[900px]:inline">评论</span>
                        </button>

                        <button
                          type="button"
                          onClick={() => onLogForIssue(issue)}
                          className="shrink-0 h-[26px] px-2.5 rounded-[6px] border border-transparent bg-transparent text-[#52525B] text-[12px] font-medium group-hover:bg-white/90 group-hover:text-[#18181B] hover:!bg-[#18181B] hover:!border-[#18181B] hover:!text-white focus:border-[#E6E5E0] focus:bg-[#F4F4F1] focus:text-[#18181B] transition-colors duration-120 whitespace-nowrap"
                        >
                          记工时
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>

              {/* Full-width sleek pagination footer row in 任务 -> 全部 */}
              {activeView === 'tasks' && taskFilter === 'all' && allNextPageToken && (
                <button
                  type="button"
                  data-testid="tasks-load-more"
                  disabled={allLoadingMore}
                  onClick={() => onLoadMoreAll(taskQuery)}
                  className="w-full h-[38px] border-t border-black/[0.06] text-[12px] font-medium text-[#52525B] hover:text-[#18181B] hover:bg-[#FAF9F7] transition-colors duration-120 flex items-center justify-center gap-1.5 disabled:opacity-60"
                >
                  {allLoadingMore && <Loader2 className="w-[12.5px] h-[12.5px] animate-spin" />}
                  <span>{allLoadingMore ? '加载中…' : '加载更多'}</span>
                </button>
              )}
            </>
          )}
        </section>
      </div>
    </div>
  );
};
