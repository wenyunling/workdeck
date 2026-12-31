import React, { useEffect, useMemo, useState } from 'react';
import { Check, ChevronDown, Loader2, X } from 'lucide-react';
import type { JiraFieldOption, JiraTransition, JiraTransitionField } from '../shared/types';
import { getStatusDotColor } from './StatusDropdown';

interface TransitionFieldsModalProps {
  issueKey: string;
  transition: JiraTransition;
  mode?: 'transition' | 'edit' | 'edit-only';
  hintMessage?: string;
  onClose: () => void;
  onSubmit: (fields: Record<string, unknown>) => Promise<void>;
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
  const dv = field.currentValue !== undefined && field.currentValue !== null ? field.currentValue : field.defaultValue;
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
  transition,
  mode = 'transition',
  hintMessage,
  onClose,
  onSubmit,
}) => {
  const fields = useMemo(() => transition.fields ?? [], [transition.fields]);
  const [showAllEditFields, setShowAllEditFields] = useState(false);

  const { visibleFields, hiddenCount } = useMemo(() => {
    if (mode !== 'edit-only' || showAllEditFields || fields.length <= 4) {
      return { visibleFields: fields, hiddenCount: 0 };
    }
    const isPriority = (f: JiraTransitionField) => {
      const ln = f.name.toLowerCase();
      return (
        ln === '任务类型' ||
        ln === 'task' ||
        ln === 'task type' ||
        ln === '优先级' ||
        ln === 'priority' ||
        ln === 'resolution' ||
        ln === '解决方案' ||
        (f.currentValue !== undefined && f.currentValue !== null && f.currentValue !== '')
      );
    };
    const prioritized = [...fields].sort((a, b) => {
      const pa = isPriority(a) ? 0 : 1;
      const pb = isPriority(b) ? 0 : 1;
      return pa - pb;
    });
    const top = prioritized.slice(0, 4);
    return { visibleFields: top, hiddenCount: prioritized.length - top.length };
  }, [fields, mode, showAllEditFields]);

  const isMac = useMemo(() => {
    if (typeof navigator === 'undefined') return false;
    return /mac|iphone|ipad|ipod/i.test(navigator.platform || navigator.userAgent);
  }, []);

  const [values, setValues] = useState<Record<string, string | string[]>>(() => {
    const init: Record<string, string | string[]> = {};
    for (const f of fields) {
      init[f.key] = extractInitialValue(f);
    }
    return init;
  });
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

  const missingRequired = useMemo(() => {
    return fields.filter((f) => {
      if (!f.required) return false;
      const v = values[f.key];
      if (Array.isArray(v)) return v.length === 0;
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

  const buildPayload = (): Record<string, unknown> => {
    const payload: Record<string, unknown> = {};
    for (const field of fields) {
      const raw = values[field.key];
      const hasOptions = Array.isArray(field.allowedValues) && field.allowedValues.length > 0;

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
    if (missingRequired.length > 0) {
      setError(`请填写必填项：${missingRequired.map((f) => f.name).join('、')}`);
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const payload = buildPayload();
      await onSubmit(payload);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '状态流转失败，请检查填写内容');
    } finally {
      setSubmitting(false);
    }
  };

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
      <div className="w-full max-w-[420px] surface-popover rounded-[12px] overflow-hidden">
        {/* Header */}
        <div className="px-4 py-3 border-b border-[rgba(24,24,27,0.06)] flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 min-w-0">
            <span className="shrink-0 font-mono-num text-[11px] font-medium text-[#3F3F46] bg-[#F4F4F1] border border-[rgba(24,24,27,0.07)] px-1.5 py-[1px] rounded-[4px]">
              {issueKey}
            </span>
            <span className="text-[#A1A1AA] text-[12px]">{mode === 'edit-only' ? '·' : '→'}</span>
            <span className="inline-flex items-center gap-1.5 min-w-0">
              {mode !== 'edit-only' && (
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
                {mode === 'edit-only' ? '编辑字段' : transition.toStatus}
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
          onSubmit={handleSubmit}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && !submitting) {
              e.preventDefault();
              void handleSubmit();
            }
          }}
          className="px-4 py-3 flex flex-col gap-3"
        >
          {hintMessage && (
            <div className="px-2.5 py-1.5 rounded-[7px] bg-[#FCF6EC] border border-[#F1DFC2] text-[#9F5E10] text-[11.5px] leading-snug">
              {hintMessage}
            </div>
          )}
          <div className="max-h-[300px] desktop-scroll flex flex-col gap-3 pr-0.5">
            {visibleFields.map((field) => {
              const hasOptions =
                Array.isArray(field.allowedValues) && field.allowedValues.length > 0;
              const val = values[field.key];

              return (
                <div key={field.key} className="flex flex-col gap-1.5">
                  <label
                    htmlFor={`tf-${field.key}`}
                    className="text-[12px] font-medium text-[#52525B] flex items-center gap-1"
                  >
                    <span>{field.name}</span>
                    {field.required && <span className="text-[#DC2626]">*</span>}
                  </label>

                  {hasOptions && field.schemaType === 'array' ? (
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
                            className={`h-[28px] px-2.5 rounded-[7px] border text-[12px] font-medium inline-flex items-center gap-1.5 transition-all duration-120 ${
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
                            className={`h-[29px] px-2.5 rounded-[7px] border text-[12px] font-medium inline-flex items-center gap-1.5 transition-all duration-120 ${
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
                        value={typeof val === 'string' ? val : ''}
                        onChange={(e) => setSingleValue(field.key, e.target.value)}
                        className="surface-control w-full h-[34px] pl-2.5 pr-7 rounded-[7px] text-[12.5px] text-[#18181B] appearance-none focus:border-[#18181B]/40 focus:outline-none"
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
                      type="number"
                      step="any"
                      value={typeof val === 'string' ? val : ''}
                      onChange={(e) => setSingleValue(field.key, e.target.value)}
                      placeholder="输入数值…"
                      className="h-[34px] px-2.5 rounded-[7px] bg-white border border-[rgba(24,24,27,0.1)] font-mono-num text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[#18181B]/40 focus:outline-none"
                    />
                  ) : (
                    <input
                      id={`tf-${field.key}`}
                      type="text"
                      value={typeof val === 'string' ? val : ''}
                      onChange={(e) => setSingleValue(field.key, e.target.value)}
                      placeholder={`输入${field.name}…`}
                      className="h-[34px] px-2.5 rounded-[7px] bg-white border border-[rgba(24,24,27,0.1)] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[#18181B]/40 focus:outline-none"
                    />
                  )}
                </div>
              );
            })}
            {hiddenCount > 0 && (
              <button
                type="button"
                onClick={() => setShowAllEditFields(true)}
                className="self-start text-[11.5px] font-medium text-[#71717A] hover:text-[#18181B] transition-colors"
              >
                展开其余 {hiddenCount} 个字段
              </button>
            )}
          </div>

          {error && (
            <div className="px-2.5 py-2 rounded-[7px] bg-[#FEF2F2] border border-[#FECACA] text-[#B91C1C] text-[12px]">
              {error}
            </div>
          )}

          {/* Footer */}
          <div className="pt-2.5 flex items-center justify-between gap-2 border-t border-black/[0.06]">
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
                disabled={submitting || missingRequired.length > 0}
                className="h-[30px] px-3.5 rounded-[7px] bg-[#18181B] hover:bg-[#27272A] text-white text-[12px] font-medium inline-flex items-center gap-1.5 transition-colors duration-120 disabled:opacity-45"
              >
                {submitting && <Loader2 className="w-[12.5px] h-[12.5px] animate-spin" />}
                <span>{mode === 'edit-only' ? '保存字段' : '确认流转'}</span>
              </button>
            </div>
          </div>
        </form>
      </div>
    </div>
  );
};
