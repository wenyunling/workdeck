import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { ChevronDown, Loader2 } from 'lucide-react';
import type { JiraTransition } from '../shared/types';

export function getStatusDotColor(statusCategory?: string, status?: string): string {
  const s = status ?? '';
  if (statusCategory === 'done' || /完成|已关闭/.test(s)) return 'bg-[#1B9962]';
  if (/待验证|验证中/.test(s)) return 'bg-[#1B9962]';
  if (/评审|审查|review/i.test(s)) return 'bg-[#D4821E]';
  if (statusCategory === 'indeterminate' || /进行|处理/.test(s)) return 'bg-[#3B82F6]';
  return 'bg-[#A1A1AA]';
}

interface StatusDropdownProps {
  issueKey: string;
  status: string;
  statusCategory?: string;
  size?: 'row' | 'header';
  testId?: string;
  onLoadTransitions: (issueKey: string) => Promise<JiraTransition[]>;
  onSelectTransition: (issueKey: string, transition: JiraTransition) => Promise<void> | void;
}

interface MenuCoords {
  top: number;
  left: number;
  minWidth: number;
  openUp: boolean;
}

export const StatusDropdown: React.FC<StatusDropdownProps> = ({
  issueKey,
  status,
  statusCategory,
  size = 'row',
  testId = 'status-dropdown-trigger',
  onLoadTransitions,
  onSelectTransition,
}) => {
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [transitioningId, setTransitioningId] = useState<string | null>(null);
  const [transitions, setTransitions] = useState<JiraTransition[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [coords, setCoords] = useState<MenuCoords | null>(null);

  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);

  const updateCoords = useCallback(() => {
    const el = triggerRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const menuWidth = Math.max(172, rect.width + 48);
    const spaceBelow = window.innerHeight - rect.bottom;
    const openUp = spaceBelow < 220 && rect.top > 180;
    let left = rect.left;
    if (left + menuWidth > window.innerWidth - 10) {
      left = Math.max(10, rect.right - menuWidth);
    }
    setCoords({
      top: openUp ? rect.top - 5 : rect.bottom + 5,
      left,
      minWidth: menuWidth,
      openUp,
    });
  }, []);

  const fetchTransitions = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const list = await onLoadTransitions(issueKey);
      setTransitions(list);
    } catch (err) {
      setError(err instanceof Error ? err.message : '加载状态列表失败');
      setTransitions([]);
    } finally {
      setLoading(false);
    }
  }, [issueKey, onLoadTransitions]);

  const handleToggle = () => {
    if (transitioningId) return;
    if (open) {
      setOpen(false);
      return;
    }
    updateCoords();
    setOpen(true);
    void fetchTransitions();
  };

  useLayoutEffect(() => {
    if (!open) return;
    updateCoords();
  }, [open, updateCoords]);

  useEffect(() => {
    if (!open) return;

    const handleMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) {
        return;
      }
      setOpen(false);
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false);
      }
    };

    const handleScrollOrResize = (e: Event) => {
      if (menuRef.current && e.target instanceof Node && menuRef.current.contains(e.target)) {
        return;
      }
      setOpen(false);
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
  }, [open]);

  const handleSelect = async (t: JiraTransition) => {
    setError(null);
    setOpen(false);
    if (t.fields && t.fields.length > 0) {
      // Delegate immediately to parent modal without keeping row spinner stuck
      void onSelectTransition(issueKey, t);
      return;
    }
    setTransitioningId(t.id);
    try {
      await onSelectTransition(issueKey, t);
    } catch {
      // Parent displays toast with error details
    } finally {
      setTransitioningId(null);
    }
  };

  const busy = Boolean(transitioningId);
  const dotColor = getStatusDotColor(statusCategory, status);

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        data-testid={testId}
        disabled={busy}
        title="点击切换 Jira 状态"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={(e) => {
          e.stopPropagation();
          handleToggle();
        }}
        className={
          size === 'header'
            ? `h-[24px] px-2 rounded-[6px] border inline-flex items-center gap-1.5 text-[11.5px] font-medium transition-all duration-120 shrink-0 ${
                open
                  ? 'bg-[#F4F4F1] border-[rgba(24,24,27,0.14)] text-[#18181B]'
                  : 'bg-[#F8F8F6] border-[rgba(24,24,27,0.09)] text-[#3F3F46] hover:bg-[#F1F1ED] hover:text-[#18181B]'
              }`
            : `h-[24px] px-2 rounded-[6px] border inline-flex items-center gap-1.5 text-[11.5px] transition-all duration-120 shrink-0 ${
                open
                  ? 'bg-white border-[rgba(24,24,27,0.12)] text-[#18181B] shadow-[0_1px_2px_rgba(24,24,27,0.05)]'
                  : 'bg-transparent border-transparent text-[#52525B] hover:bg-white/80 hover:border-[rgba(24,24,27,0.08)] hover:text-[#18181B]'
              }`
        }
      >
        {busy ? (
          <Loader2 className="w-[11px] h-[11px] animate-spin text-[#71717A] shrink-0" />
        ) : (
          <span className={`w-[6px] h-[6px] rounded-full shrink-0 ${dotColor}`} />
        )}
        <span className="whitespace-nowrap">{status}</span>
        <ChevronDown
          className={`w-[11px] h-[11px] text-[#A1A1AA] shrink-0 transition-transform duration-120 ${
            open ? 'rotate-180 text-[#52525B]' : ''
          }`}
          strokeWidth={1.85}
        />
      </button>

      {open &&
        coords &&
        createPortal(
          <div
            ref={menuRef}
            role="menu"
            data-testid="status-dropdown-menu"
            style={{
              position: 'fixed',
              left: coords.left,
              top: coords.openUp ? undefined : coords.top,
              bottom: coords.openUp ? window.innerHeight - coords.top : undefined,
              minWidth: coords.minWidth,
            }}
            className="surface-popover z-[70] max-w-[268px] rounded-[10px] py-1 overflow-hidden"
          >
            <div className="px-2.5 pt-1 pb-1.5 text-[10.5px] font-medium text-[#9E9EA6] border-b border-[rgba(24,24,27,0.06)]">
              切换状态
            </div>

            {loading ? (
              <div className="px-3 py-3 flex items-center gap-2 text-[12px] text-[#71717A]">
                <Loader2 className="w-[12.5px] h-[12.5px] animate-spin shrink-0" />
                <span>获取可用状态…</span>
              </div>
            ) : error ? (
              <div className="px-3 py-2.5 flex flex-col gap-1.5">
                <span className="text-[11.5px] text-[#B91C1C] leading-snug">{error}</span>
                <button
                  type="button"
                  onClick={() => void fetchTransitions()}
                  className="self-start text-[11.5px] font-medium text-[#18181B] underline underline-offset-2"
                >
                  重试
                </button>
              </div>
            ) : transitions.length === 0 ? (
              <div className="px-3 py-2.5 text-[12px] text-[#A1A1AA]">暂无可用流转</div>
            ) : (
              <div className="py-1 max-h-[228px] desktop-scroll">
                {transitions.map((t) => {
                  const showAction =
                    t.name && t.name.trim() !== '' && t.name.trim() !== t.toStatus.trim();
                  return (
                    <button
                      key={t.id}
                      type="button"
                      role="menuitem"
                      data-testid="status-option"
                      onClick={() => void handleSelect(t)}
                      className="w-full px-2.5 py-[6.5px] flex items-center justify-between gap-3 text-left hover:bg-[#F5F5F3] transition-colors duration-100"
                    >
                      <span className="flex items-center gap-2 min-w-0">
                        <span
                          className={`w-[6px] h-[6px] rounded-full shrink-0 ${getStatusDotColor(
                            t.toStatusCategory,
                            t.toStatus,
                          )}`}
                        />
                        <span className="text-[12px] font-medium text-[#18181B] truncate">
                          {t.toStatus}
                        </span>
                      </span>
                      {showAction && (
                        <span className="text-[11px] text-[#A1A1AA] whitespace-nowrap shrink-0">
                          {t.name}
                        </span>
                      )}
                    </button>
                  );
                })}
              </div>
            )}
          </div>,
          document.body,
        )}
    </>
  );
};
