import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Calendar,
  Check,
  ChevronsUpDown,
  CornerDownLeft,
  Loader2,
  Pin,
  Search,
  X,
} from 'lucide-react';
import type { JiraIssue, WorklogItem } from '../shared/types';
import { formatHours, pad2, parseDurationToSeconds } from '../shared/dateUtils';
import { inspectDate } from '../shared/holiday';
import { DatePickerPopover } from './DatePickerPopover';
import { isEpicOrPublic } from './TasksView';

export interface LogWorkModalState {
  mode: 'create' | 'edit';
  initialDate: string;
  initialIssue?: JiraIssue | null;
  initialManualKey?: string;
  initialHours?: number;
  editingItem?: WorklogItem | null;
}

interface LogWorkModalProps {
  state: LogWorkModalState;
  issues: JiraIssue[];
  pinnedIssues: JiraIssue[];
  recentIssues: JiraIssue[];
  epicIssues: JiraIssue[];
  targetSecondsPerDay: number;
  overtimeTargetSeconds: number;
  getDayTotalSeconds: (date: string) => number;
  onSearchEpics?: (query: string) => Promise<JiraIssue[]>;
  onClose: () => void;
  onSubmitCreate: (payload: {
    issueKeyOrId: string;
    issueId?: number;
    startDate: string;
    startTime?: string;
    timeSpentSeconds: number;
    description: string;
  }) => Promise<void>;
  onSubmitUpdate: (payload: {
    id: number;
    startDate: string;
    startTime?: string;
    timeSpentSeconds: number;
    description: string;
  }) => Promise<void>;
}

const SLIDER_MIN = 0.5;
const SLIDER_MAX = 5;
const SLIDER_STEP = 0.5;
const SLIDER_TICKS = [0.5, 1, 1.5, 2, 2.5, 3, 3.5, 4, 4.5, 5];

type PickerTab = 'tasks' | 'epics';

/** Returns a sensible 24h default start time: rounded to nearest 30m within 08:30–20:00, else '09:30'. */
function getSmartDefaultStartTime(now: Date = new Date()): string {
  const totalMins = now.getHours() * 60 + now.getMinutes();
  const startWindow = 8 * 60 + 30;
  const endWindow = 20 * 60;
  if (totalMins < startWindow || totalMins > endWindow) {
    return '09:30';
  }
  const rounded = Math.round(totalMins / 30) * 30;
  const hh = Math.floor(rounded / 60);
  const mm = rounded % 60;
  return `${pad2(hh)}:${pad2(mm)}`;
}

/** Normalizes user-typed 24-hour time string into HH:mm, or null if invalid. */
function normalizeTime24(raw: string): string | null {
  const trimmed = raw.trim().replace(/[：.]/g, ':');
  if (!trimmed) return '';
  let hh: number;
  let mm: number;
  if (/^\d{1,2}:\d{1,2}$/.test(trimmed)) {
    const [h, m] = trimmed.split(':');
    hh = Number(h);
    mm = Number(m);
  } else if (/^\d{3,4}$/.test(trimmed)) {
    const padded = trimmed.padStart(4, '0');
    hh = Number(padded.slice(0, 2));
    mm = Number(padded.slice(2, 4));
  } else {
    return null;
  }
  if (!Number.isInteger(hh) || !Number.isInteger(mm) || hh < 0 || hh > 23 || mm < 0 || mm > 59) {
    return null;
  }
  return `${pad2(hh)}:${pad2(mm)}`;
}

function matchesQuery(issue: JiraIssue, q: string): boolean {
  if (!q) return true;
  return (
    issue.key.toLowerCase().includes(q) ||
    issue.summary.toLowerCase().includes(q) ||
    (issue.hintLabel?.toLowerCase().includes(q) ?? false)
  );
}

function parseManualKeyCandidate(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  if (/^[A-Za-z][A-Za-z0-9_]*-\d+$/.test(trimmed)) {
    return trimmed.toUpperCase();
  }
  if (/^\d+$/.test(trimmed) && Number(trimmed) > 0) {
    return trimmed;
  }
  return null;
}

export const LogWorkModal: React.FC<LogWorkModalProps> = ({
  state,
  issues,
  pinnedIssues,
  recentIssues,
  epicIssues,
  targetSecondsPerDay,
  overtimeTargetSeconds,
  getDayTotalSeconds,
  onSearchEpics,
  onClose,
  onSubmitCreate,
  onSubmitUpdate,
}) => {
  const isEdit = state.mode === 'edit' && Boolean(state.editingItem);

  const isMac = useMemo(() => {
    if (typeof navigator === 'undefined') return false;
    return /mac|iphone|ipad|ipod/i.test(navigator.platform || navigator.userAgent);
  }, []);

  const pinnedKeySet = useMemo(
    () => new Set(pinnedIssues.map((p) => p.key.toUpperCase())),
    [pinnedIssues],
  );

  const [selectedIssue, setSelectedIssue] = useState<JiraIssue | null>(() =>
    state.initialIssue ? state.initialIssue : null,
  );
  const [manualKey, setManualKey] = useState(() =>
    state.initialIssue ? '' : (state.initialManualKey ?? '').trim().toUpperCase(),
  );
  const [pickerOpen, setPickerOpen] = useState(false);
  const [pickerTab, setPickerTab] = useState<PickerTab>('tasks');
  const [pickerQuery, setPickerQuery] = useState('');
  const [remoteEpicResults, setRemoteEpicResults] = useState<JiraIssue[] | null>(null);
  const [epicSearching, setEpicSearching] = useState(false);
  const [datePickerOpen, setDatePickerOpen] = useState(false);

  const [startDate, setStartDate] = useState(
    isEdit ? state.editingItem!.startDate : state.initialDate,
  );
  const [startTime, setStartTime] = useState(
    isEdit ? state.editingItem!.startTime || '09:30' : getSmartDefaultStartTime(),
  );
  const [hoursStr, setHoursStr] = useState(() => {
    if (isEdit) {
      const h = Math.round((state.editingItem!.timeSpentSeconds / 3600) * 100) / 100;
      return String(h);
    }
    if (state.initialHours && state.initialHours > 0) {
      return String(Math.round(state.initialHours * 100) / 100);
    }
    return '1';
  });
  const [description, setDescription] = useState(isEdit ? state.editingItem!.description : '');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const descRef = useRef<HTMLTextAreaElement>(null);
  const pickerRef = useRef<HTMLDivElement>(null);
  const dateFieldRef = useRef<HTMLDivElement>(null);
  const epicSearchSeqRef = useRef(0);

  // Close popovers first on Escape; only close modal when popovers are closed
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        if (datePickerOpen) {
          e.preventDefault();
          e.stopPropagation();
          setDatePickerOpen(false);
        } else if (pickerOpen) {
          e.preventDefault();
          e.stopPropagation();
          setPickerOpen(false);
        } else if (!submitting) {
          e.preventDefault();
          e.stopPropagation();
          onClose();
        }
      }
    };
    window.addEventListener('keydown', handleKeyDown, true);
    return () => window.removeEventListener('keydown', handleKeyDown, true);
  }, [datePickerOpen, onClose, pickerOpen, submitting]);

  // Click outside picker dropdown
  useEffect(() => {
    if (!pickerOpen) return;
    const handleClickOutside = (e: MouseEvent) => {
      if (pickerRef.current && !pickerRef.current.contains(e.target as Node)) {
        setPickerOpen(false);
      }
    };
    document.addEventListener('mousedown', handleClickOutside);
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, [pickerOpen]);

  // Reset local search results when dropdown closes
  useEffect(() => {
    if (!pickerOpen) {
      setPickerQuery('');
      setRemoteEpicResults(null);
      setEpicSearching(false);
      epicSearchSeqRef.current += 1;
    }
  }, [pickerOpen]);

  // Debounced (200ms) live Jira search on Epic tab — kept strictly LOCAL to modal
  useEffect(() => {
    if (!pickerOpen || pickerTab !== 'epics' || !onSearchEpics) {
      return;
    }
    const trimmed = pickerQuery.trim();
    if (!trimmed) {
      epicSearchSeqRef.current += 1;
      setRemoteEpicResults(null);
      setEpicSearching(false);
      return;
    }

    const seq = ++epicSearchSeqRef.current;
    setEpicSearching(true);
    const timer = window.setTimeout(() => {
      onSearchEpics(trimmed)
        .then((results) => {
          if (seq !== epicSearchSeqRef.current) return;
          setRemoteEpicResults(results);
        })
        .catch(() => {
          if (seq !== epicSearchSeqRef.current) return;
          setRemoteEpicResults([]);
        })
        .finally(() => {
          if (seq === epicSearchSeqRef.current) {
            setEpicSearching(false);
          }
        });
    }, 200);

    return () => {
      window.clearTimeout(timer);
    };
  }, [onSearchEpics, pickerOpen, pickerQuery, pickerTab]);

  // Focus description smoothly
  useEffect(() => {
    const t = window.setTimeout(() => {
      descRef.current?.focus();
    }, 30);
    return () => window.clearTimeout(t);
  }, []);

  // Deduplicated grouped sections for "任务" tab (strictly excludes Epics/public from 置顶)
  const taskGroups = useMemo(() => {
    const q = pickerQuery.trim().toLowerCase();
    const seen = new Set<string>();

    const pinned = pinnedIssues.filter((item) => {
      if (isEpicOrPublic(item)) return false;
      const k = item.key.toUpperCase();
      if (seen.has(k)) return false;
      if (!matchesQuery(item, q)) return false;
      seen.add(k);
      return true;
    });

    const myTasks = issues.filter((item) => {
      const k = item.key.toUpperCase();
      if (seen.has(k)) return false;
      if (!matchesQuery(item, q)) return false;
      seen.add(k);
      return true;
    });

    const recent = recentIssues.filter((item) => {
      const k = item.key.toUpperCase();
      if (seen.has(k)) return false;
      if (!matchesQuery(item, q)) return false;
      seen.add(k);
      return true;
    });

    const groups: { title: string; items: JiraIssue[] }[] = [];
    if (pinned.length > 0) groups.push({ title: '置顶', items: pinned });
    if (myTasks.length > 0) groups.push({ title: '我的任务', items: myTasks });
    if (recent.length > 0) groups.push({ title: '最近用过', items: recent });
    return groups;
  }, [issues, pickerQuery, pinnedIssues, recentIssues]);

  // Flat deduplicated list for "Epic" tab (pinned Epics/public at top when query is empty)
  const displayedEpics = useMemo(() => {
    const trimmed = pickerQuery.trim();
    const q = trimmed.toLowerCase();

    if (trimmed && onSearchEpics && remoteEpicResults !== null) {
      return remoteEpicResults;
    }

    const seen = new Set<string>();
    const combined: JiraIssue[] = [];
    const pinnedEpics = pinnedIssues.filter(isEpicOrPublic);
    for (const item of [...pinnedEpics, ...epicIssues]) {
      const k = item.key.toUpperCase();
      if (seen.has(k)) continue;
      if (!matchesQuery(item, q)) continue;
      seen.add(k);
      combined.push(item);
    }
    return combined;
  }, [epicIssues, onSearchEpics, pickerQuery, pinnedIssues, remoteEpicResults]);

  const visiblePickerItems = useMemo(
    () => (pickerTab === 'tasks' ? taskGroups.flatMap((g) => g.items) : displayedEpics),
    [displayedEpics, pickerTab, taskGroups],
  );

  // Seamless manual key candidate when query matches issue key or positive integer and isn't already listed
  const manualCandidate = useMemo(() => {
    const trimmed = pickerQuery.trim();
    const candidate = parseManualKeyCandidate(trimmed);
    if (!candidate) return null;
    const exactMatch = visiblePickerItems.some(
      (item) => item.key.toUpperCase() === trimmed.toUpperCase() || item.id === trimmed,
    );
    return exactMatch ? null : candidate;
  }, [pickerQuery, visiblePickerItems]);

  // Remaining gap on selected date for both normal & overtime targets
  const currentDaySeconds = getDayTotalSeconds(startDate);
  const existingItemSeconds =
    isEdit && state.editingItem?.startDate === startDate ? state.editingItem.timeSpentSeconds : 0;
  const baseDaySeconds = Math.max(0, currentDaySeconds - existingItemSeconds);

  const normalFillSeconds = Math.max(0, targetSecondsPerDay - baseDaySeconds);
  const normalFillHours = Math.min(24, Math.round((normalFillSeconds / 3600) * 100) / 100);

  const overtimeFillSeconds = Math.max(0, overtimeTargetSeconds - baseDaySeconds);
  const overtimeFillHours = Math.min(24, Math.round((overtimeFillSeconds / 3600) * 100) / 100);

  const isStartDateWorkday = useMemo(() => {
    const trimmed = startDate.trim();
    if (!/^\d{4}-\d{2}-\d{2}$/.test(trimmed)) return true;
    return inspectDate(trimmed).isWorkday;
  }, [startDate]);

  const showFillRow = isStartDateWorkday && (normalFillHours > 0 || overtimeFillHours > 0);

  const numericHours = Number(hoursStr);
  const hasSelection = Boolean(selectedIssue || manualKey);

  const selectIssue = (issue: JiraIssue) => {
    setSelectedIssue(issue);
    setManualKey('');
    setPickerOpen(false);
    setPickerQuery('');
    setError(null);
  };

  const selectManualKey = (candidate: string) => {
    setSelectedIssue(null);
    setManualKey(candidate);
    setPickerOpen(false);
    setPickerQuery('');
    setError(null);
  };

  const handleClearSelection = (e: React.MouseEvent) => {
    e.stopPropagation();
    setSelectedIssue(null);
    setManualKey('');
  };

  const handlePickerSearchKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key !== 'Enter') return;
    e.preventDefault();
    e.stopPropagation();
    if (manualCandidate) {
      selectManualKey(manualCandidate);
      return;
    }
    const trimmed = pickerQuery.trim();
    if (trimmed) {
      const exactMatch = visiblePickerItems.find(
        (item) => item.key.toUpperCase() === trimmed.toUpperCase() || item.id === trimmed,
      );
      if (exactMatch) {
        selectIssue(exactMatch);
      }
    }
  };

  const handleSubmit = async (e?: React.FormEvent) => {
    e?.preventDefault();
    setError(null);

    let seconds: number;
    try {
      seconds = parseDurationToSeconds(Number(hoursStr));
    } catch (err) {
      setError(err instanceof Error ? err.message : '工时时长无效');
      return;
    }

    if (!/^\d{4}-\d{2}-\d{2}$/.test(startDate.trim())) {
      setError('日期格式应为 YYYY-MM-DD（例如 2026-12-31）');
      return;
    }

    const normalizedTime = normalizeTime24(startTime);
    if (normalizedTime === null) {
      setError('开始时间格式应为 24 小时制 HH:mm（例如 09:30）');
      return;
    }

    setSubmitting(true);
    try {
      if (isEdit && state.editingItem) {
        await onSubmitUpdate({
          id: state.editingItem.id,
          startDate,
          startTime: normalizedTime || undefined,
          timeSpentSeconds: seconds,
          description: description.trim(),
        });
      } else {
        const keyOrId = selectedIssue?.key ?? manualKey.trim().toUpperCase();
        if (!keyOrId) {
          setError('请选择或输入 Jira 任务单号');
          setSubmitting(false);
          return;
        }
        const parsedId = selectedIssue?.id ? Number(selectedIssue.id) : undefined;
        await onSubmitCreate({
          issueKeyOrId: keyOrId,
          issueId: parsedId !== undefined && Number.isFinite(parsedId) ? parsedId : undefined,
          startDate,
          startTime: normalizedTime || undefined,
          timeSpentSeconds: seconds,
          description: description.trim(),
        });
      }
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存失败，请稍后重试');
    } finally {
      setSubmitting(false);
    }
  };

  const renderIssueOption = (issue: JiraIssue) => {
    const active = selectedIssue?.key.toUpperCase() === issue.key.toUpperCase();
    const isPinned = pinnedKeySet.has(issue.key.toUpperCase());
    const isSprint = Boolean(issue.isActiveSprint);
    return (
      <button
        key={issue.key}
        type="button"
        onClick={() => selectIssue(issue)}
        className={`relative w-full h-[34px] pl-2.5 pr-3 flex items-center gap-2 text-left transition-colors duration-100 ${
          active
            ? 'bg-[#F0F0EC]'
            : isSprint
              ? 'bg-[#F4F8FF]/70 hover:bg-[#ECF3FF]'
              : 'hover:bg-[#F5F5F3]'
        }`}
      >
        {isSprint && (
          <span
            aria-hidden="true"
            className="absolute left-0 top-0 bottom-0 w-[2.5px] bg-[#3B82F6]"
          />
        )}
        <span
          className={`shrink-0 w-[72px] text-center font-mono-num text-[10.5px] font-medium px-1.5 py-[1px] rounded-[4px] border ${
            isSprint
              ? 'text-[#3F3F46] bg-white/90 border-black/[0.08]'
              : 'text-[#3F3F46] bg-[#F4F4F1] border-[rgba(24,24,27,0.06)]'
          }`}
        >
          {issue.key}
        </span>
        <span className="text-[12px] text-[#18181B] truncate flex-1">{issue.summary}</span>
        {issue.isEpic && (
          <span className="shrink-0 text-[9px] font-semibold tracking-[0.04em] text-[#475569] bg-[#F1F5F9] px-1 leading-[14px] rounded-[3px]">
            EPIC
          </span>
        )}
        {issue.hintLabel && (
          <span className="shrink-0 text-[9.5px] font-medium text-[#71717A] bg-[#F4F4F1] px-1.5 leading-[15px] rounded-[3px]">
            {issue.hintLabel}
          </span>
        )}
        {isSprint && !issue.hintLabel && (
          <span
            title={issue.sprintName || '当前 Sprint'}
            className="w-[5.5px] h-[5.5px] rounded-full bg-[#3B82F6] shrink-0"
          />
        )}
        {isPinned && (
          <Pin
            className="w-[11px] h-[11px] shrink-0 text-[#D4821E] fill-[#D4821E]"
            strokeWidth={1.75}
          />
        )}
      </button>
    );
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="log-modal-title"
      className="fixed inset-0 z-[70] flex items-center justify-center bg-zinc-950/22 p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !submitting) onClose();
      }}
    >
      <div className="w-full max-w-[480px] surface-popover rounded-[14px] overflow-hidden">
        {/* Header */}
        <div className="px-4 py-3 border-b border-[rgba(24,24,27,0.06)] flex items-center justify-between">
          <h2
            id="log-modal-title"
            className="text-[14px] font-semibold tracking-[-0.01em] text-[#18181B]"
          >
            {isEdit ? '编辑工时' : '记录工时'}
          </h2>
          <button
            type="button"
            aria-label="关闭窗口"
            onClick={onClose}
            disabled={submitting}
            className="w-[26px] h-[26px] rounded-[6px] flex items-center justify-center text-[#71717A] hover:text-[#18181B] hover:bg-[#F4F4F1] transition-colors duration-120"
          >
            <X className="w-[15px] h-[15px]" strokeWidth={1.75} />
          </button>
        </div>

        {/* Form Body */}
        <form
          noValidate
          onSubmit={handleSubmit}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && !submitting) {
              e.preventDefault();
              void handleSubmit();
            }
          }}
          className="px-4 py-3.5 flex flex-col gap-3.5"
        >
          {/* Unified Smart 任务 Combobox or Locked Edit Display */}
          <div className="flex flex-col gap-1.5">
            <div className="flex items-center justify-between">
              <label className="text-[12px] font-medium text-[#52525B]">任务</label>
              {isEdit && <span className="text-[11px] text-[#A1A1AA]">不可更改</span>}
            </div>

            {isEdit && state.editingItem ? (
              <div className="h-[34px] px-2.5 rounded-[8px] bg-[#F5F5F3] border border-[rgba(24,24,27,0.08)] flex items-center gap-2 min-w-0">
                <span className="shrink-0 font-mono-num text-[11px] font-medium text-[#3F3F46] bg-white border border-[rgba(24,24,27,0.08)] px-1.5 py-[1px] rounded-[4px]">
                  {state.editingItem.issueKey}
                </span>
                <span className="text-[12.5px] text-[#52525B] truncate">
                  {state.editingItem.issueSummary}
                </span>
              </div>
            ) : (
              <div ref={pickerRef} className="relative">
                <div className="relative">
                  <button
                    type="button"
                    data-testid="modal-issue-picker"
                    onClick={() => setPickerOpen((o) => !o)}
                    className={`surface-control w-full h-[34px] pl-2.5 rounded-[8px] hover:border-[rgba(24,24,27,0.16)] flex items-center gap-2 text-left transition-colors duration-120 ${
                      hasSelection ? 'pr-12' : 'pr-8'
                    }`}
                  >
                    {selectedIssue ? (
                      <>
                        <span className="shrink-0 font-mono-num text-[11px] font-medium text-[#3F3F46] bg-[#F4F4F1] border border-[rgba(24,24,27,0.07)] px-1.5 py-[1px] rounded-[4px]">
                          {selectedIssue.key}
                        </span>
                        <span className="text-[12.5px] text-[#18181B] truncate flex-1">
                          {selectedIssue.summary}
                        </span>
                      </>
                    ) : manualKey ? (
                      <>
                        <span className="shrink-0 font-mono-num text-[11px] font-medium text-[#18181B] bg-[#F4F4F1] border border-[rgba(24,24,27,0.1)] px-1.5 py-[1px] rounded-[4px]">
                          {manualKey}
                        </span>
                        <span className="text-[10.5px] font-medium text-[#71717A] bg-[#F4F4F1] border border-[rgba(24,24,27,0.06)] px-1.5 py-[1px] rounded-[4px]">
                          手动单号
                        </span>
                        <span className="flex-1" />
                      </>
                    ) : (
                      <span className="text-[12.5px] text-[#A1A1AA] flex-1">选择任务…</span>
                    )}
                  </button>

                  {hasSelection && (
                    <button
                      type="button"
                      aria-label="清除所选任务"
                      onClick={handleClearSelection}
                      className="w-[20px] h-[20px] rounded-[4px] flex items-center justify-center text-[#A1A1AA] hover:text-[#18181B] hover:bg-[#F4F4F1] absolute right-7 top-1/2 -translate-y-1/2 transition-colors duration-100"
                    >
                      <X className="w-[12.5px] h-[12.5px]" strokeWidth={1.85} />
                    </button>
                  )}

                  <ChevronsUpDown
                    className="w-[14px] h-[14px] text-[#A1A1AA] absolute right-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
                    strokeWidth={1.75}
                  />
                </div>

                {pickerOpen && (
                  <div className="surface-popover absolute left-0 right-0 top-[38px] z-30 rounded-[10px] overflow-hidden">
                    <div className="flex items-center gap-1.5 px-2 py-1.5 border-b border-[rgba(24,24,27,0.06)] bg-[#FAFAF8]">
                      <div className="relative flex-1 min-w-0">
                        <Search
                          className="w-[13px] h-[13px] text-[#A1A1AA] absolute left-2 top-1/2 -translate-y-1/2 pointer-events-none"
                          strokeWidth={1.75}
                        />
                        <input
                          type="text"
                          autoFocus
                          data-testid="picker-search-input"
                          value={pickerQuery}
                          onChange={(e) => setPickerQuery(e.target.value)}
                          onKeyDown={handlePickerSearchKeyDown}
                          placeholder={
                            pickerTab === 'epics' ? '搜索或查找新 Epic…' : '筛选单号或标题…'
                          }
                          className="w-full h-[28px] pl-7 pr-6 rounded-[6px] bg-white border border-[rgba(24,24,27,0.08)] text-[12px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.28)] focus:outline-none"
                        />
                        {pickerTab === 'epics' && epicSearching && (
                          <Loader2 className="w-[12px] h-[12px] text-[#A1A1AA] animate-spin absolute right-2 top-1/2 -translate-y-1/2" />
                        )}
                      </div>

                      <div className="inline-flex items-center p-[2.5px] rounded-[8px] bg-[#E8E8E3]/85 border border-[rgba(24,24,27,0.07)] shrink-0">
                        <button
                          type="button"
                          data-testid="picker-tab-tasks"
                          onClick={() => setPickerTab('tasks')}
                          className={`h-[23px] px-2.5 rounded-[6px] text-[11px] font-medium transition-all duration-100 ${
                            pickerTab === 'tasks'
                              ? 'bg-white text-[#18181B] shadow-[0_1px_2px_rgba(24,24,27,0.06)]'
                              : 'text-[#52525B] hover:text-[#18181B]'
                          }`}
                        >
                          任务
                        </button>
                        <button
                          type="button"
                          data-testid="picker-tab-epics"
                          onClick={() => setPickerTab('epics')}
                          className={`h-[23px] px-2.5 rounded-[6px] text-[11px] font-medium transition-all duration-100 ${
                            pickerTab === 'epics'
                              ? 'bg-white text-[#18181B] shadow-[0_1px_2px_rgba(24,24,27,0.06)]'
                              : 'text-[#52525B] hover:text-[#18181B]'
                          }`}
                        >
                          Epic
                        </button>
                      </div>
                    </div>

                    <div className="max-h-[256px] desktop-scroll pb-1">
                      {manualCandidate && (
                        <button
                          type="button"
                          data-testid="picker-use-manual-key"
                          onClick={() => selectManualKey(manualCandidate)}
                          className="w-full h-[36px] px-2.5 flex items-center justify-between gap-2 text-left bg-[#FAF9F7] hover:bg-[#F0F0EC] border-b border-[rgba(24,24,27,0.06)] transition-colors duration-100"
                        >
                          <span className="flex items-center gap-2 min-w-0 text-[12px] text-[#18181B]">
                            <span className="font-medium">使用单号</span>
                            <span className="font-mono-num text-[11px] font-medium text-[#18181B] bg-white border border-[rgba(24,24,27,0.1)] px-1.5 py-[1px] rounded-[4px]">
                              {manualCandidate}
                            </span>
                          </span>
                          <CornerDownLeft
                            className="w-[12.5px] h-[12.5px] text-[#A1A1AA] shrink-0"
                            strokeWidth={1.75}
                          />
                        </button>
                      )}

                      {pickerTab === 'epics' ? (
                        epicSearching && displayedEpics.length === 0 ? (
                          <div className="py-5 flex items-center justify-center gap-1.5 text-[12px] text-[#A1A1AA]">
                            <Loader2 className="w-[12.5px] h-[12.5px] animate-spin" />
                            <span>搜索中…</span>
                          </div>
                        ) : displayedEpics.length === 0 ? (
                          !manualCandidate && (
                            <div className="py-5 text-center text-[12px] text-[#A1A1AA]">
                              未找到匹配 Epic
                            </div>
                          )
                        ) : (
                          <div className="divide-y divide-[rgba(24,24,27,0.04)]">
                            {displayedEpics.map(renderIssueOption)}
                          </div>
                        )
                      ) : taskGroups.length === 0 ? (
                        !manualCandidate && (
                          <div className="py-5 text-center text-[12px] text-[#A1A1AA]">
                            未找到匹配任务
                          </div>
                        )
                      ) : (
                        taskGroups.map((group) => (
                          <div key={group.title}>
                            <div className="px-2.5 pt-2 pb-1 text-[10.5px] font-medium text-[#9E9EA6] bg-white sticky top-0 z-10">
                              {group.title}
                            </div>
                            <div className="divide-y divide-[rgba(24,24,27,0.04)]">
                              {group.items.map(renderIssueOption)}
                            </div>
                          </div>
                        ))
                      )}
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>

          {/* Date (Anchored custom DatePickerPopover) + Start Time */}
          <div className="grid grid-cols-2 gap-3">
            <div className="flex flex-col gap-1.5">
              <label htmlFor="modal-date" className="text-[12px] font-medium text-[#52525B]">
                日期
              </label>
              <div ref={dateFieldRef} className="relative">
                <input
                  id="modal-date"
                  type="text"
                  inputMode="numeric"
                  maxLength={10}
                  value={startDate}
                  onChange={(e) => setStartDate(e.target.value)}
                  placeholder="YYYY-MM-DD"
                  className="surface-control w-full h-[34px] pl-2.5 pr-8 rounded-[8px] font-mono-num tabular-nums text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.35)] focus:outline-none"
                />
                <button
                  type="button"
                  data-testid="modal-date-trigger"
                  aria-label="选择日期"
                  title="打开日历"
                  onClick={() => {
                    setPickerOpen(false);
                    setDatePickerOpen((o) => !o);
                  }}
                  className={`w-[26px] h-[26px] rounded-[5px] flex items-center justify-center absolute right-1 top-1/2 -translate-y-1/2 transition-colors duration-120 ${
                    datePickerOpen
                      ? 'bg-[#ECEBE6] text-[#18181B]'
                      : 'text-[#71717A] hover:text-[#18181B] hover:bg-[#F4F4F1]'
                  }`}
                >
                  <Calendar className="w-[13.5px] h-[13.5px]" strokeWidth={1.75} />
                </button>
              </div>
              {datePickerOpen && (
                <DatePickerPopover
                  anchorRef={dateFieldRef}
                  value={startDate}
                  onSelect={(next) => setStartDate(next)}
                  onClose={() => setDatePickerOpen(false)}
                />
              )}
            </div>

            <div className="flex flex-col gap-1.5">
              <label htmlFor="modal-time" className="text-[12px] font-medium text-[#52525B]">
                开始时间 <span className="text-[#A1A1AA] font-normal">可选</span>
              </label>
              <input
                id="modal-time"
                type="text"
                inputMode="numeric"
                maxLength={5}
                value={startTime}
                onChange={(e) => setStartTime(e.target.value)}
                onBlur={() => {
                  const normalized = normalizeTime24(startTime);
                  if (normalized !== null) setStartTime(normalized);
                }}
                placeholder="09:30"
                className="surface-control h-[34px] px-2.5 rounded-[8px] font-mono-num tabular-nums text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.35)] focus:outline-none"
              />
            </div>
          </div>

          {/* Duration 0.5h–5h Uniform Snap Slider + Numeric Input + Balanced Fill Cards */}
          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between">
              <label htmlFor="modal-hours" className="text-[12px] font-medium text-[#52525B]">
                耗时
              </label>
              <div className="relative w-[78px] shrink-0">
                <input
                  id="modal-hours"
                  type="number"
                  step="any"
                  min="0.01"
                  max="24"
                  value={hoursStr}
                  onChange={(e) => setHoursStr(e.target.value)}
                  className="surface-control w-full h-[28px] pl-2 pr-6 rounded-[7px] font-mono-num tabular-nums text-[12.5px] font-semibold text-[#18181B] text-right focus:border-[rgba(24,24,27,0.35)] focus:outline-none"
                />
                <span className="absolute right-2 top-1/2 -translate-y-1/2 text-[11.5px] font-medium text-[#A1A1AA] pointer-events-none">
                  h
                </span>
              </div>
            </div>

            {(() => {
              const clamped = Number.isFinite(numericHours)
                ? Math.min(SLIDER_MAX, Math.max(SLIDER_MIN, numericHours))
                : SLIDER_MIN;
              const pct = ((clamped - SLIDER_MIN) / (SLIDER_MAX - SLIDER_MIN)) * 100;

              return (
                <div data-testid="duration-slider-wrap" className="px-[2px]">
                  <div className="relative h-[22px] flex items-center select-none">
                    {/* Background rail */}
                    <div className="pointer-events-none absolute left-[10px] right-[10px] h-[4px] rounded-full bg-[#E8E8E3]" />

                    {/* Active fill bar */}
                    <div
                      className="pointer-events-none absolute left-[10px] h-[4px] rounded-full bg-[#18181B] transition-[width] duration-75"
                      style={{ width: `calc((100% - 20px) * ${pct / 100})` }}
                    />

                    {/* Subtle uniform tick dots */}
                    {SLIDER_TICKS.map((v) => {
                      const tickPct = ((v - SLIDER_MIN) / (SLIDER_MAX - SLIDER_MIN)) * 100;
                      const insideFill = v <= clamped + 0.001;
                      return (
                        <span
                          key={v}
                          aria-hidden="true"
                          className={`pointer-events-none absolute top-1/2 -translate-y-1/2 -translate-x-1/2 w-[3px] h-[3px] rounded-full ${
                            insideFill ? 'bg-white/60' : 'bg-[#CECEC7]'
                          }`}
                          style={{ left: `calc(10px + (100% - 20px) * ${tickPct / 100})` }}
                        />
                      );
                    })}

                    {/* Tactile circular thumb */}
                    <div
                      data-testid="duration-slider-thumb"
                      aria-hidden="true"
                      className="pointer-events-none absolute top-1/2 -translate-y-1/2 -translate-x-1/2 w-[16px] h-[16px] rounded-full bg-white border-[1.5px] border-[#18181B] shadow-[0_1px_3px_rgba(24,24,27,0.22)] transition-[left] duration-75"
                      style={{ left: `calc(10px + (100% - 20px) * ${pct / 100})` }}
                    />

                    {/* Accessible native range input */}
                    <input
                      type="range"
                      data-testid="duration-slider"
                      min={SLIDER_MIN}
                      max={SLIDER_MAX}
                      step={SLIDER_STEP}
                      value={clamped}
                      onChange={(e) => setHoursStr(e.target.value)}
                      aria-label="工时时长滑块"
                      className="absolute inset-0 w-full h-full opacity-0 cursor-pointer m-0"
                    />
                  </div>

                  {/* Clickable tick labels */}
                  <div className="relative h-[18px] mx-[10px] mt-0.5">
                    {SLIDER_TICKS.map((v) => {
                      const tickPct = ((v - SLIDER_MIN) / (SLIDER_MAX - SLIDER_MIN)) * 100;
                      const active = Math.abs(numericHours - v) < 0.001;
                      return (
                        <button
                          key={v}
                          type="button"
                          data-testid={`duration-chip-${v}`}
                          onClick={() => setHoursStr(String(v))}
                          style={{ left: `${tickPct}%` }}
                          className={`absolute top-0 -translate-x-1/2 px-1 h-[18px] inline-flex items-center justify-center rounded-[4px] font-mono-num tabular-nums text-[11px] leading-none transition-colors duration-100 ${
                            active
                              ? 'text-[#18181B] font-semibold'
                              : 'text-[#9A9AA2] hover:text-[#18181B] font-normal'
                          }`}
                        >
                          {v}
                        </button>
                      );
                    })}
                  </div>
                </div>
              );
            })()}

            {showFillRow && (
              <div
                data-testid="duration-row-2"
                className={`grid gap-2 mt-0.5 ${
                  normalFillHours > 0 && overtimeFillHours > 0 ? 'grid-cols-2' : 'grid-cols-1'
                }`}
              >
                {normalFillHours > 0 && (() => {
                  const isNormalActive = Math.abs(numericHours - normalFillHours) < 0.001;
                  return (
                    <button
                      type="button"
                      data-testid="fill-normal"
                      onClick={() => setHoursStr(String(normalFillHours))}
                      className={`h-[34px] px-3 rounded-[8px] border flex items-center justify-between gap-2 text-[12px] transition-all duration-120 whitespace-nowrap ${
                        isNormalActive
                          ? 'bg-[#FEF3DF] border-[#C97A1B] text-[#7C4408] shadow-[0_0_0_1px_rgba(201,122,27,0.18)]'
                          : 'bg-[#FDF8EF] border-[#EDD8B6] text-[#9A5B13] hover:border-[#D4821E]'
                      }`}
                    >
                      <span className="inline-flex items-center gap-1.5 font-medium">
                        {isNormalActive && (
                          <Check className="w-[12.5px] h-[12.5px] shrink-0" strokeWidth={2.25} />
                        )}
                        <span>{isEdit ? '不加班调至' : '不加班补满'}</span>
                      </span>
                      <span className="font-mono-num tabular-nums font-semibold">
                        {formatHours(normalFillSeconds)}
                      </span>
                    </button>
                  );
                })()}

                {overtimeFillHours > 0 && (() => {
                  const isOvertimeActive = Math.abs(numericHours - overtimeFillHours) < 0.001;
                  return (
                    <button
                      type="button"
                      data-testid="fill-overtime"
                      onClick={() => setHoursStr(String(overtimeFillHours))}
                      className={`h-[34px] px-3 rounded-[8px] border flex items-center justify-between gap-2 text-[12px] transition-all duration-120 whitespace-nowrap ${
                        isOvertimeActive
                          ? 'bg-[#EFEFEA] border-[#18181B] text-[#18181B] shadow-[0_0_0_1px_rgba(24,24,27,0.12)]'
                          : 'bg-[#F7F7F4] border-[rgba(24,24,27,0.09)] text-[#3F3F46] hover:border-[rgba(24,24,27,0.22)] hover:bg-[#F2F2EE]'
                      }`}
                    >
                      <span className="inline-flex items-center gap-1.5 font-medium">
                        {isOvertimeActive && (
                          <Check className="w-[12.5px] h-[12.5px] shrink-0" strokeWidth={2.25} />
                        )}
                        <span>{isEdit ? '加班调至' : '加班补满'}</span>
                      </span>
                      <span className="font-mono-num tabular-nums font-semibold">
                        {formatHours(overtimeFillSeconds)}
                      </span>
                    </button>
                  );
                })()}
              </div>
            )}
          </div>

          {/* Description */}
          <div className="flex flex-col gap-1.5">
            <label htmlFor="modal-description" className="text-[12px] font-medium text-[#52525B]">
              工作内容
            </label>
            <textarea
              ref={descRef}
              id="modal-description"
              data-testid="modal-description"
              rows={3}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="简述完成的工作内容…"
              className="surface-control w-full px-2.5 py-2 rounded-[8px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] resize-none focus:border-[rgba(24,24,27,0.35)] focus:outline-none"
            />
          </div>

          {/* Inline error */}
          {error && (
            <div className="px-2.5 py-2 rounded-[7px] bg-[#FEF2F2] border border-[#FECACA] text-[#B91C1C] text-[12px]">
              {error}
            </div>
          )}

          {/* Footer */}
          <div className="pt-1 flex items-center justify-between gap-2">
            <span className="text-[11px] text-[#A1A1AA]">
              <kbd className="font-mono-num">Esc</kbd> 取消 ·{' '}
              <kbd className="font-mono-num">{isMac ? '⌘↵' : 'Ctrl+↵'}</kbd> 提交
            </span>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={onClose}
                disabled={submitting}
                className="surface-control h-[32px] px-3 rounded-[8px] hover:bg-[#F4F4F1] text-[#52525B] hover:text-[#18181B] text-[12.5px] font-medium transition-colors duration-120"
              >
                取消
              </button>
              <button
                type="submit"
                data-testid="modal-submit"
                disabled={submitting}
                className="h-[32px] px-3.5 rounded-[8px] bg-[#18181B] hover:bg-[#27272A] text-white text-[12.5px] font-medium inline-flex items-center gap-1.5 shadow-[0_1px_2px_rgba(24,24,27,0.18)] transition-colors duration-120 disabled:opacity-60"
              >
                {submitting && <Loader2 className="w-[13.5px] h-[13.5px] animate-spin" />}
                <span>{isEdit ? '保存修改' : '提交工时'}</span>
              </button>
            </div>
          </div>
        </form>
      </div>
    </div>
  );
};
