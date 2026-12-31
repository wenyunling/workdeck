import React from 'react';
import { CalendarDays, Check, CheckSquare, Clock, Plus, Settings } from 'lucide-react';
import { formatHours } from '../shared/dateUtils';

export type NavTab = 'overview' | 'tasks' | 'settings';

interface SidebarProps {
  activeTab: NavTab;
  onSelectTab: (tab: NavTab) => void;
  onOpenQuickLog: () => void;
  todayTotalSeconds: number;
  targetSecondsPerDay: number;
  displayName: string;
  jiraEmail?: string;
  isConfigured?: boolean;
}

const NAV_ITEMS: { id: NavTab; label: string; testId: string; icon: typeof CalendarDays }[] = [
  { id: 'overview', label: '本周概览', testId: 'nav-overview', icon: CalendarDays },
  { id: 'tasks', label: '我的任务', testId: 'nav-tasks', icon: CheckSquare },
  { id: 'settings', label: '设置', testId: 'nav-settings', icon: Settings },
];

export const Sidebar: React.FC<SidebarProps> = ({
  activeTab,
  onSelectTab,
  onOpenQuickLog,
  todayTotalSeconds,
  targetSecondsPerDay,
  displayName,
  jiraEmail = '',
  isConfigured = false,
}) => {
  const safeTarget = Math.max(targetSecondsPerDay, 3600);
  const progressPct = Math.min(100, Math.round((todayTotalSeconds / safeTarget) * 100));
  const isMet = todayTotalSeconds >= targetSecondsPerDay && targetSecondsPerDay > 0;
  const isPartial = todayTotalSeconds > 0 && todayTotalSeconds < targetSecondsPerDay;
  const remainingSeconds = Math.max(0, targetSecondsPerDay - todayTotalSeconds);

  const barColorClass = isMet
    ? 'bg-[#1B9962]'
    : isPartial
      ? 'bg-[#D4821E]'
      : 'bg-[#D4D4D8]';

  const progressTooltip = isMet
    ? `今日目标已达标（${formatHours(todayTotalSeconds)} / ${formatHours(targetSecondsPerDay)}）`
    : remainingSeconds > 0
      ? `今日还差 ${formatHours(remainingSeconds)}`
      : '今日暂未记录工时';

  const userLabel =
    displayName.trim() ||
    (isConfigured && jiraEmail.trim() ? jiraEmail.trim().split('@')[0] : '');

  return (
    <aside className="w-[192px] shrink-0 bg-[#EEEEEA] border-r border-[rgba(24,24,27,0.08)] flex flex-col justify-between h-full select-none">
      {/* Top: Brand + Primary Action + Nav */}
      <div className="px-3 pt-3.5 pb-3 flex flex-col gap-3">
        <div className="flex items-center gap-2.5 px-1.5 pb-0.5">
          <div className="w-[24px] h-[24px] rounded-[7px] bg-[#18181B] shadow-[0_1px_2px_rgba(24,24,27,0.22),inset_0_1px_0_rgba(255,255,255,0.14)] flex items-center justify-center shrink-0">
            <Clock className="w-[13px] h-[13px] text-white" strokeWidth={2.1} />
          </div>
          <span className="text-[14.5px] font-semibold tracking-[-0.025em] text-[#18181B] truncate">
            Workdeck
          </span>
        </div>

        <button
          type="button"
          data-testid="open-log-modal"
          onClick={onOpenQuickLog}
          className="w-full h-[34px] px-3 rounded-[8px] bg-[#18181B] hover:bg-[#27272A] active:bg-[#09090B] text-white text-[12.5px] font-medium flex items-center justify-center gap-1.5 shadow-[0_1px_2px_rgba(24,24,27,0.18),inset_0_1px_0_rgba(255,255,255,0.12)] transition-all duration-[140ms]"
        >
          <Plus className="w-[14px] h-[14px]" strokeWidth={2.15} />
          <span>记工时</span>
        </button>

        <nav aria-label="主导航" className="flex flex-col gap-0.5 mt-0.5">
          {NAV_ITEMS.map((item) => {
            const Icon = item.icon;
            const active = activeTab === item.id;
            return (
              <button
                key={item.id}
                type="button"
                data-testid={item.testId}
                onClick={() => onSelectTab(item.id)}
                className={`w-full h-[33px] px-2.5 rounded-[8px] flex items-center gap-2.5 text-[13px] transition-all duration-[140ms] border ${
                  active
                    ? 'bg-white text-[#18181B] font-medium border-[rgba(24,24,27,0.08)] shadow-[0_1px_2px_rgba(24,24,27,0.05),0_2px_6px_-3px_rgba(24,24,27,0.06)]'
                    : 'bg-transparent text-[#52525B] font-normal border-transparent hover:bg-[#E4E4DF]/75 hover:text-[#18181B]'
                }`}
              >
                <Icon
                  className={`w-[15px] h-[15px] shrink-0 ${active ? 'text-[#18181B]' : 'text-[#71717A]'}`}
                  strokeWidth={active ? 1.9 : 1.7}
                />
                <span className="truncate">{item.label}</span>
              </button>
            );
          })}
        </nav>
      </div>

      {/* Bottom: Today Progress + Clean User Footer */}
      <div className="px-3.5 py-3 border-t border-[rgba(24,24,27,0.07)] flex flex-col gap-2.5">
        <div title={progressTooltip} className="px-0.5">
          <div className="flex items-center justify-between mb-1.5 gap-2">
            <span className="text-[11.5px] font-medium text-[#71717A] inline-flex items-center gap-1">
              <span>今日</span>
              {isMet && <Check className="w-[12px] h-[12px] text-[#1B9962]" strokeWidth={2.35} />}
            </span>
            <span className="text-[11.5px] font-mono-num tabular-nums whitespace-nowrap">
              <span
                className={`font-semibold ${
                  isMet ? 'text-[#157F50]' : isPartial ? 'text-[#9F5E10]' : 'text-[#18181B]'
                }`}
              >
                {formatHours(todayTotalSeconds)}
              </span>
              <span className="text-[#9E9EA6]"> / {formatHours(targetSecondsPerDay)}</span>
            </span>
          </div>
          <div className="w-full h-[5px] rounded-full bg-[rgba(24,24,27,0.08)] overflow-hidden">
            <div
              className={`h-full rounded-full transition-all duration-300 ${barColorClass}`}
              style={{ width: `${progressPct}%` }}
            />
          </div>
        </div>

        <div className="flex items-center pt-2.5 border-t border-[rgba(24,24,27,0.06)] gap-2 min-w-0 px-0.5">
          {userLabel ? (
            <>
              <span className="w-[22px] h-[22px] rounded-full bg-white border border-[rgba(24,24,27,0.09)] shadow-[0_1px_1px_rgba(24,24,27,0.04)] text-[10px] font-semibold text-[#3F3F46] flex items-center justify-center shrink-0">
                {userLabel.slice(0, 1).toUpperCase()}
              </span>
              <span className="text-[12px] font-medium text-[#3F3F46] truncate">{userLabel}</span>
            </>
          ) : (
            <span className="inline-flex items-center gap-1.5 text-[11.5px] text-[#A1A1AA] truncate">
              <span className="w-[6px] h-[6px] rounded-full bg-[#D4D4D8] shrink-0" />
              <span>未连接</span>
            </span>
          )}
        </div>
      </div>
    </aside>
  );
};
