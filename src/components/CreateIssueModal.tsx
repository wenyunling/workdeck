import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Check, ChevronDown, Loader2, X } from 'lucide-react';
import type {
  JiraCreateIssueInput,
  JiraCreateMeta,
  JiraFieldOption,
  JiraIssue,
  JiraSprintOption,
  JiraTransitionField,
} from '../shared/types';
import {
  EpicPicker,
  SprintPicker,
  parsePositiveHours,
  sanitizeDecimalInput,
} from './IssuePlanningPickers';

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
  const [originalEstimateStr, setOriginalEstimateStr] = useState('');
  const [description, setDescription] = useState('');
  const [assignToMe, setAssignToMe] = useState(true);
  const [customValues, setCustomValues] = useState<Record<string, string | string[]>>({});

  const [selectedEpicKey, setSelectedEpicKey] = useState('');
  const [selectedEpicLabel, setSelectedEpicLabel] = useState('');
  const [selectedSprint, setSelectedSprint] = useState<JiraSprintOption | null>(null);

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

  useEffect(() => {
    let alive = true;
    void fetchMeta().then((data) => {
      if (!alive || !data) return;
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
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [onClose, submitting]);

  const handleProjectChange = (nextPK: string) => {
    setProjectKey(nextPK);
    setSelectedSprint(null);
    void fetchMeta(nextPK, '');
  };

  const handleTypeChange = (nextTypeId: string) => {
    setIssueTypeId(nextTypeId);
    void fetchMeta(projectKey, nextTypeId);
  };

  const requiredFields: JiraTransitionField[] = useMemo(
    () =>
      (meta?.requiredFields ?? []).filter(
        (f) => f.key !== 'timetracking' && f.schemaType !== 'estimate',
      ),
    [meta?.requiredFields],
  );

  const parsedEstimateHours = parsePositiveHours(originalEstimateStr);
  const validEstimate = parsedEstimateHours !== null;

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
    if (parsedEstimateHours === null) {
      setError('请输入大于 0 的数字');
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
      const customFields = buildCustomPayload();
      await onSubmit({
        projectKey,
        issueTypeId,
        issueTypeName: issueType?.name,
        summary: summary.trim(),
        description: description.trim() || undefined,
        assignToMe,
        epicKey: selectedEpicKey || undefined,
        sprintId: selectedSprint?.id,
        originalEstimateHours: parsedEstimateHours,
        fields: Object.keys(customFields).length > 0 ? customFields : undefined,
      });
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '创建任务失败');
    } finally {
      setSubmitting(false);
    }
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
      <div className="w-full max-w-[540px] max-h-[88vh] flex flex-col surface-popover rounded-[14px] overflow-hidden">
        <div className="shrink-0 px-5 py-3.5 border-b border-[rgba(24,24,27,0.06)] flex items-center justify-between gap-2 bg-white">
          <h2
            id="create-issue-title"
            className="text-[14.5px] font-semibold tracking-[-0.015em] text-[#18181B]"
          >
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
          noValidate
          onSubmit={handleSubmit}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && !submitting) {
              e.preventDefault();
              void handleSubmit();
            }
          }}
          className="flex-1 min-h-0 flex flex-col"
        >
          <div className="flex-1 min-h-0 desktop-scroll px-5 py-3.5 flex flex-col gap-3">
            {metaError && (
              <div className="px-3 py-2 rounded-[7px] bg-[#FEF2F2] border border-[#FECACA] text-[#B91C1C] text-[12px]">
                {metaError}
              </div>
            )}

            {/* Row 1: Project, Issue Type & Original Estimate */}
            <div className="grid grid-cols-[1fr_1fr_118px] gap-3">
              <div className="flex flex-col gap-1 min-w-0">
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

              <div className="flex flex-col gap-1 min-w-0">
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

              <div className="flex flex-col gap-1 min-w-0">
                <label
                  htmlFor="ci-estimate"
                  className="text-[11.5px] font-medium text-[#52525B] flex items-center gap-0.5 whitespace-nowrap"
                >
                  <span>预期工时</span>
                  <span className="text-[#DC2626]">*</span>
                </label>
                <div className="relative">
                  <input
                    id="ci-estimate"
                    data-testid="create-estimate-input"
                    type="text"
                    inputMode="decimal"
                    value={originalEstimateStr}
                    onChange={(e) => {
                      setOriginalEstimateStr(sanitizeDecimalInput(e.target.value));
                      if (error) setError(null);
                    }}
                    placeholder="7.5"
                    className="surface-control w-full h-[34px] pl-2.5 pr-6 rounded-[8px] font-mono-num text-[12.5px] text-[#18181B] placeholder:text-[#C4C4C9] focus:border-[rgba(24,24,27,0.36)] focus:outline-none"
                  />
                  <span className="absolute right-2.5 top-1/2 -translate-y-1/2 text-[11.5px] font-mono-num text-[#A1A1AA] pointer-events-none">
                    h
                  </span>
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
                placeholder="任务标题"
                className="surface-control h-[34px] px-3 rounded-[8px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.36)] focus:outline-none"
              />
            </div>

            {/* Row 3: Epic & Smart Sprint */}
            <div className="grid grid-cols-2 gap-3">
              <EpicPicker
                selectedKey={selectedEpicKey}
                selectedLabel={selectedEpicLabel}
                epicIssues={epicIssues}
                onSearchEpics={onSearchEpics}
                triggerTestId="create-epic-trigger"
                onSelect={(key, label) => {
                  setSelectedEpicKey(key);
                  setSelectedEpicLabel(label);
                }}
              />
              <SprintPicker
                projectKey={projectKey}
                selectedSprintId={selectedSprint?.id ?? 0}
                selectedSprintName={selectedSprint?.name ?? ''}
                onLoadSprints={onLoadSprints}
                triggerTestId="create-sprint-trigger"
                menuTestId="create-sprint-menu"
                searchTestId="create-sprint-search"
                onSelect={(sp) => setSelectedSprint(sp)}
              />
            </div>

            {/* Dynamic required fields from createmeta */}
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
                            className={`h-[30px] px-2.5 rounded-[8px] border text-[12px] font-medium inline-flex items-center gap-1 transition-all ${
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
                    <div className="relative">
                      <select
                        value={typeof val === 'string' ? val : ''}
                        onChange={(e) =>
                          setCustomValues((p) => ({ ...p, [field.key]: e.target.value }))
                        }
                        className="surface-control w-full h-[34px] pl-2.5 pr-7 rounded-[8px] text-[12.5px] text-[#18181B] appearance-none focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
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
                      <ChevronDown
                        className="w-[13px] h-[13px] text-[#A1A1AA] absolute right-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
                        strokeWidth={1.8}
                      />
                    </div>
                  ) : (
                    <input
                      type="text"
                      inputMode={field.schemaType === 'number' ? 'decimal' : undefined}
                      value={typeof val === 'string' ? val : ''}
                      onChange={(e) => {
                        const nextVal =
                          field.schemaType === 'number'
                            ? sanitizeDecimalInput(e.target.value)
                            : e.target.value;
                        setCustomValues((p) => ({ ...p, [field.key]: nextVal }));
                      }}
                      placeholder={field.name}
                      className="surface-control h-[34px] px-2.5 rounded-[8px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                    />
                  )}
                </div>
              );
            })}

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
                placeholder="支持 Markdown"
                className="surface-control px-3 py-2 rounded-[8px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.34)] focus:outline-none resize-none leading-relaxed"
              />
            </div>

            {error && (
              <div className="px-2.5 py-1.5 rounded-[7px] bg-[#FEF2F2] border border-[#FECACA] text-[#B91C1C] text-[12px]">
                {error}
              </div>
            )}
          </div>

          <div className="shrink-0 px-5 py-3 border-t border-black/[0.06] bg-white flex items-center justify-between gap-2">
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
                disabled={
                  submitting ||
                  !projectKey ||
                  !summary.trim() ||
                  !validEstimate ||
                  missingRequired.length > 0
                }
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
