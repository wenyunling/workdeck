import React from 'react';
import type { DaySummary } from '../shared/types';
import { formatDateShort, formatHours, getWeekdayLabel } from '../shared/dateUtils';

interface WeekChartProps {
  days: DaySummary[];
  targetSecondsPerDay: number;
  selectedDate: string;
  todayDate: string;
  onSelectDate: (date: string) => void;
}

const PLOT_HEIGHT = 112;
const VALUE_LABEL_HEIGHT = 22;

export const WeekChart: React.FC<WeekChartProps> = ({
  days,
  targetSecondsPerDay,
  selectedDate,
  todayDate,
  onSelectDate,
}) => {
  const maxDaySeconds = days.reduce((max, d) => Math.max(max, d.totalSeconds), 0);
  const safeTarget = Math.max(targetSecondsPerDay, 3600);
  const maxScaleSeconds = Math.max(safeTarget * 1.28, maxDaySeconds * 1.18);
  const targetRatio = Math.min(0.88, Math.max(0.14, safeTarget / maxScaleSeconds));
  const targetHeightPx = Math.round(targetRatio * PLOT_HEIGHT);
  const targetLineTopPx = VALUE_LABEL_HEIGHT + (PLOT_HEIGHT - targetHeightPx);

  return (
    <div
      data-testid="week-chart"
      className="surface-card rounded-[12px] pt-3 pb-2 pl-4 pr-3"
    >
      <div className="relative">
        {/* Continuous dashed target reference line ending neatly in a right-hand label rail */}
        <div
          aria-hidden="true"
          className="pointer-events-none absolute left-0 right-0 z-10 flex items-center"
          style={{ top: `${targetLineTopPx}px`, transform: 'translateY(-50%)' }}
        >
          <div className="flex-1 border-t border-dashed border-[rgba(24,24,27,0.14)]" />
          <span className="w-[38px] shrink-0 text-right text-[10px] font-mono-num tabular-nums text-[#8F8F96] leading-none">
            {formatHours(targetSecondsPerDay)}
          </span>
        </div>

        {/* Continuous horizontal baseline aligned with the 7 columns */}
        <div
          aria-hidden="true"
          className="pointer-events-none absolute left-0 right-[38px] z-10 h-[1px] bg-[rgba(24,24,27,0.08)]"
          style={{ top: `${VALUE_LABEL_HEIGHT + PLOT_HEIGHT}px` }}
        />

        {/* 7 interactive day columns with reserved right rail (38px) for target label */}
        <div className="grid grid-cols-7 gap-1.5 pr-[38px]">
          {days.map((day, idx) => {
            const isSelected = day.date === selectedDate;
            const isToday = day.date === todayDate;
            const isHoliday = Boolean(day.isHoliday);
            const isMakeup = Boolean(day.isMakeupWorkday);
            const isNonWorkday = isHoliday || !day.isWorkday;
            const isMet = day.totalSeconds >= targetSecondsPerDay && targetSecondsPerDay > 0;
            const isPartial = day.totalSeconds > 0 && day.totalSeconds < targetSecondsPerDay;
            const barHeightPx =
              day.totalSeconds > 0
                ? Math.max(8, Math.round((day.totalSeconds / maxScaleSeconds) * PLOT_HEIGHT))
                : 0;

            const barColor = isMet ? 'bg-[#1B9962]' : isPartial ? 'bg-[#D4821E]' : '';
            const valueColor = isMet
              ? 'text-[#157F50]'
              : isPartial
                ? 'text-[#9F5E10]'
                : 'text-[#D4D4D8]';

            const columnBg = isSelected
              ? 'bg-[#F3F3EF] shadow-[inset_0_0_0_1px_rgba(24,24,27,0.06)]'
              : isHoliday && day.totalSeconds === 0
                ? 'bg-[#FCFAF9]/90 hover:bg-[#F7F5F4]'
                : 'hover:bg-[#F6F6F3]';

            return (
              <button
                key={day.date}
                type="button"
                data-testid={`day-bar-${idx}`}
                data-today={isToday ? 'true' : undefined}
                aria-pressed={isSelected}
                onClick={() => onSelectDate(day.date)}
                className={`group flex flex-col items-center rounded-[10px] px-1 pt-0.5 pb-1.5 transition-all duration-150 ${columnBg}`}
              >
                {/* Value label above bar */}
                <div
                  className={`relative z-20 flex items-center justify-center text-[11px] font-mono-num tabular-nums font-medium ${valueColor}`}
                  style={{ height: `${VALUE_LABEL_HEIGHT}px` }}
                >
                  {day.totalSeconds > 0 ? formatHours(day.totalSeconds) : '—'}
                </div>

                {/* Bar plot with subtle ghost capacity track up to target line */}
                <div
                  className="relative w-full flex items-end justify-center"
                  style={{ height: `${PLOT_HEIGHT}px` }}
                >
                  {!isNonWorkday && (
                    <div
                      aria-hidden="true"
                      className={`w-[30px] max-w-[66%] rounded-[6px] transition-colors duration-150 ${
                        isSelected
                          ? 'bg-black/[0.055]'
                          : 'bg-black/[0.04] group-hover:bg-black/[0.06]'
                      }`}
                      style={{ height: `${targetHeightPx}px` }}
                    />
                  )}
                  {barHeightPx > 0 && (
                    <div
                      className={`absolute bottom-0 z-20 w-[30px] max-w-[66%] rounded-[6px] transition-all duration-200 ${barColor} ${
                        isSelected ? 'opacity-100' : 'opacity-90 group-hover:opacity-100'
                      }`}
                      style={{ height: `${barHeightPx}px` }}
                    />
                  )}
                </div>

                {/* Spacer for continuous baseline */}
                <div className="h-[7px] w-full shrink-0" />

                {/* Weekday + Date + Reserved Holiday/Makeup Badge Row */}
                <div className="relative z-20 flex flex-col items-center gap-[1px] leading-tight">
                  <span
                    className={`relative inline-flex items-center text-[11.5px] ${
                      isSelected
                        ? 'font-semibold text-[#18181B]'
                        : isNonWorkday
                          ? 'font-normal text-[#A1A1AA]'
                          : 'font-medium text-[#52525B]'
                    }`}
                  >
                    {getWeekdayLabel(day.weekday)}
                    {isToday && (
                      <span
                        className="absolute -right-[8px] w-[4px] h-[4px] rounded-full bg-[#18181B]"
                        title="今天"
                      />
                    )}
                  </span>
                  <span
                    className={`text-[10.5px] font-mono-num tabular-nums ${
                      isSelected
                        ? 'text-[#3F3F46] font-medium'
                        : isToday
                          ? 'text-[#18181B] font-medium'
                          : isNonWorkday
                            ? 'text-[#B4B4BA]'
                            : 'text-[#A1A1AA]'
                    }`}
                  >
                    {formatDateShort(day.date)}
                  </span>

                  {/* Consistent 16px reserved row so every date baseline aligns */}
                  <div className="h-[16px] flex items-center justify-center">
                    {isHoliday ? (
                      <span className="text-[#B45353] bg-[#FDF3F3] border border-[#F2D5D5] rounded-[4px] px-1.5 text-[9.5px] leading-[13.5px] font-medium whitespace-nowrap">
                        {day.holidayName || '休'}
                      </span>
                    ) : isMakeup ? (
                      <span className="text-[#A16207] bg-[#FCF6EC] border border-[#EAD6B5] rounded-[4px] px-1.5 text-[9.5px] leading-[13.5px] font-medium whitespace-nowrap">
                        班
                      </span>
                    ) : null}
                  </div>

                  {/* Subtle selected day pill indicator */}
                  <span
                    aria-hidden="true"
                    className={`mt-[1px] h-[2.5px] w-[14px] rounded-full transition-all duration-150 ${
                      isSelected ? 'bg-[#18181B] opacity-100 scale-x-100' : 'bg-transparent opacity-0 scale-x-50'
                    }`}
                  />
                </div>
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
};
