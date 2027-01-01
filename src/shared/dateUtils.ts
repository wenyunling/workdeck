export function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

/** Formats a Date object as YYYY-MM-DD in local timezone. */
export function formatLocalDate(date: Date): string {
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`;
}

/** Parses YYYY-MM-DD into a Date at local noon to avoid DST edge cases. */
export function parseLocalDate(dateStr: string): Date {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dateStr.trim());
  if (!match) {
    throw new Error(`无效的日期格式: ${dateStr}`);
  }
  const year = Number(match[1]);
  const month = Number(match[2]) - 1;
  const day = Number(match[3]);
  const d = new Date(year, month, day, 12, 0, 0, 0);
  if (d.getFullYear() !== year || d.getMonth() !== month || d.getDate() !== day) {
    throw new Error(`无效的日期: ${dateStr}`);
  }
  return d;
}

export function getTodayLocalDate(now: Date = new Date()): string {
  return formatLocalDate(now);
}

/** Returns ISO weekday: 1 (Mon) .. 7 (Sun). */
export function getIsoWeekday(dateStr: string): number {
  const d = parseLocalDate(dateStr);
  const day = d.getDay();
  return day === 0 ? 7 : day;
}

/** Returns Monday..Sunday bounds and all 7 dates for the week containing anchorDate. */
export function getWeekBounds(anchorDate: string | Date): {
  weekStart: string;
  weekEnd: string;
  dates: string[];
} {
  const d = typeof anchorDate === 'string' ? parseLocalDate(anchorDate) : new Date(anchorDate);
  d.setHours(12, 0, 0, 0);
  const day = d.getDay();
  const diffToMonday = day === 0 ? -6 : 1 - day;
  const monday = new Date(d);
  monday.setDate(d.getDate() + diffToMonday);

  const dates: string[] = [];
  for (let i = 0; i < 7; i++) {
    const cur = new Date(monday);
    cur.setDate(monday.getDate() + i);
    dates.push(formatLocalDate(cur));
  }
  return {
    weekStart: dates[0],
    weekEnd: dates[6],
    dates,
  };
}

export function addDays(dateStr: string, delta: number): string {
  const d = parseLocalDate(dateStr);
  d.setDate(d.getDate() + delta);
  return formatLocalDate(d);
}

export function shiftWeek(weekStart: string, deltaWeeks: number): string {
  return addDays(weekStart, deltaWeeks * 7);
}

export function formatHours(seconds: number): string {
  const hours = seconds / 3600;
  if (!Number.isFinite(hours) || hours <= 0) return '0h';
  const rounded = Math.round(hours * 100) / 100;
  return `${Number.isInteger(rounded) ? rounded.toFixed(0) : String(rounded)}h`;
}

export function formatHoursFixed(seconds: number): string {
  const hours = seconds / 3600;
  if (!Number.isFinite(hours) || hours <= 0) return '0.0h';
  return `${(Math.round(hours * 10) / 10).toFixed(1)}h`;
}

/** Converts hours into exact Jira duration ("Xh Ym" / "Xh" / "Ym"), never emitting "d". */
export function formatHoursToJiraDuration(hours: number): string {
  if (!Number.isFinite(hours) || hours <= 0) return '';
  const totalMinutes = Math.max(1, Math.round(hours * 60));
  const h = Math.floor(totalMinutes / 60);
  const m = totalMinutes % 60;
  if (h > 0 && m > 0) return `${h}h ${m}m`;
  if (h > 0) return `${h}h`;
  return `${m}m`;
}

export function parseDurationToSeconds(hours: number): number {
  if (!Number.isFinite(hours) || hours <= 0) {
    throw new Error('工时必须大于 0');
  }
  if (hours > 24) {
    throw new Error('单条工时不能超过 24 小时');
  }
  return Math.round(hours * 3600);
}

const WEEKDAY_LABELS = ['', '周一', '周二', '周三', '周四', '周五', '周六', '周日'];

export function getWeekdayLabel(weekday: number): string {
  return WEEKDAY_LABELS[weekday] ?? '';
}

export function formatWeekRangeLabel(weekStart: string, weekEnd: string): string {
  const s = parseLocalDate(weekStart);
  const e = parseLocalDate(weekEnd);
  if (s.getFullYear() !== e.getFullYear()) {
    return `${s.getFullYear()}年${s.getMonth() + 1}月${s.getDate()}日 – ${e.getFullYear()}年${e.getMonth() + 1}月${e.getDate()}日`;
  }
  if (s.getMonth() !== e.getMonth()) {
    return `${s.getFullYear()}年${s.getMonth() + 1}月${s.getDate()}日 – ${e.getMonth() + 1}月${e.getDate()}日`;
  }
  return `${s.getFullYear()}年${s.getMonth() + 1}月${s.getDate()}日 – ${e.getDate()}日`;
}

export function formatWeekHeaderParts(
  weekStart: string,
  weekEnd: string,
): { range: string; year: string } {
  const s = parseLocalDate(weekStart);
  const e = parseLocalDate(weekEnd);
  const sy = s.getFullYear();
  const ey = e.getFullYear();
  const sm = s.getMonth() + 1;
  const em = e.getMonth() + 1;
  const sd = s.getDate();
  const ed = e.getDate();

  if (sy !== ey) {
    return {
      range: `${sm}月${sd}日 – ${em}月${ed}日`,
      year: `${sy}–${ey}`,
    };
  }
  if (sm !== em) {
    return {
      range: `${sm}月${sd}日 – ${em}月${ed}日`,
      year: `${sy}`,
    };
  }
  return {
    range: `${sm}月${sd}日 – ${ed}日`,
    year: `${sy}`,
  };
}

export function formatDateShort(dateStr: string): string {
  const d = parseLocalDate(dateStr);
  return `${d.getMonth() + 1}/${d.getDate()}`;
}

export function formatDateChinese(dateStr: string): string {
  const d = parseLocalDate(dateStr);
  return `${d.getMonth() + 1}月${d.getDate()}日`;
}

export function formatLocalTime(now: Date = new Date()): string {
  return `${pad2(now.getHours())}:${pad2(now.getMinutes())}`;
}

/** Returns a compact, word-safe Sprint badge label (e.g. "Sprint 24 · 稳定性专项" -> "Sprint 24"). */
export function formatShortSprintName(name?: string): string {
  const trimmed = (name ?? '').trim();
  if (!trimmed) return 'Sprint';
  const match = /^(sprint\s*#?\d+)/i.exec(trimmed);
  if (match) return match[1].replace(/\s+/g, ' ');
  const firstSegment = trimmed.split(/[·|—–-]/)[0]?.trim() || trimmed;
  return firstSegment.length > 10 ? firstSegment.slice(0, 10) : firstSegment;
}
