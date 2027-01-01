import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Check, ChevronDown, Loader2, Search, X } from 'lucide-react';
import type { JiraIssue, JiraSprintOption } from '../shared/types';

export function sanitizeDecimalInput(raw: string): string {
  const cleaned = raw.replace(/[^\d.]/g, '');
  const dotIdx = cleaned.indexOf('.');
  if (dotIdx === -1) return cleaned;
  return `${cleaned.slice(0, dotIdx + 1)}${cleaned.slice(dotIdx + 1).replace(/\./g, '')}`;
}

export function parsePositiveHours(raw: string, max = 2000): number | null {
  const trimmed = raw.trim();
  if (!trimmed || !/^(?:\d+\.?\d*|\.\d+)$/.test(trimmed)) return null;
  const num = Number(trimmed);
  if (!Number.isFinite(num) || num <= 0 || num > max) return null;
  return num;
}

interface EpicPickerProps {
  label?: string;
  selectedKey: string;
  selectedLabel: string;
  epicIssues: JiraIssue[];
  onSearchEpics?: (query: string) => Promise<JiraIssue[]>;
  onSelect: (epicKey: string, epicLabel: string) => void;
  triggerTestId?: string;
  disabled?: boolean;
}

export const EpicPicker: React.FC<EpicPickerProps> = ({
  label = 'Epic',
  selectedKey,
  selectedLabel,
  epicIssues,
  onSearchEpics,
  onSelect,
  triggerTestId,
  disabled = false,
}) => {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<JiraIssue[]>(() => epicIssues.filter((i) => i.isEpic));
  const [searching, setSearching] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const debounceRef = useRef<number | null>(null);

  useEffect(() => {
    if (!query.trim()) {
      setResults(epicIssues.filter((i) => i.isEpic));
    }
  }, [epicIssues, query]);

  useEffect(() => {
    if (!open) return;
    const onMouseDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', onMouseDown);
    window.addEventListener('keydown', onKeyDown, true);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      window.removeEventListener('keydown', onKeyDown, true);
    };
  }, [open]);

  useEffect(() => {
    return () => {
      if (debounceRef.current) window.clearTimeout(debounceRef.current);
    };
  }, []);

  const handleQueryChange = (q: string) => {
    setQuery(q);
    if (!onSearchEpics) {
      const lower = q.trim().toLowerCase();
      setResults(
        epicIssues.filter(
          (i) =>
            i.isEpic &&
            (!lower ||
              i.key.toLowerCase().includes(lower) ||
              i.summary.toLowerCase().includes(lower)),
        ),
      );
      return;
    }
    if (debounceRef.current) window.clearTimeout(debounceRef.current);
    debounceRef.current = window.setTimeout(async () => {
      setSearching(true);
      try {
        const list = await onSearchEpics(q);
        setResults(list.filter((i) => i.isEpic || !q.trim()));
      } catch {
        // keep prior list
      } finally {
        setSearching(false);
      }
    }, 220);
  };

  return (
    <div ref={wrapRef} className="relative flex flex-col gap-1 min-w-0">
      <span className="text-[11.5px] font-medium text-[#52525B]">{label}</span>
      <button
        type="button"
        data-testid={triggerTestId}
        disabled={disabled}
        onClick={() => setOpen((o) => !o)}
        className={`surface-control h-[34px] px-2.5 rounded-[8px] flex items-center justify-between gap-2 text-left text-[12.5px] transition-colors disabled:opacity-60 ${
          open ? 'border-[rgba(24,24,27,0.3)]' : 'hover:bg-[#FAF9F7]'
        }`}
      >
        <span className={`truncate ${selectedKey ? 'text-[#18181B]' : 'text-[#A1A1AA]'}`}>
          {selectedKey ? selectedLabel || selectedKey : '无'}
        </span>
        <span className="flex items-center gap-1.5 shrink-0">
          {selectedKey && (
            <span
              role="button"
              tabIndex={0}
              aria-label="清除 Epic"
              onClick={(e) => {
                e.stopPropagation();
                onSelect('', '');
              }}
              className="w-[18px] h-[18px] rounded-[4px] flex items-center justify-center text-[#A1A1AA] hover:text-[#18181B] hover:bg-black/[0.06] transition-colors"
            >
              <X className="w-[11px] h-[11px]" strokeWidth={2} />
            </span>
          )}
          <ChevronDown className="w-[13px] h-[13px] text-[#A1A1AA]" strokeWidth={1.8} />
        </span>
      </button>

      {open && (
        <div className="surface-popover absolute left-0 right-0 top-[calc(100%+4px)] z-[85] rounded-[10px] overflow-hidden min-w-[240px]">
          <div className="p-2 border-b border-[rgba(24,24,27,0.06)]">
            <div className="relative">
              <Search className="w-[12.5px] h-[12.5px] text-[#A1A1AA] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                type="text"
                value={query}
                onChange={(e) => handleQueryChange(e.target.value)}
                placeholder="搜索 Epic…"
                className="w-full h-[28px] pl-7 pr-2 rounded-[6px] bg-[#F5F5F3] text-[12px] text-[#18181B] placeholder:text-[#A1A1AA] focus:outline-none"
              />
            </div>
          </div>
          <div className="max-h-[185px] desktop-scroll py-1">
            <button
              type="button"
              onClick={() => {
                onSelect('', '');
                setOpen(false);
              }}
              className={`w-full px-2.5 py-[6px] flex items-center justify-between gap-2 text-left text-[12px] transition-colors ${
                !selectedKey
                  ? 'bg-[#F4F8FF] text-[#18181B] font-medium'
                  : 'text-[#71717A] hover:bg-[#F5F5F3]'
              }`}
            >
              <span>不关联</span>
              {!selectedKey && <Check className="w-[12px] h-[12px] text-[#18181B]" strokeWidth={2.4} />}
            </button>
            {searching ? (
              <div className="px-3 py-3 text-[12px] text-[#71717A] flex items-center gap-1.5">
                <Loader2 className="w-[12px] h-[12px] animate-spin" />
                <span>加载中…</span>
              </div>
            ) : results.length === 0 ? (
              <div className="px-3 py-2.5 text-[12px] text-[#A1A1AA]">未找到 Epic</div>
            ) : (
              results.map((ep) => {
                const active = selectedKey === ep.key;
                return (
                  <button
                    key={ep.key}
                    type="button"
                    onClick={() => {
                      onSelect(ep.key, `${ep.key} · ${ep.summary}`);
                      setOpen(false);
                    }}
                    className={`w-full px-2.5 py-[6px] flex items-center gap-2 text-left transition-colors ${
                      active ? 'bg-[#F4F8FF]' : 'hover:bg-[#F5F5F3]'
                    }`}
                  >
                    <span className="font-mono-num text-[10.5px] text-[#52525B] bg-[#F4F4F1] px-1 py-[1px] rounded-[4px] shrink-0">
                      {ep.key}
                    </span>
                    <span className="text-[12px] text-[#18181B] truncate flex-1">{ep.summary}</span>
                    {active && (
                      <Check className="w-[12px] h-[12px] text-[#18181B] shrink-0" strokeWidth={2.4} />
                    )}
                  </button>
                );
              })
            )}
          </div>
        </div>
      )}
    </div>
  );
};

interface SprintPickerProps {
  label?: string;
  projectKey: string;
  selectedSprintId: number;
  selectedSprintName: string;
  onLoadSprints?: (projectKey?: string, query?: string) => Promise<JiraSprintOption[]>;
  onSelect: (sprint: JiraSprintOption | null) => void;
  triggerTestId?: string;
  menuTestId?: string;
  searchTestId?: string;
  disabled?: boolean;
}

export const SprintPicker: React.FC<SprintPickerProps> = ({
  label = 'Sprint',
  projectKey,
  selectedSprintId,
  selectedSprintName,
  onLoadSprints,
  onSelect,
  triggerTestId,
  menuTestId,
  searchTestId,
  disabled = false,
}) => {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [options, setOptions] = useState<JiraSprintOption[]>([]);
  const [loadedForProject, setLoadedForProject] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const debounceRef = useRef<number | null>(null);

  const fetchSprints = useCallback(
    async (pk: string, q = '') => {
      if (!onLoadSprints) return;
      setLoading(true);
      try {
        const list = await onLoadSprints(pk, q);
        setOptions(list);
        if (!q.trim()) setLoadedForProject(pk);
      } catch {
        setOptions([]);
      } finally {
        setLoading(false);
      }
    },
    [onLoadSprints],
  );

  useEffect(() => {
    if (projectKey !== loadedForProject) {
      setQuery('');
      setOptions([]);
      setLoadedForProject(null);
    }
  }, [loadedForProject, projectKey]);

  useEffect(() => {
    if (open && onLoadSprints && loadedForProject !== projectKey && !loading) {
      void fetchSprints(projectKey, query);
    }
  }, [fetchSprints, loadedForProject, loading, onLoadSprints, open, projectKey, query]);

  useEffect(() => {
    if (!open) return;
    const onMouseDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', onMouseDown);
    window.addEventListener('keydown', onKeyDown, true);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      window.removeEventListener('keydown', onKeyDown, true);
    };
  }, [open]);

  useEffect(() => {
    return () => {
      if (debounceRef.current) window.clearTimeout(debounceRef.current);
    };
  }, []);

  const handleQueryChange = (q: string) => {
    setQuery(q);
    if (debounceRef.current) window.clearTimeout(debounceRef.current);
    debounceRef.current = window.setTimeout(() => {
      void fetchSprints(projectKey, q);
    }, 200);
  };

  const recommendedSprints = useMemo(() => options.filter((s) => s.recommended), [options]);
  const otherSprints = useMemo(() => options.filter((s) => !s.recommended), [options]);

  const renderSprintRow = (sp: JiraSprintOption) => {
    const active = selectedSprintId === sp.id;
    return (
      <button
        key={sp.id}
        type="button"
        data-testid={`sprint-option-${sp.id}`}
        onClick={() => {
          onSelect(sp);
          setOpen(false);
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
    <div ref={wrapRef} className="relative flex flex-col gap-1 min-w-0">
      <span className="text-[11.5px] font-medium text-[#52525B]">{label}</span>
      <button
        type="button"
        data-testid={triggerTestId}
        disabled={disabled}
        onClick={() => setOpen((o) => !o)}
        className={`surface-control h-[34px] px-2.5 rounded-[8px] flex items-center justify-between gap-2 text-left text-[12.5px] transition-colors disabled:opacity-60 ${
          open ? 'border-[rgba(24,24,27,0.3)]' : 'hover:bg-[#FAF9F7]'
        }`}
      >
        <span
          title={selectedSprintName}
          className={`truncate ${selectedSprintId > 0 ? 'text-[#18181B]' : 'text-[#A1A1AA]'}`}
        >
          {selectedSprintId > 0 ? selectedSprintName || `Sprint #${selectedSprintId}` : '无'}
        </span>
        <span className="flex items-center gap-1.5 shrink-0">
          {selectedSprintId > 0 && (
            <span
              role="button"
              tabIndex={0}
              aria-label="清除 Sprint"
              onClick={(e) => {
                e.stopPropagation();
                onSelect(null);
              }}
              className="w-[18px] h-[18px] rounded-[4px] flex items-center justify-center text-[#A1A1AA] hover:text-[#18181B] hover:bg-black/[0.06] transition-colors"
            >
              <X className="w-[11px] h-[11px]" strokeWidth={2} />
            </span>
          )}
          <ChevronDown className="w-[13px] h-[13px] text-[#A1A1AA]" strokeWidth={1.8} />
        </span>
      </button>

      {open && (
        <div
          data-testid={menuTestId}
          className="surface-popover absolute left-0 right-0 top-[calc(100%+4px)] z-[85] rounded-[10px] overflow-hidden min-w-[240px]"
        >
          <div className="p-2 border-b border-[rgba(24,24,27,0.06)]">
            <div className="relative">
              <Search className="w-[12.5px] h-[12.5px] text-[#A1A1AA] absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                type="text"
                data-testid={searchTestId}
                value={query}
                onChange={(e) => handleQueryChange(e.target.value)}
                placeholder="搜索 Sprint…"
                className="w-full h-[28px] pl-7 pr-2 rounded-[6px] bg-[#F5F5F3] text-[12px] text-[#18181B] placeholder:text-[#A1A1AA] focus:outline-none"
              />
            </div>
          </div>
          <div className="max-h-[195px] desktop-scroll py-1">
            <button
              type="button"
              onClick={() => {
                onSelect(null);
                setOpen(false);
              }}
              className={`w-full px-2.5 py-[6px] flex items-center justify-between gap-2 text-left text-[12px] transition-colors ${
                selectedSprintId === 0
                  ? 'bg-[#F4F8FF] text-[#18181B] font-medium'
                  : 'text-[#71717A] hover:bg-[#F5F5F3]'
              }`}
            >
              <span>无 Sprint</span>
              {selectedSprintId === 0 && (
                <Check className="w-[12px] h-[12px] text-[#18181B]" strokeWidth={2.4} />
              )}
            </button>
            {loading ? (
              <div className="px-3 py-3 text-[12px] text-[#71717A] flex items-center gap-1.5">
                <Loader2 className="w-[12px] h-[12px] animate-spin" />
                <span>加载中…</span>
              </div>
            ) : options.length === 0 ? (
              <div className="px-3 py-2.5 text-[12px] text-[#A1A1AA]">暂无匹配 Sprint</div>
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
                  <div
                    className={
                      recommendedSprints.length > 0
                        ? 'mt-1 pt-1 border-t border-[rgba(24,24,27,0.06)]'
                        : ''
                    }
                  >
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
  );
};
