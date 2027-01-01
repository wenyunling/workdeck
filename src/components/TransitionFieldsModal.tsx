import React, { useEffect, useMemo, useState } from 'react';
import { Check, ChevronDown, Loader2, X } from 'lucide-react';
import type {
  JiraFieldOption,
  JiraIssue,
  JiraSprintOption,
  JiraTransition,
  JiraTransitionField,
  JiraUpdateIssueInput,
} from '../shared/types';
import { formatHours, formatHoursToJiraDuration } from '../shared/dateUtils';
import { getStatusDotColor } from './StatusDropdown';
import {
  EpicPicker,
  SprintPicker,
  parsePositiveHours,
  sanitizeDecimalInput,
} from './IssuePlanningPickers';

interface TransitionFieldsModalProps {
  issueKey: string;
  issue?: JiraIssue;
  transition: JiraTransition;
  mode?: 'transition' | 'edit' | 'edit-only';
  hintMessage?: string;
  epicIssues?: JiraIssue[];
  onSearchEpics?: (query: string) => Promise<JiraIssue[]>;
  onLoadSprints?: (projectKey?: string, query?: string) => Promise<JiraSprintOption[]>;
  myLoggedSeconds?: number;
  onClose: () => void;
  onSubmit: (fields: Record<string, unknown>) => Promise<void>;
  onSubmitEdit?: (input: JiraUpdateIssueInput) => Promise<void>;
}

function isEstimateField(field: JiraTransitionField): boolean {
  return field.schemaType === 'estimate' || field.key === 'timetracking';
}

function secondsToInputHours(seconds?: number): string {
  if (!seconds || !Number.isFinite(seconds) || seconds <= 0) return '';
  const rounded = Math.round((seconds / 3600) * 100) / 100;
  return String(rounded);
}

function getProjectKeyFromIssueKey(issueKey: string): string {
  const idx = issueKey.indexOf('-');
  return idx > 0 ? issueKey.slice(0, idx).toUpperCase() : '';
}

function getOptionKey(opt: JiraFieldOption): string {
  if (opt.id !== undefined && opt.id !== '') return String(opt.id);
  if (opt.name !== undefined && opt.name !== '') return String(opt.name);
  return String(opt.value ?? '');
}

function getOptionLabel(opt: JiraFieldOption): string {
  return opt.name || opt.value || opt.id || '';
}

function toOptionPayload(opt: JiraFieldOption): Record<string, string> {
  if (opt.id !== undefined && opt.id !== '') return { id: opt.id };
  if (opt.name !== undefined && opt.name !== '') return { name: opt.name };
  return { value: opt.value ?? '' };
}

function extractInitialValue(field: JiraTransitionField): string | string[] {
  const dv =
    field.currentValue !== undefined && field.currentValue !== null
      ? field.currentValue
      : field.defaultValue;
  if (isEstimateField(field)) {
    if (typeof dv === 'number' && Number.isFinite(dv) && dv > 0) return String(dv);
    if (dv && typeof dv === 'object') {
      const rec = dv as Record<string, unknown>;
      if (typeof rec.originalEstimateSeconds === 'number' && rec.originalEstimateSeconds > 0) {
        return secondsToInputHours(rec.originalEstimateSeconds);
      }
      if (typeof rec.originalEstimate === 'string') {
        const m = /^\s*(\d+(?:\.\d+)?)\s*h?\s*$/i.exec(rec.originalEstimate);
        if (m) return m[1];
      }
    }
    return '';
  }
  if (field.schemaType === 'array') {
    if (Array.isArray(dv)) {
      return dv
        .map((item) => {
          if (item && typeof item === 'object') {
            const rec = item as Record<string, unknown>;
            return String(rec.id ?? rec.name ?? rec.value ?? '');
          }
          return String(item ?? '');
        })
        .filter(Boolean);
    }
    return [];
  }
  if (dv === undefined || dv === null) return '';
  if (typeof dv === 'object') {
    const rec = dv as Record<string, unknown>;
    return String(rec.id ?? rec.name ?? rec.value ?? '');
  }
  return String(dv);
}

export const TransitionFieldsModal: React.FC<TransitionFieldsModalProps> = ({
  issueKey,
  issue,
  transition,
  mode = 'transition',
  hintMessage,
  epicIssues = [],
  onSearchEpics,
  onLoadSprints,
  myLoggedSeconds,
  onClose,
  onSubmit,
  onSubmitEdit,
}) => {
  const isEditOnly = mode === 'edit-only';
  const isEpic = Boolean(issue?.isEpic);
  const projectKey = useMemo(() => getProjectKeyFromIssueKey(issueKey), [issueKey]);

  const fields = useMemo(() => {
    const raw = transition.fields ?? [];
    return isEditOnly ? raw.filter((f) => !isEstimateField(f)) : raw;
  }, [isEditOnly, transition.fields]);
  const [showAllEditFields, setShowAllEditFields] = useState(false);

  const initialSummary = (issue?.summary ?? '').trim();
  const initialEpicKey = issue?.epicKey ?? '';
  const initialSprintId = issue?.sprintId && issue.sprintId > 0 ? issue.sprintId : 0;
  const initialEstimateStr = secondsToInputHours(issue?.originalEstimateSeconds);

  const [summaryStr, setSummaryStr] = useState(issue?.summary ?? '');
  const [selectedEpicKey, setSelectedEpicKey] = useState(initialEpicKey);
  const [selectedEpicLabel, setSelectedEpicLabel] = useState(
    issue?.epicKey
      ? issue.epicSummary
        ? `${issue.epicKey} · ${issue.epicSummary}`
        : issue.epicKey
      : '',
  );
  const [selectedSprintId, setSelectedSprintId] = useState<number>(initialSprintId);
  const [selectedSprintName, setSelectedSprintName] = useState<string>(issue?.sprintName ?? '');
  const [estimateStr, setEstimateStr] = useState(initialEstimateStr);

  const { visibleFields, hiddenCount } = useMemo(() => {
    if (!isEditOnly || showAllEditFields || fields.length <= 2) {
      return { visibleFields: fields, hiddenCount: 0 };
    }
    const getRank = (f: JiraTransitionField): number => {
      const ln = f.name.toLowerCase();
      if (ln === '任务类型' || ln === 'task' || ln === 'task type') return 0;
      if (ln === '优先级' || ln === 'priority' || ln === 'resolution' || ln === '解决方案') {
        return 1;
      }
      if (f.currentValue !== undefined && f.currentValue !== null && f.currentValue !== '') {
        return 2;
      }
      return 3;
    };
    const prioritized = [...fields].sort((a, b) => getRank(a) - getRank(b));
    const top = prioritized.slice(0, 2);
    return { visibleFields: top, hiddenCount: prioritized.length - top.length };
  }, [fields, isEditOnly, showAllEditFields]);

  const isMac = useMemo(() => {
    if (typeof navigator === 'undefined') return false;
    return /mac|iphone|ipad|ipod/i.test(navigator.platform || navigator.userAgent);
  }, []);

  const initialValues = useMemo(() => {
    const init: Record<string, string | string[]> = {};
    for (const f of fields) {
      init[f.key] = extractInitialValue(f);
    }
    return init;
  }, [fields]);

  const [values, setValues] = useState<Record<string, string | string[]>>(initialValues);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !submitting) {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', handleKeyDown, true);
    return () => window.removeEventListener('keydown', handleKeyDown, true);
  }, [onClose, submitting]);

  const summaryInvalid = isEditOnly && Boolean(issue) && summaryStr.trim() === '';

  const missingRequired = useMemo(() => {
    return fields.filter((f) => {
      if (!f.required) return false;
      const v = values[f.key];
      if (Array.isArray(v)) return v.length === 0;
      if (isEstimateField(f)) {
        return parsePositiveHours(typeof v === 'string' ? v : '') === null;
      }
      return !v || !v.trim();
    });
  }, [fields, values]);

  const setSingleValue = (key: string, val: string) => {
    setValues((prev) => ({ ...prev, [key]: val }));
    if (error) setError(null);
  };

  const toggleArrayValue = (key: string, optKey: string) => {
    setValues((prev) => {
      const current = Array.isArray(prev[key]) ? (prev[key] as string[]) : [];
      const exists = current.includes(optKey);
      return {
        ...prev,
        [key]: exists ? current.filter((k) => k !== optKey) : [...current, optKey],
      };
    });
    if (error) setError(null);
  };

  const isFieldValueEqual = (a: string | string[] | undefined, b: string | string[] | undefined): boolean => {
    if (Array.isArray(a) || Array.isArray(b)) {
      const arrA = Array.isArray(a) ? [...a].sort() : [];
      const arrB = Array.isArray(b) ? [...b].sort() : [];
      return arrA.length === arrB.length && arrA.every((v, idx) => v === arrB[idx]);
    }
    return (a ?? '').trim() === (b ?? '').trim();
  };

  const buildPayload = (dirtyOnly = false): Record<string, unknown> => {
    const payload: Record<string, unknown> = {};
    for (const field of fields) {
      const raw = values[field.key];
      if (dirtyOnly && isFieldValueEqual(raw, initialValues[field.key])) {
        continue;
      }
      const hasOptions = Array.isArray(field.allowedValues) && field.allowedValues.length > 0;

      if (isEstimateField(field)) {
        const num = parsePositiveHours(typeof raw === 'string' ? raw : '');
        if (num !== null) {
          payload[field.key] = { originalEstimate: formatHoursToJiraDuration(num) };
        }
        continue;
      }

      if (field.schemaType === 'array') {
        const selected = Array.isArray(raw) ? raw : [];
        if (selected.length === 0) continue;
        if (hasOptions) {
          payload[field.key] = selected.map((k) => {
            const matched = field.allowedValues!.find((o) => getOptionKey(o) === k);
            return matched ? toOptionPayload(matched) : { id: k };
          });
        } else {
          payload[field.key] = selected;
        }
        continue;
      }

      const str = typeof raw === 'string' ? raw.trim() : '';
      if (!str) continue;

      if (hasOptions) {
        const matched = field.allowedValues!.find((o) => getOptionKey(o) === str);
        payload[field.key] = matched ? toOptionPayload(matched) : { id: str };
      } else if (field.schemaType === 'number') {
        const num = Number(str);
        if (Number.isFinite(num)) {
          payload[field.key] = num;
        }
      } else {
        payload[field.key] = str;
      }
    }
    return payload;
  };

  const handleSubmit = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (submitting) return;
    if (summaryInvalid) {
      setError('请填写任务标题');
      return;
    }
    if (missingRequired.length > 0) {
      const onlyEstimate = missingRequired.length === 1 && isEstimateField(missingRequired[0]);
      setError(
        onlyEstimate
          ? '请输入大于 0 的数字'
          : `请填写必填项：${missingRequired.map((f) => f.name).join('、')}`,
      );
      return;
    }

    if (isEditOnly) {
      const trimmedEst = estimateStr.trim();
      if (trimmedEst !== '' && parsePositiveHours(trimmedEst) === null) {
        setError('请输入大于 0 的数字');
        return;
      }
    }

    setSubmitting(true);
    setError(null);
    try {
      const customFields = buildPayload(isEditOnly);
      if (isEditOnly && onSubmitEdit) {
        const input: JiraUpdateIssueInput = {};
        if (issue && summaryStr.trim() !== initialSummary) {
          input.summary = summaryStr.trim();
        }
        if (Object.keys(customFields).length > 0) {
          input.fields = customFields;
        }
        if (!isEpic && selectedEpicKey !== initialEpicKey) {
          input.epicKey = selectedEpicKey;
        }
        if (!isEpic && selectedSprintId !== initialSprintId) {
          input.sprintId = selectedSprintId;
        }
        const trimmedEst = estimateStr.trim();
        if (trimmedEst !== initialEstimateStr.trim()) {
          input.originalEstimateHours = trimmedEst === '' ? 0 : (parsePositiveHours(trimmedEst) ?? 0);
        }
        await onSubmitEdit(input);
      } else {
        await onSubmit(customFields);
      }
      onClose();
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : isEditOnly
            ? '保存失败，请检查填写内容'
            : '状态流转失败，请检查填写内容',
      );
    } finally {
      setSubmitting(false);
    }
  };

  const loggedFillHours =
    myLoggedSeconds && myLoggedSeconds > 0
      ? Math.round((myLoggedSeconds / 3600) * 100) / 100
      : 0;

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="transition-modal-title"
      data-testid="transition-fields-modal"
      className="fixed inset-0 z-[80] flex items-center justify-center bg-zinc-950/25 p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !submitting) onClose();
      }}
    >
      <div className="w-full max-w-[440px] max-h-[85vh] flex flex-col surface-popover rounded-[12px] overflow-hidden">
        {/* Header */}
        <div className="shrink-0 px-4 py-3 border-b border-[rgba(24,24,27,0.06)] flex items-center justify-between gap-2 bg-white">
          <div className="flex items-center gap-2 min-w-0">
            <span className="shrink-0 font-mono-num text-[11px] font-medium text-[#3F3F46] bg-[#F4F4F1] border border-[rgba(24,24,27,0.07)] px-1.5 py-[1px] rounded-[4px]">
              {issueKey}
            </span>
            <span className="text-[#A1A1AA] text-[12px]">{isEditOnly ? '·' : '→'}</span>
            <span className="inline-flex items-center gap-1.5 min-w-0">
              {!isEditOnly && (
                <span
                  className={`w-[6.5px] h-[6.5px] rounded-full shrink-0 ${getStatusDotColor(
                    transition.toStatusCategory,
                    transition.toStatus,
                  )}`}
                />
              )}
              <h2
                id="transition-modal-title"
                className="text-[13.5px] font-semibold text-[#18181B] truncate"
              >
                {isEditOnly ? '字段' : transition.toStatus}
              </h2>
            </span>
          </div>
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

        {/* Form */}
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
          <div className="flex-1 min-h-0 desktop-scroll px-4 py-3 flex flex-col gap-2.5">
            {hintMessage && (
              <div className="px-2.5 py-1.5 rounded-[7px] bg-[#FFFBEB] border border-[#FDE68A] text-[#92400E] text-[12px] font-medium leading-snug">
                {hintMessage}
              </div>
            )}

            {isEditOnly && (
              <div className="flex flex-col gap-2.5">
                {issue && (
                  <div className="flex flex-col gap-1">
                    <label
                      htmlFor="edit-summary"
                      className="text-[11.5px] font-medium text-[#52525B] flex items-center gap-1"
                    >
                      <span>标题</span>
                      <span className="text-[#DC2626]">*</span>
                    </label>
                    <input
                      id="edit-summary"
                      data-testid="edit-summary-input"
                      type="text"
                      value={summaryStr}
                      onChange={(e) => {
                        setSummaryStr(e.target.value);
                        if (error) setError(null);
                      }}
                      placeholder="输入任务标题"
                      className="surface-control w-full h-[34px] px-2.5 rounded-[8px] text-[12.5px] text-[#18181B] placeholder:text-[#C4C4C9] focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                    />
                  </div>
                )}

                {!isEpic && (
                  <>
                    <EpicPicker
                      selectedKey={selectedEpicKey}
                      selectedLabel={selectedEpicLabel}
                      epicIssues={epicIssues}
                      onSearchEpics={onSearchEpics}
                      triggerTestId="edit-epic-trigger"
                      onSelect={(key, label) => {
                        setSelectedEpicKey(key);
                        setSelectedEpicLabel(label);
                      }}
                    />
                    <SprintPicker
                      projectKey={projectKey}
                      selectedSprintId={selectedSprintId}
                      selectedSprintName={selectedSprintName}
                      onLoadSprints={onLoadSprints}
                      triggerTestId="edit-sprint-trigger"
                      onSelect={(sp) => {
                        setSelectedSprintId(sp?.id ?? 0);
                        setSelectedSprintName(sp?.name ?? '');
                      }}
                    />
                  </>
                )}

                {/* Original Estimate Input */}
                <div className="flex flex-col gap-1">
                  <div className="flex items-center justify-between gap-2">
                    <label
                      htmlFor="edit-estimate"
                      className="text-[11.5px] font-medium text-[#52525B]"
                    >
                      预期工时
                    </label>
                    {loggedFillHours > 0 && estimateStr.trim() === '' && (
                      <button
                        type="button"
                        data-testid="estimate-fill-logged"
                        onClick={() => {
                          setEstimateStr(String(loggedFillHours));
                          if (error) setError(null);
                        }}
                        className="h-[20px] px-1.5 rounded-[5px] bg-[#F4F4F1] hover:bg-[#EAEAE5] border border-[rgba(24,24,27,0.07)] text-[10.5px] font-medium font-mono-num text-[#3F3F46] transition-colors"
                      >
                        按已记 {formatHours(myLoggedSeconds!)}
                      </button>
                    )}
                  </div>
                  <div className="relative">
                    <input
                      id="edit-estimate"
                      data-testid="edit-estimate-input"
                      type="text"
                      inputMode="decimal"
                      value={estimateStr}
                      onChange={(e) => {
                        setEstimateStr(sanitizeDecimalInput(e.target.value));
                        if (error) setError(null);
                      }}
                      placeholder="7.5"
                      className="surface-control w-full h-[34px] pl-2.5 pr-8 rounded-[8px] font-mono-num text-[12.5px] text-[#18181B] placeholder:text-[#C4C4C9] focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                    />
                    <span className="absolute right-2.5 top-1/2 -translate-y-1/2 text-[12px] font-mono-num text-[#A1A1AA] pointer-events-none">
                      h
                    </span>
                  </div>
                </div>
              </div>
            )}

            {visibleFields.length > 0 && (
              <div
                className={
                  isEditOnly
                    ? 'border-t border-[rgba(24,24,27,0.06)] pt-2.5 flex flex-col gap-2.5'
                    : 'flex flex-col gap-2.5'
                }
              >
                {visibleFields.map((field) => {
                  const hasOptions =
                    Array.isArray(field.allowedValues) && field.allowedValues.length > 0;
                  const val = values[field.key];
                  const isEst = isEstimateField(field);
                  const valStr = typeof val === 'string' ? val : '';

                  return (
                    <div key={field.key} className="flex flex-col gap-1">
                      <div className="flex items-center justify-between gap-2">
                        <label
                          htmlFor={`tf-${field.key}`}
                          className="text-[11.5px] font-medium text-[#52525B] flex items-center gap-1"
                        >
                          <span>{field.name}</span>
                          {field.required && <span className="text-[#DC2626]">*</span>}
                        </label>
                        {isEst && loggedFillHours > 0 && valStr.trim() === '' && (
                          <button
                            type="button"
                            data-testid="estimate-fill-logged"
                            onClick={() => setSingleValue(field.key, String(loggedFillHours))}
                            className="h-[20px] px-1.5 rounded-[5px] bg-[#F4F4F1] hover:bg-[#EAEAE5] border border-[rgba(24,24,27,0.07)] text-[10.5px] font-medium font-mono-num text-[#3F3F46] transition-colors"
                          >
                            按已记 {formatHours(myLoggedSeconds!)}
                          </button>
                        )}
                      </div>

                      {isEst ? (
                        <div className="relative">
                          <input
                            id={`tf-${field.key}`}
                            data-testid="transition-estimate-input"
                            type="text"
                            inputMode="decimal"
                            value={valStr}
                            onChange={(e) =>
                              setSingleValue(field.key, sanitizeDecimalInput(e.target.value))
                            }
                            placeholder="7.5"
                            className="surface-control w-full h-[34px] pl-2.5 pr-8 rounded-[8px] font-mono-num text-[12.5px] text-[#18181B] placeholder:text-[#C4C4C9] focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                          />
                          <span className="absolute right-2.5 top-1/2 -translate-y-1/2 text-[12px] font-mono-num text-[#A1A1AA] pointer-events-none">
                            h
                          </span>
                        </div>
                      ) : hasOptions && field.schemaType === 'array' ? (
                        <div className="flex flex-wrap gap-1.5">
                          {field.allowedValues!.map((opt) => {
                            const optKey = getOptionKey(opt);
                            const label = getOptionLabel(opt);
                            const checked = Array.isArray(val) && val.includes(optKey);
                            return (
                              <button
                                key={optKey}
                                type="button"
                                onClick={() => toggleArrayValue(field.key, optKey)}
                                className={`h-[30px] px-2.5 rounded-[8px] border text-[12px] font-medium inline-flex items-center gap-1.5 transition-all duration-120 ${
                                  checked
                                    ? 'bg-[#18181B] border-[#18181B] text-white'
                                    : 'bg-white border-[rgba(24,24,27,0.1)] text-[#3F3F46] hover:bg-[#F5F5F3]'
                                }`}
                              >
                                {checked && <Check className="w-[12px] h-[12px]" strokeWidth={2.5} />}
                                <span>{label}</span>
                              </button>
                            );
                          })}
                        </div>
                      ) : hasOptions && field.allowedValues!.length <= 5 ? (
                        <div className="flex flex-wrap gap-1.5">
                          {field.allowedValues!.map((opt) => {
                            const optKey = getOptionKey(opt);
                            const label = getOptionLabel(opt);
                            const active = val === optKey;
                            return (
                              <button
                                key={optKey}
                                type="button"
                                onClick={() => setSingleValue(field.key, optKey)}
                                className={`h-[30px] px-2.5 rounded-[8px] border text-[12px] font-medium inline-flex items-center gap-1.5 transition-all duration-120 ${
                                  active
                                    ? 'bg-[#18181B] border-[#18181B] text-white shadow-[0_1px_2px_rgba(24,24,27,0.16)]'
                                    : 'bg-white border-black/[0.09] text-[#3F3F46] hover:bg-[#F5F5F3] hover:text-[#18181B]'
                                }`}
                              >
                                {active && <Check className="w-[12px] h-[12px]" strokeWidth={2.4} />}
                                <span>{label}</span>
                              </button>
                            );
                          })}
                        </div>
                      ) : hasOptions ? (
                        <div className="relative">
                          <select
                            id={`tf-${field.key}`}
                            value={valStr}
                            onChange={(e) => setSingleValue(field.key, e.target.value)}
                            className="surface-control w-full h-[34px] pl-2.5 pr-7 rounded-[8px] text-[12.5px] text-[#18181B] appearance-none focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                          >
                            <option value="">请选择…</option>
                            {field.allowedValues!.map((opt) => {
                              const optKey = getOptionKey(opt);
                              return (
                                <option key={optKey} value={optKey}>
                                  {getOptionLabel(opt)}
                                </option>
                              );
                            })}
                          </select>
                          <ChevronDown
                            className="w-[13px] h-[13px] text-[#A1A1AA] absolute right-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
                            strokeWidth={1.8}
                          />
                        </div>
                      ) : field.schemaType === 'number' ? (
                        <input
                          id={`tf-${field.key}`}
                          type="text"
                          inputMode="decimal"
                          value={valStr}
                          onChange={(e) =>
                            setSingleValue(field.key, sanitizeDecimalInput(e.target.value))
                          }
                          placeholder="输入数值"
                          className="surface-control h-[34px] px-2.5 rounded-[8px] font-mono-num text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                        />
                      ) : (
                        <input
                          id={`tf-${field.key}`}
                          type="text"
                          value={valStr}
                          onChange={(e) => setSingleValue(field.key, e.target.value)}
                          placeholder={field.name}
                          className="surface-control h-[34px] px-2.5 rounded-[8px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                        />
                      )}
                    </div>
                  );
                })}
                {hiddenCount > 0 && (
                  <button
                    type="button"
                    data-testid="edit-fields-expand"
                    onClick={() => setShowAllEditFields(true)}
                    className="self-start text-[11.5px] font-medium text-[#71717A] hover:text-[#18181B] transition-colors"
                  >
                    展开其余 {hiddenCount} 个字段
                  </button>
                )}
              </div>
            )}

            {error && (
              <div className="px-2.5 py-2 rounded-[7px] bg-[#FEF2F2] border border-[#FECACA] text-[#B91C1C] text-[12px]">
                {error}
              </div>
            )}
          </div>

          {/* Footer */}
          <div className="shrink-0 px-4 py-2.5 flex items-center justify-between gap-2 border-t border-black/[0.06] bg-white">
            <span className="text-[11px] text-[#A1A1AA]">
              <kbd className="font-mono-num">Esc</kbd> 取消 ·{' '}
              <kbd className="font-mono-num">{isMac ? '⌘↵' : 'Ctrl+↵'}</kbd> 确认
            </span>
            <div className="flex items-center gap-2">
              <button
                type="button"
                disabled={submitting}
                onClick={onClose}
                className="h-[30px] px-3 rounded-[7px] border border-[rgba(24,24,27,0.1)] bg-white hover:bg-[#F4F4F1] text-[#52525B] hover:text-[#18181B] text-[12px] font-medium transition-colors duration-120"
              >
                取消
              </button>
              <button
                type="submit"
                data-testid="transition-fields-submit"
                disabled={submitting || missingRequired.length > 0 || summaryInvalid}
                className="h-[30px] px-3.5 rounded-[7px] bg-[#18181B] hover:bg-[#27272A] text-white text-[12px] font-medium inline-flex items-center gap-1.5 transition-colors duration-120 disabled:opacity-45"
              >
                {submitting && <Loader2 className="w-[12.5px] h-[12.5px] animate-spin" />}
                <span>{isEditOnly ? '保存' : '确认'}</span>
              </button>
            </div>
          </div>
        </form>
      </div>
    </div>
  );
};
