import React from 'react';
import { ChevronLeft, ChevronRight, Clock, Plus, RefreshCw, Settings } from 'lucide-react';
import type { DaySummary, WeekSummary, WorklogItem } from '../shared/types';
import {
  formatDateChinese,
  formatHours,
  formatWeekHeaderParts,
  getWeekdayLabel,
} from '../shared/dateUtils';
import { WeekChart } from './WeekChart';
import { WorklogRow } from './WorklogRow';

interface OverviewViewProps {
  weekSummary: WeekSummary | null;
  selectedDate: string;
  loading: boolean;
  refreshing: boolean;
  error: string | null;
  overtimeTargetSeconds: number;
  onGoToSettings?: () => void;
  onSelectDate: (date: string) => void;
  onShiftWeek: (deltaWeeks: number) => void;
  onJumpToday: () => void;
  onRefresh: () => void;
  onAddLog: (date: string, suggestedHours?: number) => void;
  onEditLog: (item: WorklogItem) => void;
  onDeleteLog: (id: number) => Promise<void>;
}

export const OverviewView: React.FC<OverviewViewProps> = ({
  weekSummary,
  selectedDate,
  loading,
  refreshing,
  error,
  overtimeTargetSeconds,
  onGoToSettings,
  onSelectDate,
  onShiftWeek,
  onJumpToday,
  onRefresh,
  onAddLog,
  onEditLog,
  onDeleteLog,
}) => {
  const selectedDay: DaySummary | undefined =
    weekSummary?.days.find((d) => d.date === selectedDate) ?? weekSummary?.days[0];

  const targetSeconds = weekSummary?.targetSecondsPerDay ?? 7.5 * 3600;
  const fallbackWorkdayCount = weekSummary
    ? weekSummary.days.filter((d) => d.isWorkday).length
    : 5;
  const workdayCount =
    weekSummary && typeof weekSummary.workdayCount === 'number'
      ? weekSummary.workdayCount
      : fallbackWorkdayCount;
  const weekTargetSeconds =
    weekSummary && typeof weekSummary.weekTargetSeconds === 'number'
      ? weekSummary.weekTargetSeconds
      : workdayCount * targetSeconds;

  const weekTotalSeconds = weekSummary?.weekTotalSeconds ?? 0;
  const weekMet = weekTargetSeconds > 0 && weekTotalSeconds >= weekTargetSeconds;
  const weekPartial = weekTotalSeconds > 0 && weekTotalSeconds < weekTargetSeconds;
  const weekPct =
    weekTargetSeconds > 0
      ? Math.min(100, Math.round((weekTotalSeconds / weekTargetSeconds) * 100))
      : weekTotalSeconds > 0
        ? 100
        : 0;
  const weekBarColor = weekMet
    ? 'bg-[#1B9962]'
    : weekPartial
      ? 'bg-[#D4821E]'
      : 'bg-[#D4D4D8]';

  const dayTotal = selectedDay?.totalSeconds ?? 0;
  const remainingSeconds = Math.max(0, targetSeconds - dayTotal);
  const remainingOvertimeSeconds = Math.max(0, overtimeTargetSeconds - dayTotal);
  const isMet = dayTotal >= targetSeconds && targetSeconds > 0;
  const isPartial = dayTotal > 0 && dayTotal < targetSeconds;
  const isTodaySelected = selectedDay?.date === weekSummary?.todayDate;

  const isCurrentWeek = Boolean(
    weekSummary &&
      weekSummary.todayDate >= weekSummary.weekStart &&
      weekSummary.todayDate <= weekSummary.weekEnd,
  );

  const isUnconfiguredError = Boolean(
    error && /设置|URL|Token|邮箱|配置|凭证|未填写|未连接|未配置/i.test(error),
  );

  const headerParts = weekSummary
    ? formatWeekHeaderParts(weekSummary.weekStart, weekSummary.weekEnd)
    : null;

  return (
    <div className="h-full flex flex-col desktop-scroll">
      <div className="w-full max-w-[920px] mx-auto px-6 pt-5 pb-5 flex flex-col gap-3.5">
        {/* Top Week Header — Left Editorial Date / Right Strictly Anchored Controls */}
        <header className="min-h-[34px] flex items-center justify-between gap-3 flex-nowrap">
          <div className="min-w-0 flex items-baseline gap-2">
            {headerParts ? (
              <>
                <h1 className="text-[16px] min-[900px]:text-[17px] font-semibold tracking-[-0.02em] text-[#18181B] whitespace-nowrap tabular-nums truncate">
                  {headerParts.range}
                </h1>
                <span className="text-[12.5px] min-[900px]:text-[13px] font-normal text-[#A1A1AA] font-mono-num tabular-nums whitespace-nowrap shrink-0">
                  {headerParts.year}
                </span>
              </>
            ) : (
              <h1 className="text-[17px] font-semibold tracking-[-0.02em] text-[#18181B] whitespace-nowrap">
                本周概览
              </h1>
            )}
          </div>

          <div className="flex items-center gap-2 min-[900px]:gap-2.5 shrink-0 flex-nowrap">
            {weekSummary && (
              <>
                <div
                  className="flex items-center gap-2 whitespace-nowrap shrink-0"
                  title={`本周 ${workdayCount} 个工作日`}
                >
                  <div className="hidden min-[860px]:block w-[52px] min-[920px]:w-[78px] h-[5px] rounded-full bg-[rgba(24,24,27,0.08)] overflow-hidden shrink-0">
                    <div
                      className={`h-full rounded-full transition-all duration-300 ${weekBarColor}`}
                      style={{ width: `${weekPct}%` }}
                    />
                  </div>
                  <span className="text-[12px] font-mono-num tabular-nums whitespace-nowrap">
                    <span
                      className={`font-semibold ${
                        weekMet
                          ? 'text-[#157F50]'
                          : weekPartial
                            ? 'text-[#9F5E10]'
                            : 'text-[#18181B]'
                      }`}
                    >
                      {formatHours(weekTotalSeconds)}
                    </span>
                    <span className="text-[#9E9EA6]"> / {formatHours(weekTargetSeconds)}</span>
                  </span>
                </div>

                <span
                  aria-hidden="true"
                  className="h-[14px] w-px bg-[rgba(24,24,27,0.1)] shrink-0"
                />
              </>
            )}

            <div className="surface-control inline-flex items-center rounded-[8px] overflow-hidden shrink-0">
              <button
                type="button"
                aria-label="上一周"
                title="上一周"
                onClick={() => onShiftWeek(-1)}
                className="w-[26px] min-[900px]:w-[28px] h-[26px] flex items-center justify-center text-[#52525B] hover:bg-[#F4F4F1] hover:text-[#18181B] transition-colors duration-120"
              >
                <ChevronLeft className="w-[14px] h-[14px]" strokeWidth={1.85} />
              </button>
              <button
                type="button"
                onClick={onJumpToday}
                className={`h-[26px] px-2 min-[900px]:px-2.5 text-[12px] border-x border-[rgba(24,24,27,0.08)] transition-colors duration-120 whitespace-nowrap ${
                  isCurrentWeek
                    ? 'text-[#18181B] font-medium bg-[#F5F5F3]'
                    : 'text-[#52525B] hover:bg-[#F4F4F1] hover:text-[#18181B]'
                }`}
              >
                本周
              </button>
              <button
                type="button"
                aria-label="下一周"
                title="下一周"
                onClick={() => onShiftWeek(1)}
                className="w-[26px] min-[900px]:w-[28px] h-[26px] flex items-center justify-center text-[#52525B] hover:bg-[#F4F4F1] hover:text-[#18181B] transition-colors duration-120"
              >
                <ChevronRight className="w-[14px] h-[14px]" strokeWidth={1.85} />
              </button>
            </div>

            <button
              type="button"
              aria-label="刷新工时数据"
              title="刷新"
              disabled={refreshing}
              onClick={onRefresh}
              className="surface-control w-[28px] h-[28px] rounded-[8px] hover:bg-[#F4F4F1] text-[#52525B] hover:text-[#18181B] flex items-center justify-center transition-colors duration-120 disabled:opacity-50 shrink-0"
            >
              <RefreshCw
                className={`w-[13.5px] h-[13.5px] ${refreshing ? 'animate-spin' : ''}`}
                strokeWidth={1.8}
              />
            </button>
          </div>
        </header>

        {/* Unconfigured Panel or Inline Error */}
        {isUnconfiguredError ? (
          <div className="surface-card rounded-[12px] py-12 px-6 flex flex-col items-center justify-center text-center">
            <div className="w-[38px] h-[38px] rounded-[10px] bg-[#F4F4F1] border border-[rgba(24,24,27,0.08)] flex items-center justify-center mb-3">
              <Settings className="w-[18px] h-[18px] text-[#71717A]" strokeWidth={1.75} />
            </div>
            <h2 className="text-[14px] font-semibold text-[#18181B] mb-3.5">
              尚未连接 Jira 与 Tempo
            </h2>
            {onGoToSettings && (
              <button
                type="button"
                onClick={onGoToSettings}
                className="h-[31px] px-4 rounded-[8px] bg-[#18181B] hover:bg-[#27272A] text-white text-[12.5px] font-medium shadow-[0_1px_2px_rgba(24,24,27,0.18)] transition-colors duration-120"
              >
                前往设置
              </button>
            )}
          </div>
        ) : (
          error && (
            <div className="px-3.5 py-2.5 rounded-[9px] border border-[#FECACA] bg-[#FEF2F2] text-[#B91C1C] text-[12.5px] flex items-center justify-between">
              <span>{error}</span>
              <button
                type="button"
                onClick={onRefresh}
                className="text-[12px] font-medium underline underline-offset-2 ml-3 shrink-0"
              >
                重试
              </button>
            </div>
          )
        )}

        {/* 7-Day Chart */}
        {loading && !weekSummary ? (
          <div className="surface-card rounded-[12px] h-[206px] animate-pulse" />
        ) : weekSummary ? (
          <WeekChart
            days={weekSummary.days}
            targetSecondsPerDay={weekSummary.targetSecondsPerDay}
            selectedDate={selectedDay?.date ?? selectedDate}
            todayDate={weekSummary.todayDate}
            onSelectDate={onSelectDate}
          />
        ) : null}

        {/* Selected Day Detail Card */}
        {selectedDay && (
          <section className="surface-card rounded-[12px] overflow-hidden">
            {/* Day Header */}
            <div className="px-4 py-2.5 border-b border-[rgba(24,24,27,0.06)] flex items-center justify-between gap-2 flex-wrap">
              <div className="flex items-center gap-2 min-w-0">
                <h2 className="text-[13.5px] font-semibold text-[#18181B] tabular-nums whitespace-nowrap">
                  {formatDateChinese(selectedDay.date)} · {getWeekdayLabel(selectedDay.weekday)}
                </h2>
                {isTodaySelected && (
                  <span className="text-[10.5px] font-medium text-[#52525B] bg-[#F4F4F1] border border-[rgba(24,24,27,0.08)] px-1.5 py-[1px] rounded-[4px]">
                    今天
                  </span>
                )}
                {selectedDay.isHoliday && (
                  <span className="text-[10.5px] font-medium text-[#B45353] bg-[#FDF3F3] border border-[#F2D5D5] px-1.5 py-[1px] rounded-[4px]">
                    {selectedDay.holidayName || '休'}
                  </span>
                )}
                {!selectedDay.isHoliday && selectedDay.isMakeupWorkday && (
                  <span className="text-[10.5px] font-medium text-[#A16207] bg-[#FCF6EC] border border-[#EAD6B5] px-1.5 py-[1px] rounded-[4px]">
                    补班
                  </span>
                )}
                <span aria-hidden="true" className="h-3.5 w-px bg-[rgba(24,24,27,0.1)] mx-0.5" />
                <span
                  className={`font-mono-num tabular-nums text-[13px] font-semibold ${
                    isMet
                      ? 'text-[#157F50]'
                      : isPartial
                        ? 'text-[#9F5E10]'
                        : 'text-[#A1A1AA]'
                  }`}
                >
                  {formatHours(dayTotal)}
                </span>
              </div>

              <div className="flex items-center gap-1.5 shrink-0">
                {selectedDay.isWorkday && remainingSeconds > 0 && (
                  <button
                    type="button"
                    title={`按 ${formatHours(targetSeconds)} 补满剩余 ${formatHours(remainingSeconds)}`}
                    onClick={() =>
                      onAddLog(
                        selectedDay.date,
                        Math.round((remainingSeconds / 3600) * 100) / 100,
                      )
                    }
                    className="h-[26px] px-2.5 rounded-[7px] border border-[#EAD6B5] bg-[#FCF6EC] hover:border-[#D4821E] text-[#A16207] text-[12px] font-medium tabular-nums transition-colors duration-120 whitespace-nowrap"
                  >
                    不加班补满
                  </button>
                )}
                {selectedDay.isWorkday && remainingOvertimeSeconds > 0 && (
                  <button
                    type="button"
                    title={`按 ${formatHours(overtimeTargetSeconds)} 补满剩余 ${formatHours(remainingOvertimeSeconds)}`}
                    onClick={() =>
                      onAddLog(
                        selectedDay.date,
                        Math.round((remainingOvertimeSeconds / 3600) * 100) / 100,
                      )
                    }
                    className="h-[26px] px-2.5 rounded-[7px] border border-[rgba(24,24,27,0.1)] bg-[#F4F4F1] hover:border-[rgba(24,24,27,0.22)] text-[#3F3F46] text-[12px] font-medium tabular-nums transition-colors duration-120 whitespace-nowrap"
                  >
                    加班补满
                  </button>
                )}
                <button
                  type="button"
                  data-testid="day-add-log-btn"
                  title="记一笔"
                  aria-label="记一笔"
                  onClick={() => onAddLog(selectedDay.date)}
                  className="w-[26px] h-[26px] rounded-[7px] bg-[#18181B] hover:bg-[#27272A] active:bg-[#09090B] text-white flex items-center justify-center shadow-[0_1px_2px_rgba(24,24,27,0.18)] transition-colors duration-120 shrink-0"
                >
                  <Plus className="w-[14px] h-[14px]" strokeWidth={2.2} />
                </button>
              </div>
            </div>

            {/* Worklog Rows or Clean Empty State */}
            {selectedDay.items.length > 0 ? (
              <div className="divide-y divide-[rgba(24,24,27,0.06)]">
                {selectedDay.items.map((item) => (
                  <WorklogRow
                    key={item.id}
                    item={item}
                    onEdit={onEditLog}
                    onDelete={onDeleteLog}
                  />
                ))}
              </div>
            ) : (
              <div
                data-testid="empty-day-state"
                className="py-12 px-4 flex flex-col items-center justify-center text-center"
              >
                <div className="w-[36px] h-[36px] rounded-[10px] bg-[#F4F4F1] border border-[rgba(24,24,27,0.07)] flex items-center justify-center mb-2.5">
                  <Clock className="w-[16px] h-[16px] text-[#A1A1AA]" strokeWidth={1.75} />
                </div>
                <p className="text-[13px] font-medium text-[#52525B] mb-3">当日暂无工时</p>
                <button
                  type="button"
                  onClick={() => onAddLog(selectedDay.date)}
                  className="surface-control h-[29px] px-3.5 rounded-[7px] hover:bg-[#F4F4F1] text-[#18181B] text-[12.5px] font-medium inline-flex items-center gap-1.5 transition-colors duration-120"
                >
                  <Plus className="w-[13px] h-[13px]" strokeWidth={2} />
                  <span>记一笔</span>
                </button>
              </div>
            )}
          </section>
        )}
      </div>
    </div>
  );
};
