import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Check, ChevronDown, Loader2, Search, X } from 'lucide-react';
import type {
  JiraCreateIssueInput,
  JiraCreateMeta,
  JiraFieldOption,
  JiraIssue,
  JiraSprintOption,
  JiraTransitionField,
} from '../shared/types';

interface CreateIssueModalProps {
  epicIssues: JiraIssue[];
  onLoadCreateMeta: (projectKey?: string, issueTypeId?: string) => Promise<JiraCreateMeta>;
  onLoadSprints: (projectKey?: string, query?: string) => Promise<JiraSprintOption[]>;
  onSearchEpics: (query: string) => Promise<JiraIssue[]>;
  onClose: () => void;
  onSubmit: (input: JiraCreateIssueInput) => Promise<void>;
}

function getOptKey(opt: JiraFieldOption): string {
  if (opt.id !== undefined && opt.id !== '') return String(opt.id);
  if (opt.name !== undefined && opt.name !== '') return String(opt.name);
  return String(opt.value ?? '');
}

function getOptLabel(opt: JiraFieldOption): string {
  return opt.name || opt.value || opt.id || '';
}

function toOptPayload(opt: JiraFieldOption): Record<string, string> {
  if (opt.id !== undefined && opt.id !== '') return { id: opt.id };
  if (opt.name !== undefined && opt.name !== '') return { name: opt.name };
  return { value: opt.value ?? '' };
}

export const CreateIssueModal: React.FC<CreateIssueModalProps> = ({
  epicIssues,
  onLoadCreateMeta,
  onLoadSprints,
  onSearchEpics,
  onClose,
  onSubmit,
}) => {
  const isMac = useMemo(() => {
    if (typeof navigator === 'undefined') return false;
    return /mac|iphone|ipad|ipod/i.test(navigator.platform || navigator.userAgent);
  }, []);

  const [meta, setMeta] = useState<JiraCreateMeta | null>(null);
  const [metaLoading, setMetaLoading] = useState(true);
  const [metaError, setMetaError] = useState<string | null>(null);

  const [projectKey, setProjectKey] = useState('');
  const [issueTypeId, setIssueTypeId] = useState('');
  const [summary, setSummary] = useState('');
  const [description, setDescription] = useState('');
  const [assignToMe, setAssignToMe] = useState(true);
  const [customValues, setCustomValues] = useState<Record<string, string | string[]>>({});

  // Epic picker
  const [selectedEpic, setSelectedEpic] = useState<JiraIssue | null>(null);
  const [epicOpen, setEpicOpen] = useState(false);
  const [epicQuery, setEpicQuery] = useState('');
  const [epicResults, setEpicResults] = useState<JiraIssue[]>(() =>
    epicIssues.filter((i) => i.isEpic),
  );
  const [epicSearching, setEpicSearching] = useState(false);
  const epicWrapRef = useRef<HTMLDivElement>(null);
  const epicDebounceRef = useRef<number | null>(null);

  // Sprint picker
  const [selectedSprint, setSelectedSprint] = useState<JiraSprintOption | null>(null);
  const [sprintOpen, setSprintOpen] = useState(false);
  const [sprintQuery, setSprintQuery] = useState('');
  const [sprintOptions, setSprintOptions] = useState<JiraSprintOption[]>([]);
  const [sprintLoading, setSprintLoading] = useState(false);
  const sprintWrapRef = useRef<HTMLDivElement>(null);
  const sprintDebounceRef = useRef<number | null>(null);

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const summaryRef = useRef<HTMLInputElement>(null);

  const applyMeta = useCallback((data: JiraCreateMeta) => {
    setMeta(data);
    setProjectKey(data.projectKey);
    setIssueTypeId(data.issueTypeId);
    setCustomValues((prev) => {
      const next: Record<string, string | string[]> = {};
      for (const f of data.requiredFields) {
        if (prev[f.key] !== undefined) {
          next[f.key] = prev[f.key];
        } else if (f.schemaType === 'array') {
          next[f.key] = [];
        } else if (f.defaultValue && typeof f.defaultValue === 'object') {
          const rec = f.defaultValue as Record<string, unknown>;
          next[f.key] = String(rec.id ?? rec.name ?? rec.value ?? '');
        } else if (f.defaultValue !== undefined && f.defaultValue !== null) {
          next[f.key] = String(f.defaultValue);
        } else {
          next[f.key] = '';
        }
      }
      return next;
    });
  }, []);

  const fetchMeta = useCallback(
    async (pk?: string, it?: string) => {
      setMetaLoading(true);
      setMetaError(null);
      try {
        const data = await onLoadCreateMeta(pk, it);
        applyMeta(data);
        return data;
      } catch (err) {
        setMetaError(err instanceof Error ? err.message : '加载创建配置失败');
        return null;
      } finally {
        setMetaLoading(false);
      }
    },
    [applyMeta, onLoadCreateMeta],
  );

  const fetchSprints = useCallback(
    async (pk: string, q = '') => {
      setSprintLoading(true);
      try {
        const list = await onLoadSprints(pk, q);
        setSprintOptions(list);
      } catch {
        setSprintOptions([]);
      } finally {
        setSprintLoading(false);
      }
    },
    [onLoadSprints],
  );

  useEffect(() => {
    let alive = true;
    void fetchMeta().then((data) => {
      if (!alive || !data) return;
      if (data.projectKey) {
        void fetchSprints(data.projectKey, '');
      }
      window.setTimeout(() => summaryRef.current?.focus(), 40);
    });
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !submitting) {
        if (epicOpen) {
          setEpicOpen(false);
          return;
        }
        if (sprintOpen) {
          setSprintOpen(false);
          return;
        }
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [epicOpen, onClose, sprintOpen, submitting]);

  useEffect(() => {
    const onMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (epicOpen && epicWrapRef.current && !epicWrapRef.current.contains(target)) {
        setEpicOpen(false);
      }
      if (sprintOpen && sprintWrapRef.current && !sprintWrapRef.current.contains(target)) {
        setSprintOpen(false);
      }
    };
    document.addEventListener('mousedown', onMouseDown);
    return () => document.removeEventListener('mousedown', onMouseDown);
  }, [epicOpen, sprintOpen]);

  useEffect(() => {
    return () => {
      if (epicDebounceRef.current) window.clearTimeout(epicDebounceRef.current);
      if (sprintDebounceRef.current) window.clearTimeout(sprintDebounceRef.current);
    };
  }, []);

  const handleProjectChange = (nextPK: string) => {
    setProjectKey(nextPK);
    setSelectedSprint(null);
    setSprintQuery('');
    void fetchMeta(nextPK, '');
    void fetchSprints(nextPK, '');
  };

  const handleTypeChange = (nextTypeId: string) => {
    setIssueTypeId(nextTypeId);
    void fetchMeta(projectKey, nextTypeId);
  };

  const handleEpicQueryChange = (q: string) => {
    setEpicQuery(q);
    if (epicDebounceRef.current) window.clearTimeout(epicDebounceRef.current);
    epicDebounceRef.current = window.setTimeout(async () => {
      setEpicSearching(true);
      try {
        const list = await onSearchEpics(q);
        setEpicResults(list.filter((i) => i.isEpic || !q.trim()));
      } catch {
        // keep prior list
      } finally {
        setEpicSearching(false);
      }
    }, 220);
  };

  const handleSprintQueryChange = (q: string) => {
    setSprintQuery(q);
    if (sprintDebounceRef.current) window.clearTimeout(sprintDebounceRef.current);
    sprintDebounceRef.current = window.setTimeout(() => {
      void fetchSprints(projectKey, q);
    }, 200);
  };

  const recommendedSprints = useMemo(
    () => sprintOptions.filter((s) => s.recommended),
    [sprintOptions],
  );
  const otherSprints = useMemo(
    () => sprintOptions.filter((s) => !s.recommended),
    [sprintOptions],
  );

  const requiredFields: JiraTransitionField[] = meta?.requiredFields ?? [];

  const missingRequired = useMemo(() => {
    return requiredFields.filter((f) => {
      const v = customValues[f.key];
      if (Array.isArray(v)) return v.length === 0;
      return !v || !v.trim();
    });
  }, [customValues, requiredFields]);

  const buildCustomPayload = (): Record<string, unknown> => {
    const out: Record<string, unknown> = {};
    for (const f of requiredFields) {
      const raw = customValues[f.key];
      const hasOpts = Array.isArray(f.allowedValues) && f.allowedValues.length > 0;
      if (f.schemaType === 'array') {
        const arr = Array.isArray(raw) ? raw : [];
        if (arr.length === 0) continue;
        out[f.key] = hasOpts
          ? arr.map((k) => {
              const m = f.allowedValues!.find((o) => getOptKey(o) === k);
              return m ? toOptPayload(m) : { id: k };
            })
          : arr;
        continue;
      }
      const str = typeof raw === 'string' ? raw.trim() : '';
      if (!str) continue;
      if (hasOpts) {
        const m = f.allowedValues!.find((o) => getOptKey(o) === str);
        out[f.key] = m ? toOptPayload(m) : { id: str };
      } else if (f.schemaType === 'number') {
        const num = Number(str);
        if (Number.isFinite(num)) out[f.key] = num;
      } else {
        out[f.key] = str;
      }
    }
    return out;
  };

  const handleSubmit = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (submitting) return;
    if (!projectKey) {
      setError('请选择项目');
      return;
    }
    if (!summary.trim()) {
      setError('请填写任务标题');
      summaryRef.current?.focus();
      return;
    }
    if (missingRequired.length > 0) {
      setError(`请填写必填项：${missingRequired.map((f) => f.name).join('、')}`);
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const issueType = meta?.issueTypes.find((t) => t.id === issueTypeId);
      await onSubmit({
        projectKey,
        issueTypeId,
        issueTypeName: issueType?.name,
        summary: summary.trim(),
        description: description.trim() || undefined,
        assignToMe,
        epicKey: selectedEpic?.key,
        sprintId: selectedSprint?.id,
        fields: Object.keys(buildCustomPayload()).length > 0 ? buildCustomPayload() : undefined,
      });
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '创建任务失败');
    } finally {
      setSubmitting(false);
    }
  };

  const renderSprintRow = (sp: JiraSprintOption) => {
    const active = selectedSprint?.id === sp.id;
    return (
      <button
        key={sp.id}
        type="button"
        data-testid={`sprint-option-${sp.id}`}
        onClick={() => {
          setSelectedSprint(sp);
          setSprintOpen(false);
        }}
        className={`w-full px-2.5 py-[6px] flex items-center justify-between gap-2 text-left transition-colors duration-100 ${
          active ? 'bg-[#F4F8FF]' : 'hover:bg-[#F5F5F3]'
        }`}
      >
        <span className="text-[12px] text-[#18181B] font-medium truncate">{sp.name}</span>
        <span className="flex items-center gap-1 shrink-0">
          {sp.matchReason ? (
            <span
              className={`h-[17px] px-1.5 rounded-[4px] text-[10px] font-medium inline-flex items-center leading-none ${
                sp.state === 'active'
                  ? 'bg-[#E8F0FE] text-[#2563EB]'
                  : 'bg-[#F4F4F5] text-[#52525B]'
              }`}
            >
              {sp.matchReason}
            </span>
          ) : sp.state === 'active' ? (
            <span className="h-[17px] px-1.5 rounded-[4px] bg-[#E8F0FE] text-[#2563EB] text-[10px] font-medium inline-flex items-center leading-none">
              进行中
            </span>
          ) : null}
          {active && <Check className="w-[12px] h-[12px] text-[#18181B]" strokeWidth={2.4} />}
        </span>
      </button>
    );
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="create-issue-title"
      data-testid="create-issue-modal"
      className="fixed inset-0 z-[75] flex items-center justify-center bg-zinc-950/25 p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !submitting) onClose();
      }}
    >
      <div className="w-full max-w-[540px] surface-popover rounded-[14px] overflow-visible">
        <div className="px-5 py-3.5 border-b border-[rgba(24,24,27,0.06)] flex items-center justify-between gap-2">
          <h2 id="create-issue-title" className="text-[14.5px] font-semibold tracking-[-0.015em] text-[#18181B]">
            新建任务
          </h2>
          <button
            type="button"
            aria-label="关闭窗口"
            disabled={submitting}
            onClick={onClose}
            className="w-[26px] h-[26px] rounded-[6px] flex items-center justify-center text-[#71717A] hover:text-[#18181B] hover:bg-[#F4F4F1] transition-colors duration-120"
          >
            <X className="w-[15px] h-[15px]" strokeWidth={1.75} />
          </button>
        </div>

        <form
          onSubmit={handleSubmit}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && !submitting) {
              e.preventDefault();
              void handleSubmit();
            }
          }}
          className="px-5 py-3.5 flex flex-col gap-3"
        >
          {metaError && (
            <div className="px-3 py-2 rounded-[7px] bg-[#FEF2F2] border border-[#FECACA] text-[#B91C1C] text-[12px]">
              {metaError}
            </div>
          )}

          {/* Row 1: Project & Issue Type */}
          <div className="grid grid-cols-2 gap-3">
            <div className="flex flex-col gap-1">
              <label htmlFor="ci-project" className="text-[11.5px] font-medium text-[#52525B]">
                项目
              </label>
              <div className="relative">
                <select
                  id="ci-project"
                  data-testid="create-project-select"
                  value={projectKey}
                  disabled={metaLoading}
                  onChange={(e) => handleProjectChange(e.target.value)}
                  className="surface-control w-full h-[34px] pl-2.5 pr-7 rounded-[8px] text-[12.5px] text-[#18181B] appearance-none focus:border-[rgba(24,24,27,0.34)] focus:outline-none disabled:opacity-60"
                >
                  {metaLoading && !meta ? (
                    <option value="">加载中…</option>
                  ) : (
                    (meta?.projects ?? []).map((p) => (
                      <option key={p.key} value={p.key}>
                        {p.key} · {p.name}
                      </option>
                    ))
                  )}
                </select>
                <ChevronDown
                  className="w-[13px] h-[13px] text-[#A1A1AA] absolute right-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
                  strokeWidth={1.8}
                />
              </div>
            </div>

            <div className="flex flex-col gap-1">
              <label htmlFor="ci-type" className="text-[11.5px] font-medium text-[#52525B]">
                类型
              </label>
              <div className="relative">
                <select
                  id="ci-type"
                  data-testid="create-type-select"
                  value={issueTypeId}
                  disabled={metaLoading || !meta?.issueTypes.length}
                  onChange={(e) => handleTypeChange(e.target.value)}
                  className="surface-control w-full h-[34px] pl-2.5 pr-7 rounded-[8px] text-[12.5px] text-[#18181B] appearance-none focus:border-[rgba(24,24,27,0.34)] focus:outline-none disabled:opacity-60"
                >
                  {(meta?.issueTypes ?? []).map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.name}
                    </option>
                  ))}
                </select>
                <ChevronDown
                  className="w-[13px] h-[13px] text-[#A1A1AA] absolute right-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
                  strokeWidth={1.8}
                />
              </div>
            </div>
          </div>

          {/* Row 2: Summary */}
          <div className="flex flex-col gap-1">
            <label htmlFor="ci-summary" className="text-[11.5px] font-medium text-[#52525B]">
              标题
            </label>
            <input
              ref={summaryRef}
              id="ci-summary"
              data-testid="create-summary-input"
              type="text"
              value={summary}
              onChange={(e) => {
                setSummary(e.target.value);
                if (error) setError(null);
              }}
              placeholder="简明描述要完成的任务…"
              className="surface-control h-[35px] px-3 rounded-[8px] text-[13px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.36)] focus:outline-none"
            />
          </div>

          {/* Row 3: Epic & Smart Sprint */}
          <div className="grid grid-cols-2 gap-3">
            {/* Epic */}
            <div ref={epicWrapRef} className="relative flex flex-col gap-1">
              <span className="text-[11.5px] font-medium text-[#52525B]">Epic</span>
              <button
                type="button"
                data-testid="create-epic-trigger"
                onClick={() => {
                  setSprintOpen(false);
                  setEpicOpen((o) => !o);
                }}
                className={`surface-control h-[34px] px-2.5 rounded-[8px] flex items-center justify-between gap-2 text-left text-[12.5px] transition-colors ${
                  epicOpen ? 'border-[rgba(24,24,27,0.3)]' : 'hover:bg-[#FAF9F7]'
                }`}
              >
                <span className={`truncate ${selectedEpic ? 'text-[#18181B]' : 'text-[#A1A1AA]'}`}>
                  {selectedEpic ? `${selectedEpic.key} · ${selectedEpic.summary}` : '不关联 Epic'}
                </span>
                <span className="flex items-center gap-1 shrink-0">
                  {selectedEpic && (
                    <span
                      role="button"
                      tabIndex={0}
                      aria-label="清除 Epic"
                      onClick={(e) => {
                        e.stopPropagation();
                        setSelectedEpic(null);
                      }}
                      className="w-[16px] h-[16px] rounded-[4px] flex items-center justify-center text-[#A1A1AA] hover:text-[#18181B] hover:bg-[#EEEEEA]"
                    >
                      <X className="w-[11px] h-[11px]" strokeWidth={2} />
                    </span>
                  )}
                  <ChevronDown className="w-[13px] h-[13px] text-[#A1A1AA]" strokeWidth={1.8} />
                </span>
              </button>

              {epicOpen && (
                <div className="surface-popover absolute left-0 right-0 top-[calc(100%+4px)] z-[85] rounded-[10px] overflow-hidden">
                  <div className="p-2 border-b border-[rgba(24,24,27,0.06)]">
                    <div className="relative">
                      <Search className="w-[12.5px] h-[12.5px] text-[#A1A1AA] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                      <input
                        type="text"
                        value={epicQuery}
                        onChange={(e) => handleEpicQueryChange(e.target.value)}
                        placeholder="搜索 Epic…"
                        className="w-full h-[28px] pl-7 pr-2 rounded-[6px] bg-[#F5F5F3] text-[12px] text-[#18181B] placeholder:text-[#A1A1AA] focus:outline-none"
                      />
                    </div>
                  </div>
                  <div className="max-h-[190px] desktop-scroll py-1">
                    {epicSearching ? (
                      <div className="px-3 py-3 text-[12px] text-[#71717A] flex items-center gap-1.5">
                        <Loader2 className="w-[12px] h-[12px] animate-spin" />
                        <span>搜索中…</span>
                      </div>
                    ) : epicResults.length === 0 ? (
                      <div className="px-3 py-3 text-[12px] text-[#A1A1AA]">未找到相关 Epic</div>
                    ) : (
                      epicResults.map((ep) => {
                        const active = selectedEpic?.key === ep.key;
                        return (
                          <button
                            key={ep.key}
                            type="button"
                            onClick={() => {
                              setSelectedEpic(ep);
                              setEpicOpen(false);
                            }}
                            className={`w-full px-2.5 py-[6px] flex items-center gap-2 text-left transition-colors ${
                              active ? 'bg-[#F4F8FF]' : 'hover:bg-[#F5F5F3]'
                            }`}
                          >
                            <span className="font-mono-num text-[10.5px] text-[#52525B] bg-[#F4F4F1] px-1 py-[1px] rounded-[4px] shrink-0">
                              {ep.key}
                            </span>
                            <span className="text-[12px] text-[#18181B] truncate flex-1">
                              {ep.summary}
                            </span>
                            {active && <Check className="w-[12px] h-[12px] text-[#18181B] shrink-0" />}
                          </button>
                        );
                      })
                    )}
                  </div>
                </div>
              )}
            </div>

            {/* Sprint */}
            <div ref={sprintWrapRef} className="relative flex flex-col gap-1">
              <span className="text-[11.5px] font-medium text-[#52525B]">Sprint</span>
              <button
                type="button"
                data-testid="create-sprint-trigger"
                onClick={() => {
                  setEpicOpen(false);
                  setSprintOpen((o) => !o);
                }}
                className={`surface-control h-[34px] px-2.5 rounded-[8px] flex items-center justify-between gap-2 text-left text-[12.5px] transition-colors ${
                  sprintOpen ? 'border-[rgba(24,24,27,0.3)]' : 'hover:bg-[#FAF9F7]'
                }`}
              >
                <span
                  title={selectedSprint?.name}
                  className={`truncate ${selectedSprint ? 'text-[#18181B]' : 'text-[#A1A1AA]'}`}
                >
                  {selectedSprint ? selectedSprint.name : '暂不放入 Sprint'}
                </span>
                <span className="flex items-center gap-1 shrink-0">
                  {selectedSprint && (
                    <span
                      role="button"
                      tabIndex={0}
                      aria-label="清除 Sprint"
                      onClick={(e) => {
                        e.stopPropagation();
                        setSelectedSprint(null);
                      }}
                      className="w-[16px] h-[16px] rounded-[4px] flex items-center justify-center text-[#A1A1AA] hover:text-[#18181B] hover:bg-[#EEEEEA]"
                    >
                      <X className="w-[11px] h-[11px]" strokeWidth={2} />
                    </span>
                  )}
                  <ChevronDown className="w-[13px] h-[13px] text-[#A1A1AA]" strokeWidth={1.8} />
                </span>
              </button>

              {sprintOpen && (
                <div
                  data-testid="create-sprint-menu"
                  className="surface-popover absolute left-0 right-0 top-[calc(100%+4px)] z-[85] rounded-[10px] overflow-hidden min-w-[240px]"
                >
                  <div className="p-2 border-b border-[rgba(24,24,27,0.06)]">
                    <div className="relative">
                      <Search className="w-[12.5px] h-[12.5px] text-[#A1A1AA] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                      <input
                        type="text"
                        data-testid="create-sprint-search"
                        value={sprintQuery}
                        onChange={(e) => handleSprintQueryChange(e.target.value)}
                        placeholder="搜索 Sprint…"
                        className="w-full h-[28px] pl-7 pr-2 rounded-[6px] bg-[#F5F5F3] text-[12px] text-[#18181B] placeholder:text-[#A1A1AA] focus:outline-none"
                      />
                    </div>
                  </div>
                  <div className="max-h-[210px] desktop-scroll py-1">
                    {sprintLoading ? (
                      <div className="px-3 py-3 text-[12px] text-[#71717A] flex items-center gap-1.5">
                        <Loader2 className="w-[12px] h-[12px] animate-spin" />
                        <span>匹配推荐中…</span>
                      </div>
                    ) : sprintOptions.length === 0 ? (
                      <div className="px-3 py-3 text-[12px] text-[#A1A1AA]">暂无匹配 Sprint</div>
                    ) : (
                      <>
                        {recommendedSprints.length > 0 && (
                          <div>
                            <div className="px-2.5 pt-1 pb-0.5 text-[10px] font-medium text-[#9E9EA6]">
                              推荐
                            </div>
                            {recommendedSprints.map(renderSprintRow)}
                          </div>
                        )}
                        {otherSprints.length > 0 && (
                          <div className={recommendedSprints.length > 0 ? 'mt-1 pt-1 border-t border-[rgba(24,24,27,0.06)]' : ''}>
                            <div className="px-2.5 pt-0.5 pb-0.5 text-[10px] font-medium text-[#9E9EA6]">
                              其他 Sprint
                            </div>
                            {otherSprints.map(renderSprintRow)}
                          </div>
                        )}
                      </>
                    )}
                  </div>
                </div>
              )}
            </div>
          </div>

          {/* Dynamic required fields from createmeta */}
          {requiredFields.length > 0 && (
            <div className="max-h-[130px] desktop-scroll flex flex-col gap-2.5 pr-0.5">
              {requiredFields.map((field) => {
                const hasOpts = Array.isArray(field.allowedValues) && field.allowedValues.length > 0;
                const val = customValues[field.key];
                return (
                  <div key={field.key} className="flex flex-col gap-1">
                    <label className="text-[11.5px] font-medium text-[#52525B] flex items-center gap-1">
                      <span>{field.name}</span>
                      <span className="text-[#DC2626]">*</span>
                    </label>
                    {hasOpts && field.allowedValues!.length <= 5 && field.schemaType !== 'array' ? (
                      <div className="flex flex-wrap gap-1.5">
                        {field.allowedValues!.map((opt) => {
                          const ok = getOptKey(opt);
                          const active = val === ok;
                          return (
                            <button
                              key={ok}
                              type="button"
                              onClick={() => setCustomValues((p) => ({ ...p, [field.key]: ok }))}
                              className={`h-[27px] px-2.5 rounded-[7px] border text-[12px] font-medium inline-flex items-center gap-1 transition-all ${
                                active
                                  ? 'bg-[#18181B] border-[#18181B] text-white'
                                  : 'bg-white border-black/[0.09] text-[#3F3F46] hover:bg-[#F5F5F3]'
                              }`}
                            >
                              {active && <Check className="w-[11px] h-[11px]" strokeWidth={2.5} />}
                              <span>{getOptLabel(opt)}</span>
                            </button>
                          );
                        })}
                      </div>
                    ) : hasOpts ? (
                      <select
                        value={typeof val === 'string' ? val : ''}
                        onChange={(e) => setCustomValues((p) => ({ ...p, [field.key]: e.target.value }))}
                        className="surface-control h-[32px] px-2.5 rounded-[7px] text-[12.5px] text-[#18181B] focus:outline-none"
                      >
                        <option value="">请选择…</option>
                        {field.allowedValues!.map((opt) => {
                          const ok = getOptKey(opt);
                          return (
                            <option key={ok} value={ok}>
                              {getOptLabel(opt)}
                            </option>
                          );
                        })}
                      </select>
                    ) : (
                      <input
                        type={field.schemaType === 'number' ? 'number' : 'text'}
                        value={typeof val === 'string' ? val : ''}
                        onChange={(e) => setCustomValues((p) => ({ ...p, [field.key]: e.target.value }))}
                        placeholder={`输入${field.name}…`}
                        className="surface-control h-[32px] px-2.5 rounded-[7px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:outline-none"
                      />
                    )}
                  </div>
                );
              })}
            </div>
          )}

          {/* Description */}
          <div className="flex flex-col gap-1">
            <label htmlFor="ci-desc" className="text-[11.5px] font-medium text-[#52525B]">
              描述 <span className="text-[#A1A1AA] font-normal">可选</span>
            </label>
            <textarea
              id="ci-desc"
              rows={3}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="补充背景或验收标准（支持 Markdown）"
              className="surface-control px-3 py-2 rounded-[8px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.34)] focus:outline-none resize-none leading-relaxed"
            />
          </div>

          {error && (
            <div className="px-2.5 py-1.5 rounded-[7px] bg-[#FEF2F2] border border-[#FECACA] text-[#B91C1C] text-[12px]">
              {error}
            </div>
          )}

          <div className="pt-2.5 border-t border-black/[0.06] flex items-center justify-between gap-2">
            <label className="inline-flex items-center gap-2 text-[12px] text-[#52525B] cursor-pointer select-none">
              <input
                type="checkbox"
                checked={assignToMe}
                onChange={(e) => setAssignToMe(e.target.checked)}
                className="accent-[#18181B] w-[14px] h-[14px] rounded-[3px]"
              />
              <span>指派给我</span>
              <span className="text-[#C4C4C9]">·</span>
              <span className="text-[11px] text-[#A1A1AA] font-mono-num">
                {isMac ? '⌘↵' : 'Ctrl+↵'}
              </span>
            </label>
            <div className="flex items-center gap-2">
              <button
                type="button"
                disabled={submitting}
                onClick={onClose}
                className="h-[31px] px-3 rounded-[7px] border border-[rgba(24,24,27,0.1)] bg-white hover:bg-[#F4F4F1] text-[#52525B] hover:text-[#18181B] text-[12px] font-medium transition-colors"
              >
                取消
              </button>
              <button
                type="submit"
                data-testid="create-issue-submit"
                disabled={submitting || !projectKey || !summary.trim()}
                className="h-[31px] px-3.5 rounded-[7px] bg-[#18181B] hover:bg-[#27272A] text-white text-[12px] font-medium inline-flex items-center gap-1.5 transition-colors disabled:opacity-45"
              >
                {submitting && <Loader2 className="w-[12.5px] h-[12.5px] animate-spin" />}
                <span>创建任务</span>
              </button>
            </div>
          </div>
        </form>
      </div>
    </div>
  );
};
