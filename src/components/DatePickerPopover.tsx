import React, { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { formatLocalDate, getTodayLocalDate, pad2, parseLocalDate } from '../shared/dateUtils';
import { inspectDate } from '../shared/holiday';

interface DatePickerPopoverProps {
  anchorRef: React.RefObject<HTMLElement | null>;
  value: string;
  onSelect: (date: string) => void;
  onClose: () => void;
}

const WEEKDAY_HEADERS = ['一', '二', '三', '四', '五', '六', '日'];
const POPOVER_WIDTH = 260;
const POPOVER_EST_HEIGHT = 284;

interface PopoverCoords {
  left: number;
  top?: number;
  bottom?: number;
}

function resolveInitialViewMonth(dateStr: string): { year: number; month: number } {
  try {
    const d = parseLocalDate(dateStr);
    return { year: d.getFullYear(), month: d.getMonth() };
  } catch {
    const now = new Date();
    return { year: now.getFullYear(), month: now.getMonth() };
  }
}

export const DatePickerPopover: React.FC<DatePickerPopoverProps> = ({
  anchorRef,
  value,
  onSelect,
  onClose,
}) => {
  const today = useMemo(() => getTodayLocalDate(), []);
  const initialMonth = useMemo(() => resolveInitialViewMonth(value), [value]);

  const [viewYear, setViewYear] = useState(initialMonth.year);
  const [viewMonth, setViewMonth] = useState(initialMonth.month);
  const [coords, setCoords] = useState<PopoverCoords | null>(null);
  const popoverRef = useRef<HTMLDivElement>(null);

  const updateCoords = useCallback(() => {
    const el = anchorRef.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const spaceBelow = window.innerHeight - rect.bottom;
    const openUp = spaceBelow < POPOVER_EST_HEIGHT && rect.top > POPOVER_EST_HEIGHT;
    let left = rect.left;
    if (left + POPOVER_WIDTH > window.innerWidth - 10) {
      left = Math.max(10, rect.right - POPOVER_WIDTH);
    }
    setCoords({
      left,
      top: openUp ? undefined : rect.bottom + 6,
      bottom: openUp ? window.innerHeight - rect.top + 6 : undefined,
    });
  }, [anchorRef]);

  useLayoutEffect(() => {
    updateCoords();
  }, [updateCoords]);

  useEffect(() => {
    const handleMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (anchorRef.current?.contains(target) || popoverRef.current?.contains(target)) {
        return;
      }
      onClose();
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };

    const handleResize = () => updateCoords();

    document.addEventListener('mousedown', handleMouseDown);
    window.addEventListener('keydown', handleKeyDown, true);
    window.addEventListener('resize', handleResize);
    return () => {
      document.removeEventListener('mousedown', handleMouseDown);
      window.removeEventListener('keydown', handleKeyDown, true);
      window.removeEventListener('resize', handleResize);
    };
  }, [anchorRef, onClose, updateCoords]);

  const calendarCells = useMemo(() => {
    const firstOfMonth = new Date(viewYear, viewMonth, 1, 12, 0, 0, 0);
    const jsDay = firstOfMonth.getDay(); // 0=Sun..6=Sat
    const mondayOffset = jsDay === 0 ? 6 : jsDay - 1;
    const startDate = new Date(viewYear, viewMonth, 1 - mondayOffset, 12, 0, 0, 0);

    const cells: {
      dateStr: string;
      day: number;
      inCurrentMonth: boolean;
      isHoliday: boolean;
      isMakeup: boolean;
      holidayName?: string;
      isWeekend: boolean;
    }[] = [];

    for (let i = 0; i < 42; i++) {
      const d = new Date(startDate);
      d.setDate(startDate.getDate() + i);
      const dateStr = formatLocalDate(d);
      const info = inspectDate(dateStr);
      const isoDay = d.getDay() === 0 ? 7 : d.getDay();
      cells.push({
        dateStr,
        day: d.getDate(),
        inCurrentMonth: d.getMonth() === viewMonth && d.getFullYear() === viewYear,
        isHoliday: info.isHoliday,
        isMakeup: info.isMakeupWorkday,
        holidayName: info.holidayName,
        isWeekend: isoDay >= 6,
      });
    }
    return cells;
  }, [viewMonth, viewYear]);

  const shiftMonth = (delta: number) => {
    const next = new Date(viewYear, viewMonth + delta, 1, 12, 0, 0, 0);
    setViewYear(next.getFullYear());
    setViewMonth(next.getMonth());
  };

  if (!coords) return null;

  return createPortal(
    <div
      ref={popoverRef}
      role="dialog"
      aria-label="选择日期"
      data-testid="date-picker-popover"
      style={{
        position: 'fixed',
        left: coords.left,
        top: coords.top,
        bottom: coords.bottom,
        width: POPOVER_WIDTH,
      }}
      className="surface-popover z-[75] rounded-[12px] p-2.5 select-none"
    >
      {/* Month Header */}
      <div className="flex items-center justify-between mb-2">
        <button
          type="button"
          aria-label="上个月"
          onClick={() => shiftMonth(-1)}
          className="w-[26px] h-[26px] rounded-[6px] flex items-center justify-center text-[#52525B] hover:bg-[#F4F4F1] hover:text-[#18181B] transition-colors duration-120"
        >
          <ChevronLeft className="w-[14px] h-[14px]" strokeWidth={1.85} />
        </button>

        <span className="text-[13px] font-semibold text-[#18181B] font-mono-num tabular-nums">
          {viewYear}年{pad2(viewMonth + 1)}月
        </span>

        <button
          type="button"
          aria-label="下个月"
          onClick={() => shiftMonth(1)}
          className="w-[26px] h-[26px] rounded-[6px] flex items-center justify-center text-[#52525B] hover:bg-[#F4F4F1] hover:text-[#18181B] transition-colors duration-120"
        >
          <ChevronRight className="w-[14px] h-[14px]" strokeWidth={1.85} />
        </button>
      </div>

      {/* Mon–Sun Header */}
      <div className="grid grid-cols-7 mb-1">
        {WEEKDAY_HEADERS.map((label, idx) => (
          <span
            key={label}
            className={`h-[22px] flex items-center justify-center text-[11px] font-medium ${
              idx >= 5 ? 'text-[#B4B4BA]' : 'text-[#71717A]'
            }`}
          >
            {label}
          </span>
        ))}
      </div>

      {/* Day Grid */}
      <div className="grid grid-cols-7 gap-y-[2px]">
        {calendarCells.map((cell) => {
          const isSelected = cell.dateStr === value;
          const isToday = cell.dateStr === today;
          const tooltip = cell.isHoliday
            ? `${cell.holidayName || '休'}（法定节假日）`
            : cell.isMakeup
              ? '调休补班'
              : isToday
                ? '今天'
                : undefined;

          return (
            <button
              key={cell.dateStr}
              type="button"
              title={tooltip}
              data-date={cell.dateStr}
              onClick={() => {
                onSelect(cell.dateStr);
                onClose();
              }}
              className={`relative h-[30px] w-full rounded-[6px] flex flex-col items-center justify-center text-[12px] font-mono-num tabular-nums transition-colors duration-100 ${
                isSelected
                  ? 'bg-[#18181B] text-white font-semibold'
                  : isToday
                    ? 'text-[#18181B] font-semibold ring-1 ring-inset ring-[rgba(24,24,27,0.22)] hover:bg-[#F4F4F1]'
                    : !cell.inCurrentMonth
                      ? 'text-[#D4D4D8] hover:bg-[#F5F5F3]'
                      : cell.isHoliday || cell.isWeekend
                        ? 'text-[#8F8F96] hover:bg-[#F4F4F1]'
                        : 'text-[#27272A] hover:bg-[#F4F4F1]'
              }`}
            >
              <span className="leading-none">{cell.day}</span>
              {(cell.isHoliday || cell.isMakeup) && (
                <span
                  aria-hidden="true"
                  className={`absolute bottom-[2.5px] w-[3.5px] h-[3.5px] rounded-full ${
                    isSelected
                      ? cell.isHoliday
                        ? 'bg-[#FCA5A5]'
                        : 'bg-[#FCD34D]'
                      : cell.isHoliday
                        ? 'bg-[#C96B6B]'
                        : 'bg-[#D4821E]'
                  }`}
                />
              )}
            </button>
          );
        })}
      </div>

      {/* Footer: Crisp Divider + Legend + Quick Today Jump */}
      <div className="mt-1.5 pt-2 border-t border-black/[0.06] flex items-center justify-between px-0.5">
        <div className="flex items-center gap-2.5 text-[10.5px] text-[#8F8F96]">
          <span className="inline-flex items-center gap-1">
            <span className="w-[4.5px] h-[4.5px] rounded-full bg-[#C96B6B]" />
            休
          </span>
          <span className="inline-flex items-center gap-1">
            <span className="w-[4.5px] h-[4.5px] rounded-full bg-[#D4821E]" />
            班
          </span>
        </div>

        <button
          type="button"
          onClick={() => {
            onSelect(today);
            onClose();
          }}
          className="h-[22px] px-2 rounded-[5px] text-[11.5px] font-medium text-[#18181B] hover:bg-[#F4F4F1] transition-colors duration-120"
        >
          今天
        </button>
      </div>
    </div>,
    document.body,
  );
};
