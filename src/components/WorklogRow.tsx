import React, { useState } from 'react';
import { Pencil, Trash2 } from 'lucide-react';
import type { WorklogItem } from '../shared/types';
import { formatHours, formatShortSprintName } from '../shared/dateUtils';

interface WorklogRowProps {
  item: WorklogItem;
  onEdit: (item: WorklogItem) => void;
  onDelete: (id: number) => Promise<void>;
}

export const WorklogRow: React.FC<WorklogRowProps> = ({ item, onEdit, onDelete }) => {
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const [deleting, setDeleting] = useState(false);

  const isSprint = Boolean(item.isActiveSprint);
  const isEpic = Boolean(item.isEpic);

  const handleConfirmDelete = async () => {
    setDeleting(true);
    try {
      await onDelete(item.id);
    } finally {
      setDeleting(false);
      setConfirmingDelete(false);
    }
  };

  return (
    <div
      data-testid="worklog-row"
      className={`group relative flex items-start justify-between gap-3 px-4 py-2.5 transition-colors duration-120 ${
        isSprint
          ? 'bg-[#F4F8FF] hover:bg-[#ECF3FF]'
          : 'hover:bg-[#FAF9F7]'
      }`}
    >
      {/* Active Sprint left accent bar */}
      {isSprint && (
        <span
          aria-hidden="true"
          className="absolute left-0 top-0 bottom-0 w-[2.5px] bg-[#3B82F6]"
        />
      )}

      {/* Left: Fixed-width Issue key + Razor-aligned Summary & Description */}
      <div className="min-w-0 flex-1 flex items-start gap-2.5">
        <span
          className={`w-[80px] shrink-0 text-center font-mono-num text-[11px] font-medium px-1.5 py-[2px] rounded-[5px] mt-[1px] border ${
            isSprint
              ? 'text-[#3F3F46] bg-white/90 border-black/[0.08]'
              : 'text-[#3F3F46] bg-[#F4F4F1] border-[rgba(24,24,27,0.07)]'
          }`}
        >
          {item.issueKey}
        </span>

        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-1.5 min-w-0">
            <span className="text-[13px] font-medium text-[#18181B] truncate">
              {item.issueSummary}
            </span>
            {isEpic && (
              <span className="shrink-0 h-[18px] inline-flex items-center text-[9.5px] font-semibold tracking-[0.04em] text-[#475569] bg-[#F1F5F9] border border-[#CBD5E1]/70 px-1.5 leading-none rounded-[4px]">
                EPIC
              </span>
            )}
            {isSprint && (
              <span
                title={item.sprintName || '当前 Sprint'}
                className="h-[18px] px-1.5 rounded-[4px] bg-[#E8F0FE]/90 text-[#2563EB] text-[10.5px] font-medium leading-none inline-flex items-center shrink-0 whitespace-nowrap"
              >
                {formatShortSprintName(item.sprintName)}
              </span>
            )}
          </div>
          {item.description ? (
            <p className="mt-0.5 text-[12px] text-[#71717A] truncate">{item.description}</p>
          ) : (
            <p className="mt-0.5 text-[12px] text-[#A1A1AA]">无备注说明</p>
          )}
        </div>
      </div>

      {/* Right: Start Time + Duration + Hover/Inline Actions */}
      <div className="shrink-0 flex items-center gap-3 pt-0.5">
        {confirmingDelete ? (
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              data-testid="worklog-delete-confirm"
              disabled={deleting}
              onClick={handleConfirmDelete}
              className="h-[24px] px-2 rounded-[5px] bg-[#DC2626] hover:bg-[#B91C1C] text-white text-[11.5px] font-medium transition-colors duration-120 disabled:opacity-60"
            >
              {deleting ? '删除中' : '确认删除'}
            </button>
            <button
              type="button"
              disabled={deleting}
              onClick={() => setConfirmingDelete(false)}
              className="h-[24px] px-2 rounded-[5px] bg-white border border-[rgba(24,24,27,0.1)] hover:bg-[#F4F4F1] text-[#52525B] text-[11.5px] font-medium transition-colors duration-120"
            >
              取消
            </button>
          </div>
        ) : (
          <>
            <div className="flex items-center gap-0.5 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity duration-120">
              <button
                type="button"
                data-testid="worklog-edit"
                aria-label="编辑工时"
                title="编辑工时"
                onClick={() => onEdit(item)}
                className="w-[26px] h-[26px] rounded-[6px] flex items-center justify-center text-[#71717A] hover:text-[#18181B] hover:bg-[rgba(24,24,27,0.06)] transition-colors duration-120"
              >
                <Pencil className="w-[13.5px] h-[13.5px]" strokeWidth={1.75} />
              </button>
              <button
                type="button"
                data-testid="worklog-delete"
                aria-label="删除工时"
                title="删除工时"
                onClick={() => setConfirmingDelete(true)}
                className="w-[26px] h-[26px] rounded-[6px] flex items-center justify-center text-[#71717A] hover:text-[#DC2626] hover:bg-[#FEF2F2] transition-colors duration-120"
              >
                <Trash2 className="w-[13.5px] h-[13.5px]" strokeWidth={1.75} />
              </button>
            </div>
            <span className="font-mono-num tabular-nums text-[12px] text-[#9E9EA6] w-[38px] text-right">
              {item.startTime || '—'}
            </span>
          </>
        )}

        <span className="font-mono-num tabular-nums text-[13px] font-semibold text-[#18181B] w-[42px] text-right">
          {formatHours(item.timeSpentSeconds)}
        </span>
      </div>
    </div>
  );
};
