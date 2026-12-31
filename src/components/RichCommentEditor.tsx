import React, {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from 'react';
import { Node, mergeAttributes } from '@tiptap/core';
import {
  EditorContent,
  NodeViewWrapper,
  ReactNodeViewRenderer,
  useEditor,
  type Editor,
  type JSONContent,
  type ReactNodeViewProps,
} from '@tiptap/react';
import { StarterKit } from '@tiptap/starter-kit';
import { Link } from '@tiptap/extension-link';
import { Placeholder } from '@tiptap/extension-placeholder';
import { Table, TableCell, TableHeader, TableRow } from '@tiptap/extension-table';
import {
  Bold,
  Code,
  FileCode2,
  ImageOff,
  ImagePlus,
  Italic,
  List,
  ListOrdered,
  Loader2,
  Quote,
  X,
} from 'lucide-react';
import type { JiraAttachmentUploadResult } from '../shared/types';
import {
  adfToTiptap,
  docHasMedia,
  looksLikeMarkdown,
  markdownToSafeHtml,
  plainTextToTiptap,
  sanitizeHref,
} from '../shared/adf';

export interface RichCommentValue {
  plainText: string;
  json: JSONContent;
  isEmpty: boolean;
}

export interface RichCommentEditorHandle {
  focus: () => void;
  clear: () => void;
  setContent: (content: JSONContent) => void;
  getValue: () => RichCommentValue;
}

interface RichCommentEditorProps {
  initialContent?: JSONContent;
  placeholder?: string;
  testId?: string;
  expanded?: boolean;
  compact?: boolean;
  autoFocus?: boolean;
  editable?: boolean;
  onChange?: (value: RichCommentValue) => void;
  onSubmitShortcut?: () => void;
  onUploadImage?: (file: File) => Promise<JiraAttachmentUploadResult>;
  onImageUploaded?: (result: JiraAttachmentUploadResult) => void;
  onUploadError?: (message: string) => void;
  className?: string;
}

function extractValue(editor: Editor): RichCommentValue {
  const plainText = editor.getText({ blockSeparator: '\n' }).replace(/\u00a0/g, ' ').trim();
  const json = editor.getJSON();
  return {
    plainText,
    json,
    isEmpty: plainText.length === 0 && !docHasMedia(json),
  };
}

// ---------- Custom TipTap JiraImage Node ----------

const JiraImageNodeView: React.FC<ReactNodeViewProps> = ({
  node,
  selected,
  deleteNode,
  editor,
}) => {
  const [imgFailed, setImgFailed] = useState(false);
  const src = typeof node.attrs.src === 'string' ? node.attrs.src : '';
  const alt = typeof node.attrs.alt === 'string' && node.attrs.alt ? node.attrs.alt : '图片';

  return (
    <NodeViewWrapper
      as="div"
      className={`jira-image-block group relative ${selected ? 'jira-image-selected' : ''}`}
      contentEditable={false}
    >
      {src && !imgFailed ? (
        <img
          src={src}
          alt={alt}
          draggable={false}
          onError={() => setImgFailed(true)}
          className="cursor-default"
        />
      ) : (
        <span className="inline-flex items-center gap-1.5 px-3 py-2 text-[11.5px] text-[#71717A] bg-[#F4F4F1] rounded-[6px]">
          <ImageOff className="w-[13.5px] h-[13.5px]" strokeWidth={1.75} />
          <span>{alt || '图片不可用'}</span>
        </span>
      )}

      {editor.isEditable && (
        <button
          type="button"
          aria-label="移除图片"
          title="移除图片"
          onMouseDown={(e) => {
            e.preventDefault();
            e.stopPropagation();
          }}
          onClick={(e) => {
            e.stopPropagation();
            deleteNode();
          }}
          className="absolute top-2 right-2 w-[20px] h-[20px] rounded-full bg-zinc-900/75 hover:bg-zinc-900 text-white flex items-center justify-center opacity-0 group-hover:opacity-100 focus:opacity-100 transition-opacity duration-120"
        >
          <X className="w-[11px] h-[11px]" strokeWidth={2.2} />
        </button>
      )}
    </NodeViewWrapper>
  );
};

const JiraImage = Node.create({
  name: 'jiraImage',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,

  addAttributes() {
    return {
      mediaId: {
        default: '',
        parseHTML: (el) => el.getAttribute('data-media-id') || '',
        renderHTML: (attrs) => (attrs.mediaId ? { 'data-media-id': String(attrs.mediaId) } : {}),
      },
      src: {
        default: '',
      },
      alt: {
        default: '图片',
      },
      collection: {
        default: '',
      },
      width: {
        default: null,
      },
      height: {
        default: null,
      },
    };
  },

  parseHTML() {
    return [{ tag: 'img[data-media-id]' }];
  },

  renderHTML({ HTMLAttributes }) {
    return ['img', mergeAttributes(HTMLAttributes)];
  },

  addNodeView() {
    return ReactNodeViewRenderer(JiraImageNodeView);
  },
});

function createExtensions(placeholder: string) {
  return [
    StarterKit.configure({
      link: false,
      heading: { levels: [1, 2, 3, 4, 5, 6] },
    }),
    Link.configure({
      openOnClick: false,
      autolink: true,
      HTMLAttributes: {
        target: '_blank',
        rel: 'noopener noreferrer',
      },
      validate: (href) => sanitizeHref(href) !== null,
    }),
    Table.configure({
      resizable: false,
    }),
    TableRow,
    TableHeader,
    TableCell,
    JiraImage,
    Placeholder.configure({
      placeholder,
    }),
  ];
}

interface ToolbarItem {
  label: string;
  icon: typeof Bold;
  isActive: (e: Editor) => boolean;
  run: (e: Editor) => void;
  dividerAfter?: boolean;
}

const TOOLBAR_ITEMS: ToolbarItem[] = [
  {
    label: '加粗',
    icon: Bold,
    isActive: (e) => e.isActive('bold'),
    run: (e) => e.chain().focus().toggleBold().run(),
  },
  {
    label: '斜体',
    icon: Italic,
    isActive: (e) => e.isActive('italic'),
    run: (e) => e.chain().focus().toggleItalic().run(),
    dividerAfter: true,
  },
  {
    label: '行内代码',
    icon: Code,
    isActive: (e) => e.isActive('code'),
    run: (e) => e.chain().focus().toggleCode().run(),
  },
  {
    label: '代码块',
    icon: FileCode2,
    isActive: (e) => e.isActive('codeBlock'),
    run: (e) => e.chain().focus().toggleCodeBlock().run(),
    dividerAfter: true,
  },
  {
    label: '无序列表',
    icon: List,
    isActive: (e) => e.isActive('bulletList'),
    run: (e) => e.chain().focus().toggleBulletList().run(),
  },
  {
    label: '有序列表',
    icon: ListOrdered,
    isActive: (e) => e.isActive('orderedList'),
    run: (e) => e.chain().focus().toggleOrderedList().run(),
  },
  {
    label: '引用',
    icon: Quote,
    isActive: (e) => e.isActive('blockquote'),
    run: (e) => e.chain().focus().toggleBlockquote().run(),
  },
];

function extractImageFiles(dt: DataTransfer | null | undefined): File[] {
  if (!dt) return [];
  const files: File[] = [];
  if (dt.items && dt.items.length > 0) {
    for (const item of Array.from(dt.items)) {
      if (item.kind === 'file' && item.type.startsWith('image/')) {
        const f = item.getAsFile();
        if (f) files.push(f);
      }
    }
  }
  if (files.length === 0 && dt.files && dt.files.length > 0) {
    for (const f of Array.from(dt.files)) {
      if (f.type.startsWith('image/')) {
        files.push(f);
      }
    }
  }
  return files;
}

export const RichCommentEditor = forwardRef<RichCommentEditorHandle, RichCommentEditorProps>(
  (
    {
      initialContent,
      placeholder = '撰写评论，支持 Markdown 或粘贴图片…',
      testId,
      expanded = false,
      compact = false,
      autoFocus = false,
      editable = true,
      onChange,
      onSubmitShortcut,
      onUploadImage,
      onImageUploaded,
      onUploadError,
      className = '',
    },
    ref,
  ) => {
    const [uploadingCount, setUploadingCount] = useState(0);
    const [localUploadError, setLocalUploadError] = useState<string | null>(null);

    const editorRef = useRef<Editor | null>(null);
    const fileInputRef = useRef<HTMLInputElement>(null);
    const onChangeRef = useRef(onChange);
    const onSubmitRef = useRef(onSubmitShortcut);
    const onUploadImageRef = useRef(onUploadImage);
    const onImageUploadedRef = useRef(onImageUploaded);
    const onUploadErrorRef = useRef(onUploadError);

    onChangeRef.current = onChange;
    onSubmitRef.current = onSubmitShortcut;
    onUploadImageRef.current = onUploadImage;
    onImageUploadedRef.current = onImageUploaded;
    onUploadErrorRef.current = onUploadError;

    const uploadFiles = useCallback(async (files: File[]) => {
      const uploader = onUploadImageRef.current;
      const currentEditor = editorRef.current;
      if (!uploader || !currentEditor || files.length === 0) return;

      setLocalUploadError(null);
      setUploadingCount((c) => c + files.length);

      for (const file of files) {
        try {
          const result = await uploader(file);
          onImageUploadedRef.current?.(result);
          editorRef.current
            ?.chain()
            .focus()
            .insertContent([
              {
                type: 'jiraImage',
                attrs: {
                  mediaId: result.mediaId,
                  src: result.previewUrl,
                  alt: result.filename || file.name || '图片',
                  collection: '',
                },
              },
              { type: 'paragraph' },
            ])
            .run();
        } catch (err) {
          const msg = err instanceof Error ? err.message : '图片上传失败';
          setLocalUploadError(msg);
          onUploadErrorRef.current?.(msg);
        } finally {
          setUploadingCount((c) => Math.max(0, c - 1));
        }
      }
    }, []);

    const uploadFilesRef = useRef(uploadFiles);
    uploadFilesRef.current = uploadFiles;

    const extensions = useMemo(() => createExtensions(placeholder), [placeholder]);

    const editor = useEditor({
      extensions,
      content: initialContent ?? { type: 'doc', content: [{ type: 'paragraph' }] },
      editable,
      shouldRerenderOnTransaction: true,
      editorProps: {
        attributes: {
          class: `jira-prose w-full px-3 py-2 focus:outline-none ${
            expanded ? 'min-h-[220px]' : compact ? 'min-h-[64px]' : 'min-h-[76px]'
          }`,
        },
        handleKeyDown: (_view, event) => {
          if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
            event.preventDefault();
            onSubmitRef.current?.();
            return true;
          }
          return false;
        },
        handlePaste: (_view, event) => {
          const imageFiles = extractImageFiles(event.clipboardData);
          if (imageFiles.length > 0 && onUploadImageRef.current) {
            event.preventDefault();
            void uploadFilesRef.current(imageFiles);
            return true;
          }

          const text = event.clipboardData?.getData('text/plain') ?? '';
          const html = event.clipboardData?.getData('text/html') ?? '';
          const hasRichHtml = Boolean(
            html && /<(h[1-6]|ul|ol|li|pre|code|blockquote|table|strong|b|em|i|a)\b/i.test(html),
          );
          if (!hasRichHtml && looksLikeMarkdown(text)) {
            const safeHtml = markdownToSafeHtml(text);
            if (safeHtml && editorRef.current) {
              event.preventDefault();
              editorRef.current.commands.insertContent(safeHtml);
              return true;
            }
          }
          return false;
        },
        handleDrop: (_view, event) => {
          const imageFiles = extractImageFiles(event.dataTransfer);
          if (imageFiles.length > 0 && onUploadImageRef.current) {
            event.preventDefault();
            void uploadFilesRef.current(imageFiles);
            return true;
          }
          return false;
        },
      },
      onUpdate: ({ editor: current }) => {
        onChangeRef.current?.(extractValue(current));
      },
    });

    editorRef.current = editor;

    useEffect(() => {
      if (!editor) return;
      editor.setEditable(editable);
    }, [editor, editable]);

    useEffect(() => {
      if (!editor || !autoFocus) return;
      const timer = window.setTimeout(() => {
        editor.commands.focus('end');
      }, 24);
      return () => window.clearTimeout(timer);
    }, [autoFocus, editor]);

    useImperativeHandle(
      ref,
      () => ({
        focus: () => {
          editorRef.current?.commands.focus('end');
        },
        clear: () => {
          const current = editorRef.current;
          if (!current) return;
          current.commands.clearContent(true);
          setLocalUploadError(null);
          onChangeRef.current?.(extractValue(current));
        },
        setContent: (content: JSONContent) => {
          const current = editorRef.current;
          if (!current) return;
          current.commands.setContent(content, { emitUpdate: false });
          onChangeRef.current?.(extractValue(current));
        },
        getValue: () => {
          if (!editorRef.current) {
            return {
              plainText: '',
              json: { type: 'doc', content: [{ type: 'paragraph' }] },
              isEmpty: true,
            };
          }
          return extractValue(editorRef.current);
        },
      }),
      [],
    );

    const handleFileChange = (e: React.ChangeEvent<HTMLInputElement>) => {
      const files = e.target.files ? Array.from(e.target.files) : [];
      e.target.value = '';
      if (files.length > 0) {
        void uploadFiles(files);
      }
    };

    return (
      <div
        data-testid={testId}
        className={`flex flex-col rounded-[9px] bg-white border border-[rgba(24,24,27,0.09)] focus-within:border-[rgba(24,24,27,0.34)] shadow-[0_1px_1px_rgba(24,24,27,0.02)] transition-colors duration-120 overflow-hidden ${
          expanded ? 'flex-1 min-h-[240px]' : ''
        } ${className}`}
      >
        {/* Minimal icon-only formatting toolbar */}
        <div
          role="toolbar"
          aria-label="评论格式工具栏"
          className="shrink-0 h-[31px] px-1.5 flex items-center justify-between gap-1 border-b border-[rgba(24,24,27,0.06)] bg-[#FAFAF8]"
        >
          <div className="flex items-center gap-0.5">
            {TOOLBAR_ITEMS.map((item) => {
              const Icon = item.icon;
              const active = editor ? item.isActive(editor) : false;
              return (
                <React.Fragment key={item.label}>
                  <button
                    type="button"
                    title={item.label}
                    aria-label={item.label}
                    aria-pressed={active}
                    disabled={!editor || !editable}
                    onMouseDown={(e) => e.preventDefault()}
                    onClick={() => editor && item.run(editor)}
                    className={`w-[24px] h-[22px] rounded-[5px] flex items-center justify-center transition-colors duration-120 disabled:opacity-40 ${
                      active
                        ? 'bg-[#EAEAE5] text-[#18181B]'
                        : 'text-[#71717A] hover:text-[#18181B] hover:bg-[#EFEFEB]'
                    }`}
                  >
                    <Icon className="w-[13px] h-[13px]" strokeWidth={1.85} />
                  </button>
                  {item.dividerAfter && (
                    <span
                      aria-hidden="true"
                      className="mx-1 h-[13px] w-px bg-[rgba(24,24,27,0.09)]"
                    />
                  )}
                </React.Fragment>
              );
            })}

            {onUploadImage && (
              <>
                <span
                  aria-hidden="true"
                  className="mx-1 h-[13px] w-px bg-[rgba(24,24,27,0.09)]"
                />
                <input
                  ref={fileInputRef}
                  type="file"
                  accept="image/*"
                  multiple
                  className="hidden"
                  onChange={handleFileChange}
                />
                <button
                  type="button"
                  data-testid="comment-upload-image"
                  title="上传图片（或 Ctrl+V 粘贴）"
                  aria-label="上传图片"
                  disabled={!editor || !editable || uploadingCount > 0}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => fileInputRef.current?.click()}
                  className="w-[24px] h-[22px] rounded-[5px] flex items-center justify-center text-[#71717A] hover:text-[#18181B] hover:bg-[#EFEFEB] transition-colors duration-120 disabled:opacity-40"
                >
                  <ImagePlus className="w-[13px] h-[13px]" strokeWidth={1.85} />
                </button>
              </>
            )}
          </div>

          {uploadingCount > 0 && (
            <span className="inline-flex items-center gap-1 pr-1.5 text-[11px] text-[#71717A] font-medium">
              <Loader2 className="w-[11px] h-[11px] animate-spin" />
              <span>上传中…</span>
            </span>
          )}
        </div>

        {/* Inline upload error if any */}
        {localUploadError && (
          <div className="shrink-0 px-3 py-1.5 bg-[#FEF2F2] border-b border-[#FECACA] text-[#B91C1C] text-[11.5px] flex items-center justify-between gap-2">
            <span className="truncate">{localUploadError}</span>
            <button
              type="button"
              onClick={() => setLocalUploadError(null)}
              className="text-[#B91C1C] hover:text-[#7F1D1D] shrink-0"
              aria-label="关闭上传错误提示"
            >
              <X className="w-[12px] h-[12px]" />
            </button>
          </div>
        )}

        {/* Scrollable ProseMirror surface */}
        <div
          onClick={(e) => {
            if (e.target === e.currentTarget) {
              editor?.commands.focus('end');
            }
          }}
          className={`desktop-scroll cursor-text ${
            expanded ? 'flex-1 min-h-0' : compact ? 'max-h-[260px]' : 'max-h-[190px]'
          }`}
        >
          <EditorContent editor={editor} />
        </div>
      </div>
    );
  },
);

RichCommentEditor.displayName = 'RichCommentEditor';

// ---------- Lightweight declarative ADF / plain-text viewer ----------

const ViewerImage: React.FC<{
  src: string;
  alt: string;
  onImageClick?: (src: string, alt: string) => void;
}> = ({ src, alt, onImageClick }) => {
  const [failed, setFailed] = useState(false);

  if (!src || failed) {
    return (
      <span className="inline-flex items-center gap-1.5 my-1 px-2.5 py-1.5 rounded-[7px] border border-[rgba(24,24,27,0.08)] bg-[#F5F5F3] text-[11.5px] text-[#71717A]">
        <ImageOff className="w-[13px] h-[13px]" strokeWidth={1.75} />
        <span>图片不可用</span>
      </span>
    );
  }

  return (
    <div className="jira-image-block">
      <img
        src={src}
        alt={alt}
        loading="lazy"
        onError={() => setFailed(true)}
        onClick={() => onImageClick?.(src, alt)}
      />
    </div>
  );
};

function renderInlineMarks(text: string, marks: JSONContent['marks'], key: string): React.ReactNode {
  let node: React.ReactNode = text;
  if (!Array.isArray(marks) || marks.length === 0) return node;

  for (let i = 0; i < marks.length; i++) {
    const mark = marks[i];
    const markKey = `${key}-m${i}`;
    switch (mark.type) {
      case 'bold':
        node = <strong key={markKey}>{node}</strong>;
        break;
      case 'italic':
        node = <em key={markKey}>{node}</em>;
        break;
      case 'strike':
        node = <s key={markKey}>{node}</s>;
        break;
      case 'underline':
        node = <u key={markKey}>{node}</u>;
        break;
      case 'code':
        node = <code key={markKey}>{node}</code>;
        break;
      case 'link': {
        const href = sanitizeHref(mark.attrs?.href);
        if (href) {
          node = (
            <a key={markKey} href={href} target="_blank" rel="noopener noreferrer">
              {node}
            </a>
          );
        }
        break;
      }
      default:
        break;
    }
  }
  return node;
}

function renderTiptapNode(
  node: JSONContent,
  key: string,
  onImageClick?: (src: string, alt: string) => void,
): React.ReactNode {
  const children = Array.isArray(node.content)
    ? node.content.map((child, idx) => renderTiptapNode(child, `${key}-${idx}`, onImageClick))
    : null;

  switch (node.type) {
    case 'doc':
      return <React.Fragment key={key}>{children}</React.Fragment>;
    case 'text':
      return (
        <React.Fragment key={key}>
          {renderInlineMarks(node.text ?? '', node.marks, key)}
        </React.Fragment>
      );
    case 'paragraph':
      return <p key={key}>{children && children.length > 0 ? children : <br />}</p>;
    case 'heading': {
      const level = Number(node.attrs?.level);
      if (level === 1) return <h1 key={key}>{children}</h1>;
      if (level === 2) return <h2 key={key}>{children}</h2>;
      if (level === 3) return <h3 key={key}>{children}</h3>;
      if (level === 4) return <h4 key={key}>{children}</h4>;
      if (level === 5) return <h5 key={key}>{children}</h5>;
      return <h6 key={key}>{children}</h6>;
    }
    case 'bulletList':
      return <ul key={key}>{children}</ul>;
    case 'orderedList': {
      const start = typeof node.attrs?.start === 'number' ? node.attrs.start : undefined;
      return (
        <ol key={key} start={start}>
          {children}
        </ol>
      );
    }
    case 'listItem':
      return <li key={key}>{children}</li>;
    case 'blockquote':
      return <blockquote key={key}>{children}</blockquote>;
    case 'codeBlock': {
      const lang = typeof node.attrs?.language === 'string' ? node.attrs.language : '';
      const rawText = (
        Array.isArray(node.content) ? node.content.map((c) => c.text ?? '').join('') : ''
      ).replace(/\n+$/, '');
      return (
        <pre key={key}>
          <code className={lang ? `language-${lang}` : undefined}>{rawText}</code>
        </pre>
      );
    }
    case 'horizontalRule':
      return <hr key={key} />;
    case 'hardBreak':
      return <br key={key} />;
    case 'jiraImage': {
      const src = typeof node.attrs?.src === 'string' ? node.attrs.src : '';
      const alt = typeof node.attrs?.alt === 'string' ? node.attrs.alt : '图片';
      return <ViewerImage key={key} src={src} alt={alt} onImageClick={onImageClick} />;
    }
    case 'table':
      return (
        <div key={key} className="overflow-x-auto my-2">
          <table>
            <tbody>{children}</tbody>
          </table>
        </div>
      );
    case 'tableRow':
      return <tr key={key}>{children}</tr>;
    case 'tableHeader':
      return (
        <th
          key={key}
          colSpan={typeof node.attrs?.colspan === 'number' ? node.attrs.colspan : undefined}
          rowSpan={typeof node.attrs?.rowspan === 'number' ? node.attrs.rowspan : undefined}
        >
          {children}
        </th>
      );
    case 'tableCell':
      return (
        <td
          key={key}
          colSpan={typeof node.attrs?.colspan === 'number' ? node.attrs.colspan : undefined}
          rowSpan={typeof node.attrs?.rowspan === 'number' ? node.attrs.rowspan : undefined}
        >
          {children}
        </td>
      );
    default:
      return <React.Fragment key={key}>{children}</React.Fragment>;
  }
}

interface RichCommentViewerProps {
  bodyAdf?: unknown;
  body: string;
  mediaUrlMap?: Record<string, string>;
  onImageClick?: (src: string, alt: string) => void;
  className?: string;
}

export const RichCommentViewer: React.FC<RichCommentViewerProps> = ({
  bodyAdf,
  body,
  mediaUrlMap,
  onImageClick,
  className = '',
}) => {
  const doc = useMemo<JSONContent>(() => {
    if (bodyAdf && typeof bodyAdf === 'object') {
      return adfToTiptap(bodyAdf, mediaUrlMap);
    }
    return plainTextToTiptap(body);
  }, [body, bodyAdf, mediaUrlMap]);

  return (
    <div className={`jira-prose ${className}`}>
      {renderTiptapNode(doc, 'root', onImageClick)}
    </div>
  );
};
