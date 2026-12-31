import { describe, expect, it } from 'vitest';
import {
  formatHours,
  formatHoursFixed,
  formatWeekRangeLabel,
  getIsoWeekday,
  getWeekBounds,
  parseDurationToSeconds,
  shiftWeek,
} from '../src/shared/dateUtils';

describe('dateUtils', () => {
  it('computes Monday-Sunday bounds for mid-week and Sunday dates', () => {
    const wed = getWeekBounds('2026-12-30');
    expect(wed.weekStart).toBe('2026-12-28');
    expect(wed.weekEnd).toBe('2027-01-03');
    expect(wed.dates).toHaveLength(7);

    const sun = getWeekBounds('2027-01-03');
    expect(sun.weekStart).toBe('2026-12-28');
    expect(sun.weekEnd).toBe('2027-01-03');
  });

  it('shifts weeks and computes ISO weekdays accurately', () => {
    expect(shiftWeek('2026-12-28', -1)).toBe('2026-12-21');
    expect(shiftWeek('2026-12-28', 1)).toBe('2027-01-04');
    expect(getIsoWeekday('2026-12-28')).toBe(1);
    expect(getIsoWeekday('2027-01-03')).toBe(7);
  });

  it('formats hours and week range labels cleanly', () => {
    expect(formatHours(0)).toBe('0h');
    expect(formatHours(5400)).toBe('1.5h');
    expect(formatHours(7200)).toBe('2h');
    expect(formatHoursFixed(0)).toBe('0.0h');
    expect(formatHoursFixed(9000)).toBe('2.5h');
    expect(parseDurationToSeconds(1.5)).toBe(5400);
    expect(formatWeekRangeLabel('2026-12-28', '2027-01-03')).toBe('2026年12月28日 – 2027年1月3日');
  });
});
