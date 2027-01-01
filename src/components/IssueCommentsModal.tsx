import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  Clock,
  Download,
  File as FileIcon,
  FileText,
  Image as ImageIcon,
  Loader2,
  Maximize2,
  MessageSquare,
  Minimize2,
  Paperclip,
  Pencil,
  Plus,
  RefreshCw,
  SlidersHorizontal,
  Trash2,
  Upload,
  X,
} from 'lucide-react';
import type { JSONContent } from '@tiptap/react';
import type {
  IssueWorklogsSummary,
  JiraAttachment,
  JiraAttachmentUploadResult,
  JiraComment,
  JiraCommentList,
  JiraIssue,
  JiraTransition,
  WorklogItem,
} from '../shared/types';
import { adfToTiptap, docHasMedia, plainTextToTiptap, tiptapToAdf } from '../shared/adf';
import {
  formatDateShort,
  formatHours,
  getIsoWeekday,
  getWeekdayLabel,
  pad2,
} from '../shared/dateUtils';
import { StatusDropdown } from './StatusDropdown';
import {
  RichCommentEditor,
  RichCommentViewer,
  type RichCommentEditorHandle,
  type RichCommentValue,
} from './RichCommentEditor';

interface IssueCommentsModalProps {
  issue: JiraIssue;
  currentAccountId?: string;
  worklogsRefreshKey?: number;
  onClose: () => void;
  onLoadTransitions: (issueKey: string) => Promise<JiraTransition[]>;
  onSelectTransition: (issueKey: string, transition: JiraTransition) => Promise<void> | void;
  onOpenEditFields?: (issue: JiraIssue) => void;
  onLoadComments: (issueKey: string) => Promise<JiraCommentList>;
  onLoadWorklogs?: (issueKey: string) => Promise<IssueWorklogsSummary>;
  onLogWorkForIssue?: (issue: JiraIssue) => void;
  onEditWorklog?: (item: WorklogItem) => void;
  onDeleteWorklog?: (id: number) => Promise<void> | void;
  onLoadAttachments?: (issueKey: string) => Promise<JiraAttachment[]>;
  onUploadAttachment?: (issueKey: string, file: File) => Promise<JiraAttachmentUploadResult>;
  onDeleteAttachment?: (issueKey: string, attachmentId: string) => Promise<void>;
  onUploadImage?: (file: File) => Promise<JiraAttachmentUploadResult>;
  onCreateComment: (issueKey: string, body: string, bodyAdf?: unknown) => Promise<JiraComment>;
  onUpdateComment: (
    issueKey: string,
    commentId: string,
    body: string,
    bodyAdf?: unknown,
  ) => Promise<JiraComment>;
  onDeleteComment: (issueKey: string, commentId: string) => Promise<void>;
  onToast: (message: string, tone?: 'ok' | 'error') => void;
}

function formatWorklogDate(dateStr: string): string {
  try {
    const short = formatDateShort(dateStr);
    const wd = getWeekdayLabel(getIsoWeekday(dateStr));
    const [m, d] = short.split('/');
    return `${pad2(Number(m))}/${pad2(Number(d))} ${wd}`;
  } catch {
    return dateStr;
  }
}

function formatFileSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function isImageMime(mimeType: string, filename: string): boolean {
  if (mimeType && mimeType.toLowerCase().startsWith('image/')) return true;
  return /\.(png|jpe?g|gif|webp|bmp|svg)$/i.test(filename);
}

function isTextDocMime(mimeType: string, filename: string): boolean {
  const m = (mimeType || '').toLowerCase();
  if (m.includes('pdf') || m.includes('word') || m.startsWith('text/') || m.includes('json') || m.includes('xml')) {
    return true;
  }
  return /\.(pdf|docx?|txt|md|log|csv|json|xml|ya?ml)$/i.test(filename);
}

function buildDownloadURL(att: JiraAttachment): string {
  const sep = att.contentUrl.includes('?') ? '&' : '?';
  return `${att.contentUrl}${sep}download=1&filename=${encodeURIComponent(att.filename)}`;
}

function formatCommentTimestamp(iso: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso.slice(0, 16).replace('T', ' ');
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

function wasCommentEdited(created: string, updated: string): boolean {
  if (!created || !updated || created === updated) return false;
  const c = new Date(created).getTime();
  const u = new Date(updated).getTime();
  if (Number.isNaN(c) || Number.isNaN(u)) return created !== updated;
  return u > c;
}

function getInitial(name: string): string {
  const trimmed = name.trim();
  if (!trimmed) return '?';
  return trimmed.slice(0, 1).toUpperCase();
}

const EMPTY_DOC: JSONContent = { type: 'doc', content: [{ type: 'paragraph' }] };

export const IssueCommentsModal: React.FC<IssueCommentsModalProps> = ({
  issue,
  currentAccountId,
  worklogsRefreshKey,
  onClose,
  onLoadTransitions,
  onSelectTransition,
  onOpenEditFields,
  onLoadComments,
  onLoadWorklogs,
  onLogWorkForIssue,
  onEditWorklog,
  onDeleteWorklog,
  onLoadAttachments,
  onUploadAttachment,
  onDeleteAttachment,
  onUploadImage,
  onCreateComment,
  onUpdateComment,
  onDeleteComment,
  onToast,
}) => {
  const isMac = useMemo(() => {
    if (typeof navigator === 'undefined') return false;
    return /mac|iphone|ipad|ipod/i.test(navigator.platform || navigator.userAgent);
  }, []);
  const submitShortcutLabel = isMac ? '⌘↵' : 'Ctrl+↵';

  const [activeTab, setActiveTab] = useState<'comments' | 'worklogs' | 'attachments'>('comments');

  const [comments, setComments] = useState<JiraComment[]>([]);
  const [total, setTotal] = useState(0);
  const [resolvedAccountId, setResolvedAccountId] = useState(currentAccountId ?? '');
  const [mediaUrlMap, setMediaUrlMap] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);

  // Worklogs state
  const [worklogSummary, setWorklogSummary] = useState<IssueWorklogsSummary | null>(null);
  const [worklogsLoading, setWorklogsLoading] = useState(false);
  const [worklogsError, setWorklogsError] = useState<string | null>(null);
  const [confirmDeleteWorklogId, setConfirmDeleteWorklogId] = useState<number | null>(null);
  const [deletingWorklogId, setDeletingWorklogId] = useState<number | null>(null);
  const hasLoadedWorklogsOnceRef = useRef(false);

  // Attachments state
  const [attachments, setAttachments] = useState<JiraAttachment[]>([]);
  const [attachmentsLoading, setAttachmentsLoading] = useState(false);
  const [attachmentsError, setAttachmentsError] = useState<string | null>(null);
  const [uploadingFiles, setUploadingFiles] = useState(false);
  const [dragActive, setDragActive] = useState(false);
  const [confirmDeleteAttId, setConfirmDeleteAttId] = useState<string | null>(null);
  const [deletingAttId, setDeletingAttId] = useState<string | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  // Lightbox state
  const [lightboxImage, setLightboxImage] = useState<{ src: string; alt: string } | null>(null);

  // Composer state
  const [composerValue, setComposerValue] = useState<RichCommentValue>({
    plainText: '',
    json: EMPTY_DOC,
    isEmpty: true,
  });
  const [composerExpanded, setComposerExpanded] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  // Inline edit state
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editInitialDoc, setEditInitialDoc] = useState<JSONContent>(EMPTY_DOC);
  const [editValue, setEditValue] = useState<RichCommentValue>({
    plainText: '',
    json: EMPTY_DOC,
    isEmpty: true,
  });
  const [savingEdit, setSavingEdit] = useState(false);

  // Inline delete confirm state
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [deletingId, setDeletingId] = useState<string | null>(null);

  const composerEditorRef = useRef<RichCommentEditorHandle>(null);
  const editEditorRef = useRef<RichCommentEditorHandle>(null);
  const commentRefs = useRef<Map<string, HTMLElement>>(new Map());

  // Scroll editing comment article into view so editor + save/cancel stay visible
  useEffect(() => {
    if (!editingId) return;
    const raf = window.requestAnimationFrame(() => {
      const el = commentRefs.current.get(editingId);
      el?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
    });
    return () => window.cancelAnimationFrame(raf);
  }, [editingId]);

  const fetchComments = useCallback(
    async (silent = false) => {
      if (silent) {
        setRefreshing(true);
      } else {
        setLoading(true);
      }
      setLoadError(null);
      try {
        const res = await onLoadComments(issue.key);
        setComments(res.comments);
        setTotal(res.total);
        if (res.currentAccountId) setResolvedAccountId(res.currentAccountId);
        if (res.mediaUrlMap) {
          setMediaUrlMap((prev) => ({ ...prev, ...res.mediaUrlMap }));
        }
      } catch (err) {
        setLoadError(err instanceof Error ? err.message : '加载评论列表失败');
      } finally {
        setLoading(false);
        setRefreshing(false);
      }
    },
    [issue.key, onLoadComments],
  );

  const fetchAttachments = useCallback(
    async (silent = false) => {
      if (!onLoadAttachments) return;
      if (!silent) setAttachmentsLoading(true);
      setAttachmentsError(null);
      try {
        const list = await onLoadAttachments(issue.key);
        setAttachments(list);
      } catch (err) {
        setAttachmentsError(err instanceof Error ? err.message : '加载附件列表失败');
      } finally {
        setAttachmentsLoading(false);
      }
    },
    [issue.key, onLoadAttachments],
  );

  const fetchWorklogs = useCallback(
    async (silent = false) => {
      if (!onLoadWorklogs) return;
      if (!silent) setWorklogsLoading(true);
      setWorklogsError(null);
      try {
        const res = await onLoadWorklogs(issue.key);
        setWorklogSummary(res);
      } catch (err) {
        setWorklogsError(err instanceof Error ? err.message : '加载工时记录失败');
      } finally {
        hasLoadedWorklogsOnceRef.current = true;
        setWorklogsLoading(false);
      }
    },
    [issue.key, onLoadWorklogs],
  );

  useEffect(() => {
    void fetchComments(false);
    void fetchAttachments(false);
  }, [fetchAttachments, fetchComments]);

  useEffect(() => {
    void fetchWorklogs(hasLoadedWorklogsOnceRef.current);
  }, [fetchWorklogs, worklogsRefreshKey]);

  const handleRefreshAll = useCallback(async () => {
    await Promise.allSettled([fetchComments(true), fetchWorklogs(true), fetchAttachments(true)]);
  }, [fetchAttachments, fetchComments, fetchWorklogs]);

  const handleDeleteWorklogItem = useCallback(
    async (id: number) => {
      if (!onDeleteWorklog || deletingWorklogId !== null) return;
      setDeletingWorklogId(id);
      setActionError(null);
      try {
        await onDeleteWorklog(id);
        setConfirmDeleteWorklogId(null);
        await fetchWorklogs(true);
      } catch (err) {
        setActionError(err instanceof Error ? err.message : '删除工时失败');
      } finally {
        setDeletingWorklogId(null);
      }
    },
    [deletingWorklogId, fetchWorklogs, onDeleteWorklog],
  );

  const sortedWorklogs = useMemo(() => {
    const items = worklogSummary?.items ?? [];
    return [...items].sort((a, b) => {
      if (a.startDate !== b.startDate) return b.startDate.localeCompare(a.startDate);
      if ((a.startTime || '') !== (b.startTime || '')) {
        return (b.startTime || '').localeCompare(a.startTime || '');
      }
      return b.id - a.id;
    });
  }, [worklogSummary]);

  const handleImageUploaded = useCallback(
    (result: JiraAttachmentUploadResult) => {
      if (result.mediaId && result.previewUrl) {
        setMediaUrlMap((prev) => ({ ...prev, [result.mediaId]: result.previewUrl }));
      }
      void fetchAttachments(true);
    },
    [fetchAttachments],
  );

  const handleUploadFiles = useCallback(
    async (files: FileList | File[]) => {
      if (!onUploadAttachment || uploadingFiles) return;
      const list = Array.from(files);
      if (list.length === 0) return;

      setUploadingFiles(true);
      setActionError(null);
      let okCount = 0;
      let lastErr: string | null = null;
      try {
        for (const file of list) {
          if (file.size > 50 * 1024 * 1024) {
            lastErr = `${file.name} 超过 50MB 上限`;
            continue;
          }
          try {
            await onUploadAttachment(issue.key, file);
            okCount++;
          } catch (err) {
            lastErr = err instanceof Error ? err.message : `上传 ${file.name} 失败`;
          }
        }
        if (okCount > 0) {
          await fetchAttachments(true);
          onToast(okCount === 1 ? '已上传附件' : `已上传 ${okCount} 个附件`);
        }
        if (lastErr) {
          setActionError(lastErr);
        }
      } finally {
        setUploadingFiles(false);
        if (fileInputRef.current) {
          fileInputRef.current.value = '';
        }
      }
    },
    [fetchAttachments, issue.key, onToast, onUploadAttachment, uploadingFiles],
  );

  const handleDeleteAttachment = useCallback(
    async (attId: string) => {
      if (!onDeleteAttachment || deletingAttId) return;
      setDeletingAttId(attId);
      setActionError(null);
      try {
        await onDeleteAttachment(issue.key, attId);
        setAttachments((prev) => prev.filter((a) => a.id !== attId));
        setConfirmDeleteAttId(null);
        onToast('已删除附件');
      } catch (err) {
        setActionError(err instanceof Error ? err.message : '删除附件失败');
      } finally {
        setDeletingAttId(null);
      }
    },
    [deletingAttId, issue.key, onDeleteAttachment, onToast],
  );

  // Escape key priority: StatusDropdown (capture) -> Lightbox -> Inline edit -> Delete confirm -> Expanded composer -> Modal close
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      if (lightboxImage) {
        e.preventDefault();
        e.stopPropagation();
        setLightboxImage(null);
        return;
      }
      if (editingId) {
        if (!savingEdit) {
          e.preventDefault();
          setEditingId(null);
          setEditValue({ plainText: '', json: EMPTY_DOC, isEmpty: true });
          setActionError(null);
        }
        return;
      }
      if (confirmDeleteId && !deletingId) {
        e.preventDefault();
        setConfirmDeleteId(null);
        return;
      }
      if (confirmDeleteAttId && !deletingAttId) {
        e.preventDefault();
        setConfirmDeleteAttId(null);
        return;
      }
      if (confirmDeleteWorklogId !== null && deletingWorklogId === null) {
        e.preventDefault();
        setConfirmDeleteWorklogId(null);
        return;
      }
      if (composerExpanded && activeTab === 'comments') {
        e.preventDefault();
        setComposerExpanded(false);
        return;
      }
      if (
        !submitting &&
        !savingEdit &&
        !deletingId &&
        !uploadingFiles &&
        !deletingAttId &&
        deletingWorklogId === null
      ) {
        onClose();
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [
    activeTab,
    composerExpanded,
    confirmDeleteAttId,
    confirmDeleteId,
    confirmDeleteWorklogId,
    deletingAttId,
    deletingId,
    deletingWorklogId,
    editingId,
    lightboxImage,
    onClose,
    savingEdit,
    submitting,
    uploadingFiles,
  ]);

  const handleCreate = async () => {
    const current = composerEditorRef.current?.getValue() ?? composerValue;
    if (current.isEmpty || submitting) return;
    const bodyText = current.plainText.trim() || (docHasMedia(current.json) ? '[图片]' : '');
    if (!bodyText) return;

    setSubmitting(true);
    setActionError(null);
    try {
      const adf = tiptapToAdf(current.json);
      const created = await onCreateComment(issue.key, bodyText, adf);
      setComments((prev) => [created, ...prev]);
      setTotal((prev) => prev + 1);
      composerEditorRef.current?.clear();
      setComposerValue({ plainText: '', json: EMPTY_DOC, isEmpty: true });
      setComposerExpanded(false);
      onToast('已发表 Jira 评论');
    } catch (err) {
      setActionError(err instanceof Error ? err.message : '发表评论失败');
    } finally {
      setSubmitting(false);
    }
  };

  const handleStartEdit = (comment: JiraComment) => {
    setConfirmDeleteId(null);
    setActionError(null);
    const doc =
      comment.bodyAdf && typeof comment.bodyAdf === 'object'
        ? adfToTiptap(comment.bodyAdf, mediaUrlMap)
        : plainTextToTiptap(comment.body);
    setEditInitialDoc(doc);
    setEditValue({
      plainText: comment.body,
      json: doc,
      isEmpty: comment.body.trim().length === 0 && !docHasMedia(doc),
    });
    setEditingId(comment.id);
  };

  const handleSaveEdit = async (commentId: string) => {
    const current = editEditorRef.current?.getValue() ?? editValue;
    if (current.isEmpty || savingEdit) return;
    const bodyText = current.plainText.trim() || (docHasMedia(current.json) ? '[图片]' : '');
    if (!bodyText) return;

    setSavingEdit(true);
    setActionError(null);
    try {
      const adf = tiptapToAdf(current.json);
      const updated = await onUpdateComment(issue.key, commentId, bodyText, adf);
      setComments((prev) => prev.map((c) => (c.id === commentId ? updated : c)));
      setEditingId(null);
      setEditValue({ plainText: '', json: EMPTY_DOC, isEmpty: true });
      onToast('已更新评论');
    } catch (err) {
      setActionError(err instanceof Error ? err.message : '更新评论失败');
    } finally {
      setSavingEdit(false);
    }
  };

  const handleDelete = async (commentId: string) => {
    if (deletingId) return;
    setDeletingId(commentId);
    setActionError(null);
    try {
      await onDeleteComment(issue.key, commentId);
      setComments((prev) => prev.filter((c) => c.id !== commentId));
      setTotal((prev) => Math.max(0, prev - 1));
      setConfirmDeleteId(null);
      onToast('已删除评论');
    } catch (err) {
      setActionError(err instanceof Error ? err.message : '删除评论失败');
    } finally {
      setDeletingId(null);
    }
  };

  const isBusy =
    submitting ||
    savingEdit ||
    Boolean(deletingId) ||
    uploadingFiles ||
    Boolean(deletingAttId) ||
    deletingWorklogId !== null;
  const effectiveAccountId = resolvedAccountId || currentAccountId || '';
  const showTabList = Boolean(onLoadWorklogs || onLoadAttachments);

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="comments-modal-title"
      data-testid="comments-modal"
      className="fixed inset-0 z-50 flex items-center justify-center bg-zinc-950/22 p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget && !isBusy && !lightboxImage) onClose();
      }}
    >
      <div className="w-full max-w-[710px] h-[min(88vh,660px)] flex flex-col surface-popover rounded-[14px] overflow-hidden">
        {/* Header */}
        <header className="shrink-0 px-5 pt-3.5 pb-3 border-b border-[rgba(24,24,27,0.06)] bg-white">
          <div className="flex items-center justify-between gap-3">
            <div className="flex items-center gap-2.5 min-w-0">
              <span className="shrink-0 font-mono-num text-[11px] font-medium text-[#3F3F46] bg-[#F4F4F1] border border-[rgba(24,24,27,0.08)] px-1.5 py-[2px] rounded-[5px]">
                {issue.key}
              </span>
              <StatusDropdown
                issueKey={issue.key}
                status={issue.status}
                statusCategory={issue.statusCategory}
                size="header"
                testId="comments-modal-status"
                onLoadTransitions={onLoadTransitions}
                onSelectTransition={onSelectTransition}
              />
              {onOpenEditFields && (
                <button
                  type="button"
                  data-testid="comments-modal-edit-fields"
                  title="编辑任务字段"
                  onClick={() => onOpenEditFields(issue)}
                  className="h-[24px] px-2 rounded-[6px] border border-[rgba(24,24,27,0.09)] bg-[#F8F8F6] hover:bg-[#F1F1ED] text-[#52525B] hover:text-[#18181B] inline-flex items-center gap-1 text-[11.5px] font-medium transition-colors duration-120 shrink-0"
                >
                  <SlidersHorizontal className="w-[11px] h-[11px]" strokeWidth={1.8} />
                  <span>字段</span>
                </button>
              )}
              {showTabList && (
                <div
                  role="tablist"
                  aria-label="切换评论、工时与附件"
                  className="inline-flex items-center h-[24px] p-[2px] rounded-[6px] bg-[#F4F4F1] border border-[rgba(24,24,27,0.06)] shrink-0"
                >
                  <button
                    type="button"
                    role="tab"
                    data-testid="issue-modal-tab-comments"
                    aria-selected={activeTab === 'comments'}
                    onClick={() => setActiveTab('comments')}
                    className={`h-full px-2 rounded-[4px] inline-flex items-center gap-1 text-[11.5px] font-medium transition-colors duration-120 ${
                      activeTab === 'comments'
                        ? 'bg-white text-[#18181B] shadow-[0_1px_1px_rgba(0,0,0,0.06)]'
                        : 'text-[#71717A] hover:text-[#18181B]'
                    }`}
                  >
                    <MessageSquare className="w-[11px] h-[11px]" strokeWidth={1.75} />
                    <span>评论</span>
                    <span className="font-mono-num tabular-nums text-[10.5px] text-[#71717A]">
                      {total}
                    </span>
                  </button>
                  {onLoadWorklogs && (
                    <button
                      type="button"
                      role="tab"
                      data-testid="issue-modal-tab-worklogs"
                      aria-selected={activeTab === 'worklogs'}
                      onClick={() => setActiveTab('worklogs')}
                      className={`h-full px-2 rounded-[4px] inline-flex items-center gap-1 text-[11.5px] font-medium transition-colors duration-120 ${
                        activeTab === 'worklogs'
                          ? 'bg-white text-[#18181B] shadow-[0_1px_1px_rgba(0,0,0,0.06)]'
                          : 'text-[#71717A] hover:text-[#18181B]'
                      }`}
                    >
                      <Clock className="w-[11px] h-[11px]" strokeWidth={1.75} />
                      <span>工时</span>
                      <span className="font-mono-num tabular-nums text-[10.5px] text-[#71717A]">
                        {worklogSummary?.myCount ?? 0}
                      </span>
                    </button>
                  )}
                  {onLoadAttachments && (
                    <button
                      type="button"
                      role="tab"
                      data-testid="issue-modal-tab-attachments"
                      aria-selected={activeTab === 'attachments'}
                      onClick={() => setActiveTab('attachments')}
                      className={`h-full px-2 rounded-[4px] inline-flex items-center gap-1 text-[11.5px] font-medium transition-colors duration-120 ${
                        activeTab === 'attachments'
                          ? 'bg-white text-[#18181B] shadow-[0_1px_1px_rgba(0,0,0,0.06)]'
                          : 'text-[#71717A] hover:text-[#18181B]'
                      }`}
                    >
                      <Paperclip className="w-[11px] h-[11px]" strokeWidth={1.75} />
                      <span>附件</span>
                      <span className="font-mono-num tabular-nums text-[10.5px] text-[#71717A]">
                        {attachments.length}
                      </span>
                    </button>
                  )}
                </div>
              )}
              {!showTabList && (
                <span className="text-[11.5px] text-[#A1A1AA] font-mono-num tabular-nums whitespace-nowrap hidden sm:inline-flex items-center gap-1">
                  <MessageSquare className="w-[12px] h-[12px]" strokeWidth={1.75} />
                  {total}
                </span>
              )}
            </div>

            <div className="flex items-center gap-1 shrink-0">
              <button
                type="button"
                aria-label="刷新"
                title="刷新"
                disabled={refreshing || loading || attachmentsLoading || worklogsLoading}
                onClick={() => void handleRefreshAll()}
                className="w-[26px] h-[26px] rounded-[6px] flex items-center justify-center text-[#71717A] hover:text-[#18181B] hover:bg-[#F4F4F1] transition-colors duration-120 disabled:opacity-50"
              >
                <RefreshCw
                  className={`w-[13.5px] h-[13.5px] ${refreshing ? 'animate-spin' : ''}`}
                  strokeWidth={1.75}
                />
              </button>
              <button
                type="button"
                aria-label="关闭评论窗口"
                title="关闭"
                disabled={isBusy}
                onClick={onClose}
                className="w-[26px] h-[26px] rounded-[6px] flex items-center justify-center text-[#71717A] hover:text-[#18181B] hover:bg-[#F4F4F1] transition-colors duration-120 disabled:opacity-50"
              >
                <X className="w-[15px] h-[15px]" strokeWidth={1.75} />
              </button>
            </div>
          </div>

          <h2
            id="comments-modal-title"
            className="mt-2 text-[14px] font-semibold tracking-[-0.015em] text-[#18181B] leading-snug select-text"
          >
            {issue.summary}
          </h2>
        </header>

        {/* Action Error Banner */}
        {actionError && (
          <div className="shrink-0 mx-5 mt-3 px-3 py-2 rounded-[8px] bg-[#FEF2F2] border border-[#FECACA] text-[#B91C1C] text-[12px] flex items-center justify-between gap-2">
            <span className="flex items-center gap-1.5 min-w-0">
              <AlertCircle className="w-[13.5px] h-[13.5px] shrink-0" strokeWidth={1.75} />
              <span className="truncate">{actionError}</span>
            </span>
            <button
              type="button"
              onClick={() => setActionError(null)}
              className="text-[#B91C1C] hover:text-[#7F1D1D] shrink-0"
              aria-label="关闭提示"
            >
              <X className="w-[13px] h-[13px]" />
            </button>
          </div>
        )}

        {/* Body */}
        {activeTab === 'worklogs' ? (
          <div className="flex-1 min-h-0 flex flex-col bg-[#FAFAF8]">
            {/* Top Summary Card */}
            {worklogSummary && (() => {
              const estimate =
                worklogSummary.originalEstimateSeconds || issue.originalEstimateSeconds || 0;
              const ratio = estimate > 0 ? worklogSummary.myTotalSeconds / estimate : 0;
              const isOver = estimate > 0 && worklogSummary.myTotalSeconds > estimate;
              const isHeavyOver = estimate > 0 && ratio > 1.2;
              const barColor = !isOver
                ? 'bg-[#1B9962]'
                : isHeavyOver
                  ? 'bg-[#DC2626]'
                  : 'bg-[#D97706]';
              const overBadgeCls = isHeavyOver
                ? 'bg-[#FEF2F2] text-[#DC2626]'
                : 'bg-[#FEF3C7] text-[#B45309]';
              return (
                <div className="shrink-0 mx-5 mt-4 mb-3 px-4 py-3 rounded-[10px] bg-white border border-[rgba(24,24,27,0.07)] flex items-center justify-between gap-3">
                  <div className="flex items-center gap-2.5 flex-wrap min-w-0">
                    <span className="font-mono-num text-[16px] leading-none font-semibold text-[#18181B] tabular-nums shrink-0">
                      {formatHours(worklogSummary.myTotalSeconds)}
                    </span>
                    {estimate > 0 && (
                      <>
                        <span className="text-[#D4D4D8] text-[12px] leading-none">/</span>
                        <span className="font-mono-num text-[12px] leading-none text-[#71717A] tabular-nums">
                          预期 {formatHours(estimate)}
                        </span>
                        <span
                          aria-hidden="true"
                          className="w-[84px] h-[4px] rounded-full bg-[#ECEBE6] overflow-hidden shrink-0"
                        >
                          <span
                            className={`block h-full rounded-full ${barColor}`}
                            style={{ width: `${Math.min(100, Math.round(ratio * 100))}%` }}
                          />
                        </span>
                        {isOver && (
                          <span
                            className={`font-mono-num tabular-nums px-1.5 py-[1px] rounded-[4px] text-[10.5px] leading-none font-medium ${overBadgeCls}`}
                          >
                            + {formatHours(worklogSummary.myTotalSeconds - estimate)}
                          </span>
                        )}
                      </>
                    )}
                    {worklogSummary.allTotalSeconds > worklogSummary.myTotalSeconds && (
                      <span className="font-mono-num tabular-nums text-[11.5px] leading-none text-[#A1A1AA]">
                        全员 {formatHours(worklogSummary.allTotalSeconds)}
                      </span>
                    )}
                  </div>
                  {onLogWorkForIssue && (
                    <button
                      type="button"
                      data-testid="issue-worklogs-add"
                      onClick={() => onLogWorkForIssue(issue)}
                      className="h-[28px] px-2.5 rounded-[7px] bg-[#18181B] hover:bg-[#27272A] text-white text-[12px] font-medium inline-flex items-center gap-1 shrink-0 transition-colors duration-120"
                    >
                      <Plus className="w-[13px] h-[13px]" strokeWidth={2} />
                      <span>记一笔</span>
                    </button>
                  )}
                </div>
              );
            })()}

            <div className="flex-1 min-h-0 desktop-scroll">
              {worklogsLoading ? (
                <div className="mx-5 mt-4 rounded-[10px] bg-white border border-[rgba(24,24,27,0.07)] divide-y divide-[rgba(24,24,27,0.06)]">
                  {[0, 1, 2].map((idx) => (
                    <div key={idx} className="px-4 py-3 flex items-center gap-3">
                      <div className="w-[72px] h-3.5 rounded bg-[#F0F0EC] animate-pulse" />
                      <div className="flex-1 h-3.5 rounded bg-[#F0F0EC] animate-pulse" />
                      <div className="w-10 h-3.5 rounded bg-[#F0F0EC] animate-pulse" />
                    </div>
                  ))}
                </div>
              ) : worklogsError ? (
                <div className="py-12 px-6 flex flex-col items-center justify-center text-center">
                  <AlertCircle className="w-[20px] h-[20px] text-[#DC2626] mb-2" strokeWidth={1.75} />
                  <p className="text-[12.5px] text-[#B91C1C] mb-3">{worklogsError}</p>
                  <button
                    type="button"
                    onClick={() => void fetchWorklogs(false)}
                    className="surface-control h-[29px] px-3 rounded-[7px] hover:bg-[#F4F4F1] text-[12px] font-medium text-[#18181B]"
                  >
                    重试
                  </button>
                </div>
              ) : sortedWorklogs.length === 0 ? (
                <div
                  data-testid="worklogs-empty-state"
                  className="h-full min-h-[180px] py-10 px-6 flex flex-col items-center justify-center text-center"
                >
                  <div className="w-[36px] h-[36px] rounded-[10px] bg-[#F4F4F1] border border-[rgba(24,24,27,0.07)] flex items-center justify-center mb-2.5">
                    <Clock className="w-[16px] h-[16px] text-[#A1A1AA]" strokeWidth={1.75} />
                  </div>
                  <p className="text-[13px] font-medium text-[#52525B]">暂无记录</p>
                </div>
              ) : (
                <div className="divide-y divide-[rgba(24,24,27,0.06)] border-y border-[rgba(24,24,27,0.06)]">
                  {sortedWorklogs.map((wl) => {
                    const isConfirming = confirmDeleteWorklogId === wl.id;
                    const isDeleting = deletingWorklogId === wl.id;
                    return (
                      <div
                        key={wl.id}
                        data-testid="issue-worklog-row"
                        className="group px-5 py-2.5 bg-white hover:bg-[#FDFDFC] flex items-center gap-2.5 transition-colors duration-100"
                      >
                        <span className="font-mono-num tabular-nums text-[12px] text-[#52525B] w-[76px] shrink-0">
                          {formatWorklogDate(wl.startDate)}
                        </span>
                        <span className="font-mono-num tabular-nums text-[11.5px] text-[#A1A1AA] w-[38px] shrink-0">
                          {wl.startTime || '—'}
                        </span>
                        <span
                          className={`flex-1 min-w-0 truncate text-[12.5px] ${
                            wl.description ? 'text-[#18181B]' : 'text-[#A1A1AA]'
                          }`}
                          title={wl.description || undefined}
                        >
                          {wl.description || '-'}
                        </span>

                        {isConfirming ? (
                          <div className="shrink-0 flex items-center gap-1.5">
                            <button
                              type="button"
                              data-testid="issue-worklog-delete-confirm"
                              disabled={isDeleting}
                              onClick={() => void handleDeleteWorklogItem(wl.id)}
                              className="h-[22px] px-2 rounded-[5px] bg-[#DC2626] hover:bg-[#B91C1C] text-white text-[11px] font-medium transition-colors duration-120 disabled:opacity-60"
                            >
                              {isDeleting ? '删除中' : '确认删除'}
                            </button>
                            <button
                              type="button"
                              disabled={isDeleting}
                              onClick={() => setConfirmDeleteWorklogId(null)}
                              className="h-[22px] px-2 rounded-[5px] bg-white border border-[rgba(24,24,27,0.1)] hover:bg-[#F4F4F1] text-[#52525B] text-[11px] font-medium transition-colors duration-120"
                            >
                              取消
                            </button>
                          </div>
                        ) : (
                          (onEditWorklog || onDeleteWorklog) && (
                            <div className="shrink-0 flex items-center gap-0.5 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity duration-120">
                              {onEditWorklog && (
                                <button
                                  type="button"
                                  data-testid="issue-worklog-edit"
                                  aria-label="编辑工时"
                                  title="编辑工时"
                                  onClick={() => onEditWorklog(wl)}
                                  className="w-[24px] h-[24px] rounded-[5px] flex items-center justify-center text-[#71717A] hover:text-[#18181B] hover:bg-[rgba(24,24,27,0.06)] transition-colors duration-120"
                                >
                                  <Pencil className="w-[12.5px] h-[12.5px]" strokeWidth={1.75} />
                                </button>
                              )}
                              {onDeleteWorklog && (
                                <button
                                  type="button"
                                  data-testid="issue-worklog-delete"
                                  aria-label="删除工时"
                                  title="删除工时"
                                  onClick={() => setConfirmDeleteWorklogId(wl.id)}
                                  className="w-[24px] h-[24px] rounded-[5px] flex items-center justify-center text-[#71717A] hover:text-[#DC2626] hover:bg-[#FEF2F2] transition-colors duration-120"
                                >
                                  <Trash2 className="w-[12.5px] h-[12.5px]" strokeWidth={1.75} />
                                </button>
                              )}
                            </div>
                          )
                        )}

                        <span className="font-mono-num tabular-nums text-[12.5px] font-semibold text-[#18181B] w-[44px] text-right shrink-0">
                          {formatHours(wl.timeSpentSeconds)}
                        </span>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </div>
        ) : activeTab === 'attachments' ? (
          <div className="flex-1 min-h-0 flex flex-col bg-[#FAFAF8]">
            {onUploadAttachment && (
              <div className="shrink-0 px-5 pt-4 pb-3">
                <input
                  ref={fileInputRef}
                  type="file"
                  multiple
                  data-testid="attachment-file-input"
                  className="hidden"
                  onChange={(e) => {
                    if (e.target.files && e.target.files.length > 0) {
                      void handleUploadFiles(e.target.files);
                    }
                  }}
                />
                <div
                  data-testid="attachment-dropzone"
                  onDragOver={(e) => {
                    e.preventDefault();
                    if (!uploadingFiles) setDragActive(true);
                  }}
                  onDragLeave={(e) => {
                    if (!e.currentTarget.contains(e.relatedTarget as Node)) {
                      setDragActive(false);
                    }
                  }}
                  onDrop={(e) => {
                    e.preventDefault();
                    setDragActive(false);
                    if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
                      void handleUploadFiles(e.dataTransfer.files);
                    }
                  }}
                  className={`rounded-[10px] border border-dashed px-4 py-3 flex items-center justify-between gap-3 transition-colors duration-120 ${
                    dragActive
                      ? 'border-[#18181B] bg-[#F1F1ED]'
                      : 'border-[rgba(24,24,27,0.16)] bg-white'
                  }`}
                >
                  <div className="flex items-center gap-2.5 min-w-0">
                    <div className="w-[30px] h-[30px] rounded-[7px] bg-[#F4F4F1] border border-[rgba(24,24,27,0.06)] flex items-center justify-center shrink-0">
                      {uploadingFiles ? (
                        <Loader2 className="w-[14px] h-[14px] animate-spin text-[#52525B]" />
                      ) : (
                        <Upload className="w-[14px] h-[14px] text-[#52525B]" strokeWidth={1.75} />
                      )}
                    </div>
                    <div className="min-w-0">
                      <p className="text-[12.5px] font-medium text-[#18181B] truncate">
                        {uploadingFiles ? '正在上传…' : '拖入文件上传'}
                      </p>
                      <p className="text-[11px] text-[#A1A1AA]">最大 50MB</p>
                    </div>
                  </div>
                  <button
                    type="button"
                    data-testid="attachment-upload-button"
                    disabled={uploadingFiles}
                    onClick={() => fileInputRef.current?.click()}
                    className="h-[28px] px-3 rounded-[7px] bg-[#18181B] hover:bg-[#27272A] text-white text-[12px] font-medium shrink-0 transition-colors duration-120 disabled:opacity-50"
                  >
                    选择文件
                  </button>
                </div>
              </div>
            )}

            <div className="flex-1 min-h-0 desktop-scroll">
              {attachmentsLoading ? (
                <div className="divide-y divide-[rgba(24,24,27,0.06)] border-t border-[rgba(24,24,27,0.06)]">
                  {[0, 1].map((idx) => (
                    <div key={idx} className="px-5 py-3.5 bg-white flex items-center gap-3">
                      <div className="w-[32px] h-[32px] rounded-[7px] bg-[#F0F0EC] animate-pulse" />
                      <div className="flex-1 flex flex-col gap-1.5">
                        <div className="w-48 h-3.5 rounded bg-[#F0F0EC] animate-pulse" />
                        <div className="w-32 h-3 rounded bg-[#F0F0EC] animate-pulse" />
                      </div>
                    </div>
                  ))}
                </div>
              ) : attachmentsError ? (
                <div className="py-12 px-6 flex flex-col items-center justify-center text-center">
                  <AlertCircle className="w-[20px] h-[20px] text-[#DC2626] mb-2" strokeWidth={1.75} />
                  <p className="text-[12.5px] text-[#B91C1C] mb-3">{attachmentsError}</p>
                  <button
                    type="button"
                    onClick={() => void fetchAttachments(false)}
                    className="surface-control h-[29px] px-3 rounded-[7px] hover:bg-[#F4F4F1] text-[12px] font-medium text-[#18181B]"
                  >
                    重试
                  </button>
                </div>
              ) : attachments.length === 0 ? (
                <div
                  data-testid="attachments-empty-state"
                  className="h-full min-h-[180px] py-10 px-6 flex flex-col items-center justify-center text-center"
                >
                  <div className="w-[36px] h-[36px] rounded-[10px] bg-[#F4F4F1] border border-[rgba(24,24,27,0.07)] flex items-center justify-center mb-2.5">
                    <Paperclip className="w-[16px] h-[16px] text-[#A1A1AA]" strokeWidth={1.75} />
                  </div>
                  <p className="text-[13px] font-medium text-[#52525B]">暂无附件</p>
                </div>
              ) : (
                <div className="divide-y divide-[rgba(24,24,27,0.06)] border-y border-[rgba(24,24,27,0.06)]">
                  {attachments.map((att) => {
                    const isImg = isImageMime(att.mimeType, att.filename);
                    const isDoc = !isImg && isTextDocMime(att.mimeType, att.filename);
                    const isConfirming = confirmDeleteAttId === att.id;
                    const isDeleting = deletingAttId === att.id;
                    const dlURL = buildDownloadURL(att);

                    return (
                      <div
                        key={att.id}
                        data-testid="attachment-item"
                        className="group px-5 py-3 bg-white hover:bg-[#FDFDFC] flex items-center justify-between gap-3 transition-colors duration-100"
                      >
                        <div className="flex items-center gap-3 min-w-0 flex-1">
                          <div className="w-[32px] h-[32px] rounded-[7px] bg-[#F4F4F1] border border-[rgba(24,24,27,0.06)] flex items-center justify-center shrink-0">
                            {isImg ? (
                              <ImageIcon className="w-[15px] h-[15px] text-[#52525B]" strokeWidth={1.75} />
                            ) : isDoc ? (
                              <FileText className="w-[15px] h-[15px] text-[#52525B]" strokeWidth={1.75} />
                            ) : (
                              <FileIcon className="w-[15px] h-[15px] text-[#52525B]" strokeWidth={1.75} />
                            )}
                          </div>
                          <div className="min-w-0 flex-1">
                            {isImg ? (
                              <button
                                type="button"
                                onClick={() => setLightboxImage({ src: att.contentUrl, alt: att.filename })}
                                className="text-[12.5px] font-medium text-[#18181B] hover:underline truncate block max-w-full text-left"
                                title={`预览 ${att.filename}`}
                              >
                                {att.filename}
                              </button>
                            ) : (
                              <a
                                href={dlURL}
                                download={att.filename}
                                className="text-[12.5px] font-medium text-[#18181B] hover:underline truncate block max-w-full"
                                title={`下载 ${att.filename}`}
                              >
                                {att.filename}
                              </a>
                            )}
                            <div className="mt-0.5 flex items-center gap-1.5 text-[11px] text-[#A1A1AA] min-w-0">
                              <span className="font-mono-num tabular-nums shrink-0">
                                {formatFileSize(att.size)}
                              </span>
                              {att.authorName && (
                                <>
                                  <span>·</span>
                                  <span className="truncate">{att.authorName}</span>
                                </>
                              )}
                              {att.created && (
                                <>
                                  <span>·</span>
                                  <span className="font-mono-num tabular-nums shrink-0">
                                    {formatCommentTimestamp(att.created)}
                                  </span>
                                </>
                              )}
                            </div>
                          </div>
                        </div>

                        <div className="shrink-0 flex items-center gap-1">
                          {isConfirming ? (
                            <div className="flex items-center gap-1.5">
                              <button
                                type="button"
                                data-testid="attachment-delete-confirm"
                                disabled={isDeleting}
                                onClick={() => void handleDeleteAttachment(att.id)}
                                className="h-[22px] px-2 rounded-[5px] bg-[#DC2626] hover:bg-[#B91C1C] text-white text-[11px] font-medium transition-colors duration-120 disabled:opacity-60"
                              >
                                {isDeleting ? '删除中' : '确认删除'}
                              </button>
                              <button
                                type="button"
                                disabled={isDeleting}
                                onClick={() => setConfirmDeleteAttId(null)}
                                className="h-[22px] px-2 rounded-[5px] bg-white border border-[rgba(24,24,27,0.1)] hover:bg-[#F4F4F1] text-[#52525B] text-[11px] font-medium transition-colors duration-120"
                              >
                                取消
                              </button>
                            </div>
                          ) : (
                            <div className="flex items-center gap-0.5 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity duration-120">
                              <a
                                href={dlURL}
                                download={att.filename}
                                aria-label="下载附件"
                                title="下载附件"
                                className="w-[24px] h-[24px] rounded-[5px] flex items-center justify-center text-[#71717A] hover:text-[#18181B] hover:bg-[rgba(24,24,27,0.06)] transition-colors duration-120"
                              >
                                <Download className="w-[12.5px] h-[12.5px]" strokeWidth={1.75} />
                              </a>
                              {onDeleteAttachment && (
                                <button
                                  type="button"
                                  data-testid="attachment-delete"
                                  aria-label="删除附件"
                                  title="删除附件"
                                  onClick={() => setConfirmDeleteAttId(att.id)}
                                  className="w-[24px] h-[24px] rounded-[5px] flex items-center justify-center text-[#71717A] hover:text-[#DC2626] hover:bg-[#FEF2F2] transition-colors duration-120"
                                >
                                  <Trash2 className="w-[12.5px] h-[12.5px]" strokeWidth={1.75} />
                                </button>
                              )}
                            </div>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </div>
        ) : (
        <div className="flex-1 min-h-0 flex flex-col">
          {!composerExpanded && (
            <div className="flex-1 min-h-0 desktop-scroll bg-[#FAFAF8]">
              {loading ? (
                <div className="divide-y divide-[rgba(24,24,27,0.06)]">
                  {[0, 1, 2].map((idx) => (
                    <div key={idx} className="px-5 py-4 bg-white flex flex-col gap-2.5">
                      <div className="flex items-center gap-2">
                        <div className="w-[22px] h-[22px] rounded-full bg-[#F0F0EC] animate-pulse" />
                        <div className="w-16 h-3.5 rounded bg-[#F0F0EC] animate-pulse" />
                        <div className="w-24 h-3 rounded bg-[#F0F0EC] animate-pulse" />
                      </div>
                      <div className="pl-[30px] flex flex-col gap-1.5">
                        <div className="w-[90%] h-3.5 rounded bg-[#F0F0EC] animate-pulse" />
                        <div className="w-[65%] h-3.5 rounded bg-[#F0F0EC] animate-pulse" />
                      </div>
                    </div>
                  ))}
                </div>
              ) : loadError ? (
                <div className="py-12 px-6 flex flex-col items-center justify-center text-center">
                  <AlertCircle className="w-[20px] h-[20px] text-[#DC2626] mb-2" strokeWidth={1.75} />
                  <p className="text-[12.5px] text-[#B91C1C] mb-3">{loadError}</p>
                  <button
                    type="button"
                    onClick={() => void fetchComments(false)}
                    className="surface-control h-[29px] px-3 rounded-[7px] hover:bg-[#F4F4F1] text-[12px] font-medium text-[#18181B]"
                  >
                    重试
                  </button>
                </div>
              ) : comments.length === 0 ? (
                <div
                  data-testid="comments-empty-state"
                  className="h-full min-h-[160px] py-10 px-6 flex flex-col items-center justify-center text-center"
                >
                  <div className="w-[36px] h-[36px] rounded-[10px] bg-[#F4F4F1] border border-[rgba(24,24,27,0.07)] flex items-center justify-center mb-2.5">
                    <MessageSquare className="w-[16px] h-[16px] text-[#A1A1AA]" strokeWidth={1.75} />
                  </div>
                  <p className="text-[13px] font-medium text-[#52525B]">暂无评论</p>
                </div>
              ) : (
                <div className="divide-y divide-[rgba(24,24,27,0.06)]">
                  {comments.map((comment) => {
                    const isMine =
                      Boolean(effectiveAccountId) &&
                      comment.authorAccountId === effectiveAccountId;
                    const isEditing = editingId === comment.id;
                    const isConfirmingDelete = confirmDeleteId === comment.id;
                    const isDeletingThis = deletingId === comment.id;
                    const edited = wasCommentEdited(comment.created, comment.updated);

                    return (
                      <article
                        key={comment.id}
                        ref={(el) => {
                          if (el) {
                            commentRefs.current.set(comment.id, el);
                          } else {
                            commentRefs.current.delete(comment.id);
                          }
                        }}
                        data-testid="comment-item"
                        className="group px-5 py-4 bg-white hover:bg-[#FDFDFC] transition-colors duration-100"
                      >
                        {/* Meta row */}
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-2 min-w-0">
                            <span className="w-[22px] h-[22px] rounded-full bg-[#F4F4F1] border border-[rgba(24,24,27,0.08)] text-[10.5px] font-medium text-[#52525B] flex items-center justify-center shrink-0">
                              {getInitial(comment.authorName)}
                            </span>
                            <span className="text-[12.5px] font-medium text-[#18181B] truncate">
                              {comment.authorName}
                            </span>
                            {isMine && (
                              <span className="text-[10px] font-medium text-[#52525B] bg-[#F4F4F1] border border-[rgba(24,24,27,0.08)] px-1.5 leading-[16px] rounded-[4px] shrink-0">
                                我
                              </span>
                            )}
                            <span className="font-mono-num tabular-nums text-[11.5px] text-[#A1A1AA] whitespace-nowrap shrink-0">
                              {formatCommentTimestamp(comment.created)}
                            </span>
                            {edited && (
                              <span className="text-[11px] text-[#A1A1AA] whitespace-nowrap shrink-0">
                                · 已编辑
                              </span>
                            )}
                          </div>

                          {/* Row actions: Edit & Inline Delete */}
                          {!isEditing && (
                            <div className="shrink-0 flex items-center gap-1">
                              {isConfirmingDelete ? (
                                <div className="flex items-center gap-1.5">
                                  <button
                                    type="button"
                                    data-testid="comment-delete-confirm"
                                    disabled={isDeletingThis}
                                    onClick={() => void handleDelete(comment.id)}
                                    className="h-[22px] px-2 rounded-[5px] bg-[#DC2626] hover:bg-[#B91C1C] text-white text-[11px] font-medium transition-colors duration-120 disabled:opacity-60"
                                  >
                                    {isDeletingThis ? '删除中' : '确认删除'}
                                  </button>
                                  <button
                                    type="button"
                                    disabled={isDeletingThis}
                                    onClick={() => setConfirmDeleteId(null)}
                                    className="h-[22px] px-2 rounded-[5px] bg-white border border-[rgba(24,24,27,0.1)] hover:bg-[#F4F4F1] text-[#52525B] text-[11px] font-medium transition-colors duration-120"
                                  >
                                    取消
                                  </button>
                                </div>
                              ) : (
                                <div className="flex items-center gap-0.5 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity duration-120">
                                  <button
                                    type="button"
                                    data-testid="comment-edit"
                                    aria-label="编辑评论"
                                    title="编辑评论"
                                    onClick={() => handleStartEdit(comment)}
                                    className="w-[24px] h-[24px] rounded-[5px] flex items-center justify-center text-[#71717A] hover:text-[#18181B] hover:bg-[rgba(24,24,27,0.06)] transition-colors duration-120"
                                  >
                                    <Pencil className="w-[12.5px] h-[12.5px]" strokeWidth={1.75} />
                                  </button>
                                  <button
                                    type="button"
                                    data-testid="comment-delete"
                                    aria-label="删除评论"
                                    title="删除评论"
                                    onClick={() => {
                                      setEditingId(null);
                                      setConfirmDeleteId(comment.id);
                                    }}
                                    className="w-[24px] h-[24px] rounded-[5px] flex items-center justify-center text-[#71717A] hover:text-[#DC2626] hover:bg-[#FEF2F2] transition-colors duration-120"
                                  >
                                    <Trash2 className="w-[12.5px] h-[12.5px]" strokeWidth={1.75} />
                                  </button>
                                </div>
                              )}
                            </div>
                          )}
                        </div>

                        {/* Comment Body or Inline Rich Editor */}
                        {isEditing ? (
                          <div className="mt-2.5 pl-[30px] flex flex-col gap-2">
                            {comment.hasRichContent && !comment.bodyAdf && (
                              <div className="px-2.5 py-1.5 rounded-[6px] border border-[#EAD6B5] bg-[#FCF6EC] text-[#A16207] text-[11.5px]">
                                原评论包含附件，保存后仅保留当前正文
                              </div>
                            )}
                            <RichCommentEditor
                              key={comment.id}
                              ref={editEditorRef}
                              testId="comment-edit-editor"
                              initialContent={editInitialDoc}
                              compact
                              autoFocus
                              editable={!savingEdit}
                              placeholder="编辑评论…"
                              onChange={setEditValue}
                              onSubmitShortcut={() => void handleSaveEdit(comment.id)}
                              onUploadImage={onUploadImage}
                              onImageUploaded={handleImageUploaded}
                            />
                            <div className="flex items-center justify-between gap-2">
                              <span className="text-[11px] text-[#A1A1AA] font-mono-num tabular-nums">
                                {submitShortcutLabel} 保存 · Esc 取消
                              </span>
                              <div className="flex items-center gap-1.5">
                                <button
                                  type="button"
                                  disabled={savingEdit}
                                  onClick={() => {
                                    setEditingId(null);
                                    setEditValue({ plainText: '', json: EMPTY_DOC, isEmpty: true });
                                  }}
                                  className="surface-control h-[28px] px-2.5 rounded-[7px] hover:bg-[#F4F4F1] text-[#52525B] hover:text-[#18181B] text-[12px] font-medium transition-colors duration-120"
                                >
                                  取消
                                </button>
                                <button
                                  type="button"
                                  data-testid="comment-edit-save"
                                  disabled={savingEdit || editValue.isEmpty}
                                  onClick={() => void handleSaveEdit(comment.id)}
                                  className="h-[28px] px-3 rounded-[7px] bg-[#18181B] hover:bg-[#27272A] text-white text-[12px] font-medium inline-flex items-center gap-1.5 transition-colors duration-120 disabled:opacity-50"
                                >
                                  {savingEdit && (
                                    <Loader2 className="w-[12px] h-[12px] animate-spin" />
                                  )}
                                  <span>保存修改</span>
                                </button>
                              </div>
                            </div>
                          </div>
                        ) : (
                          <div className="mt-2 pl-[30px]">
                            <RichCommentViewer
                              bodyAdf={comment.bodyAdf}
                              body={comment.body}
                              mediaUrlMap={mediaUrlMap}
                              onImageClick={(src, alt) => setLightboxImage({ src, alt })}
                            />
                          </div>
                        )}
                      </article>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {/* Dedicated Rich Composer */}
          <div
            className={`border-t border-[rgba(24,24,27,0.06)] bg-[#F7F7F4] px-5 py-3 flex flex-col gap-2 ${
              composerExpanded ? 'flex-1 min-h-0' : 'shrink-0'
            }`}
          >
            <div className="flex items-center justify-between gap-2 shrink-0">
              <span className="text-[12px] font-medium text-[#52525B]">新增评论</span>

              <button
                type="button"
                data-testid="composer-expand-toggle"
                onClick={() => {
                  setComposerExpanded((prev) => !prev);
                  window.setTimeout(() => composerEditorRef.current?.focus(), 20);
                }}
                className="h-[22px] px-2 rounded-[5px] text-[11.5px] text-[#71717A] hover:text-[#18181B] hover:bg-[rgba(24,24,27,0.06)] inline-flex items-center gap-1 transition-colors duration-120"
              >
                {composerExpanded ? (
                  <>
                    <Minimize2 className="w-[11.5px] h-[11.5px]" strokeWidth={1.75} />
                    <span>收起</span>
                  </>
                ) : (
                  <>
                    <Maximize2 className="w-[11.5px] h-[11.5px]" strokeWidth={1.75} />
                    <span>展开编辑</span>
                  </>
                )}
              </button>
            </div>

            <RichCommentEditor
              ref={composerEditorRef}
              testId="comment-composer"
              expanded={composerExpanded}
              editable={!submitting}
              placeholder="输入或粘贴 Markdown、截图…"
              onChange={setComposerValue}
              onSubmitShortcut={() => void handleCreate()}
              onUploadImage={onUploadImage}
              onImageUploaded={handleImageUploaded}
            />

            <div className="shrink-0 flex items-center justify-between gap-2">
              <span className="text-[11px] text-[#A1A1AA] font-mono-num tabular-nums">
                {composerValue.plainText.length > 0
                  ? `${composerValue.plainText.length} 字 · `
                  : ''}
                {submitShortcutLabel} 发表
              </span>

              <div className="flex items-center gap-2">
                {!composerValue.isEmpty && !submitting && (
                  <button
                    type="button"
                    onClick={() => composerEditorRef.current?.clear()}
                    className="h-[30px] px-2.5 rounded-[7px] text-[12px] text-[#71717A] hover:text-[#18181B] transition-colors duration-120"
                  >
                    清空
                  </button>
                )}
                <button
                  type="button"
                  data-testid="comment-submit"
                  disabled={submitting || composerValue.isEmpty}
                  onClick={() => void handleCreate()}
                  className="h-[30px] px-3.5 rounded-[8px] bg-[#18181B] hover:bg-[#27272A] text-white text-[12px] font-medium inline-flex items-center gap-1.5 shadow-[0_1px_2px_rgba(24,24,27,0.16)] transition-colors duration-120 disabled:opacity-45"
                >
                  {submitting && <Loader2 className="w-[12.5px] h-[12.5px] animate-spin" />}
                  <span>发表评论</span>
                </button>
              </div>
            </div>
          </div>
        </div>
        )}
      </div>

      {/* Image Lightbox Overlay */}
      {lightboxImage && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="预览图片"
          data-testid="image-lightbox"
          onClick={() => setLightboxImage(null)}
          className="fixed inset-0 z-[90] flex items-center justify-center bg-zinc-950/80 p-8 cursor-zoom-out"
        >
          <button
            type="button"
            aria-label="关闭图片预览"
            onClick={(e) => {
              e.stopPropagation();
              setLightboxImage(null);
            }}
            className="fixed top-4 right-4 w-[34px] h-[34px] rounded-full bg-white/15 hover:bg-white/25 text-white flex items-center justify-center transition-colors duration-120"
          >
            <X className="w-[18px] h-[18px]" strokeWidth={2} />
          </button>
          <img
            src={lightboxImage.src}
            alt={lightboxImage.alt}
            onClick={(e) => e.stopPropagation()}
            className="max-w-full max-h-full object-contain rounded-[8px] shadow-[0_24px_64px_rgba(0,0,0,0.45)] cursor-default"
          />
        </div>
      )}
    </div>
  );
};
