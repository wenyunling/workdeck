import type { JSONContent } from '@tiptap/react';
import { marked } from 'marked';

export interface AdfMark {
  type: string;
  attrs?: Record<string, unknown>;
}

export interface AdfNode {
  type: string;
  attrs?: Record<string, unknown>;
  content?: AdfNode[];
  text?: string;
  marks?: AdfMark[];
}

export interface AdfDoc {
  version: 1;
  type: 'doc';
  content: AdfNode[];
}

const ALLOWED_TAGS = new Set([
  'p',
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
  'strong',
  'b',
  'em',
  'i',
  'del',
  's',
  'code',
  'pre',
  'ul',
  'ol',
  'li',
  'blockquote',
  'a',
  'hr',
  'br',
  'table',
  'thead',
  'tbody',
  'tr',
  'th',
  'td',
]);

const VOID_TAGS = new Set(['br', 'hr']);

const DROP_CONTENT_TAGS = new Set([
  'script',
  'style',
  'iframe',
  'object',
  'embed',
  'noscript',
  'svg',
  'math',
  'textarea',
  'template',
]);

export function sanitizeHref(raw: unknown): string | null {
  if (typeof raw !== 'string') return null;
  const trimmed = raw.trim();
  if (!trimmed) return null;
  // Strip ASCII control chars / whitespace that browsers ignore inside protocols
  const normalized = trimmed.replace(/[\u0000-\u0020\u007f]+/g, '').toLowerCase();
  if (
    normalized.startsWith('javascript:') ||
    normalized.startsWith('vbscript:') ||
    normalized.startsWith('data:')
  ) {
    return null;
  }
  if (
    trimmed.startsWith('http://') ||
    trimmed.startsWith('https://') ||
    trimmed.startsWith('mailto:') ||
    trimmed.startsWith('#') ||
    trimmed.startsWith('/')
  ) {
    return trimmed;
  }
  // Reject unknown schemes with ':' before first '/'
  const colonIdx = trimmed.indexOf(':');
  const slashIdx = trimmed.indexOf('/');
  if (colonIdx !== -1 && (slashIdx === -1 || colonIdx < slashIdx)) {
    return null;
  }
  return trimmed;
}

function escapeHtmlAttr(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/"/g, '&quot;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
}

function escapeHtmlText(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
}

function tiptapMarkToAdf(mark: { type: string; attrs?: Record<string, unknown> }): AdfMark | null {
  switch (mark.type) {
    case 'bold':
      return { type: 'strong' };
    case 'italic':
      return { type: 'em' };
    case 'strike':
      return { type: 'strike' };
    case 'code':
      return { type: 'code' };
    case 'underline':
      return { type: 'underline' };
    case 'link': {
      const safeHref = sanitizeHref(mark.attrs?.href);
      if (!safeHref) return null;
      return { type: 'link', attrs: { href: safeHref } };
    }
    default:
      return null;
  }
}

function adfMarkToTiptap(mark: AdfMark): { type: string; attrs?: Record<string, unknown> } | null {
  switch (mark.type) {
    case 'strong':
      return { type: 'bold' };
    case 'em':
      return { type: 'italic' };
    case 'strike':
      return { type: 'strike' };
    case 'code':
      return { type: 'code' };
    case 'underline':
      return { type: 'underline' };
    case 'link': {
      const safeHref = sanitizeHref(mark.attrs?.href);
      if (!safeHref) return null;
      return { type: 'link', attrs: { href: safeHref } };
    }
    default:
      return null;
  }
}

function tiptapNodeToAdf(node: JSONContent, insideCodeBlock = false): AdfNode[] {
  if (!node || typeof node.type !== 'string') return [];

  const convertChildren = (inCode = insideCodeBlock): AdfNode[] => {
    if (!Array.isArray(node.content)) return [];
    const out: AdfNode[] = [];
    for (const child of node.content) {
      out.push(...tiptapNodeToAdf(child, inCode));
    }
    return out;
  };

  switch (node.type) {
    case 'doc': {
      return [{ type: 'doc', content: convertChildren() }];
    }
    case 'text': {
      const text = typeof node.text === 'string' ? node.text : '';
      // Jira ADF strictly rejects empty text nodes
      if (!text) return [];
      const adfNode: AdfNode = { type: 'text', text };
      if (!insideCodeBlock && Array.isArray(node.marks) && node.marks.length > 0) {
        const seen = new Set<string>();
        const marks: AdfMark[] = [];
        for (const m of node.marks) {
          const mapped = tiptapMarkToAdf(m);
          if (mapped && !seen.has(mapped.type)) {
            seen.add(mapped.type);
            marks.push(mapped);
          }
        }
        if (marks.length > 0) adfNode.marks = marks;
      }
      return [adfNode];
    }
    case 'paragraph': {
      const content = convertChildren();
      return [content.length > 0 ? { type: 'paragraph', content } : { type: 'paragraph' }];
    }
    case 'heading': {
      const rawLevel = Number(node.attrs?.level);
      const level = Number.isInteger(rawLevel) && rawLevel >= 1 && rawLevel <= 6 ? rawLevel : 2;
      const content = convertChildren();
      return [
        content.length > 0
          ? { type: 'heading', attrs: { level }, content }
          : { type: 'heading', attrs: { level } },
      ];
    }
    case 'bulletList': {
      const content = convertChildren();
      if (content.length === 0) return [];
      return [{ type: 'bulletList', content }];
    }
    case 'orderedList': {
      const content = convertChildren();
      if (content.length === 0) return [];
      const attrs: Record<string, unknown> = {};
      if (typeof node.attrs?.start === 'number' && node.attrs.start !== 1) {
        attrs.order = node.attrs.start;
      }
      return [
        Object.keys(attrs).length > 0
          ? { type: 'orderedList', attrs, content }
          : { type: 'orderedList', content },
      ];
    }
    case 'listItem': {
      const content = convertChildren();
      return [
        {
          type: 'listItem',
          content: content.length > 0 ? content : [{ type: 'paragraph' }],
        },
      ];
    }
    case 'blockquote': {
      const content = convertChildren();
      if (content.length === 0) return [];
      return [{ type: 'blockquote', content }];
    }
    case 'codeBlock': {
      const content = convertChildren(true);
      const lang =
        typeof node.attrs?.language === 'string' && node.attrs.language.trim()
          ? node.attrs.language.trim()
          : undefined;
      const out: AdfNode = { type: 'codeBlock' };
      if (lang) out.attrs = { language: lang };
      if (content.length > 0) out.content = content;
      return [out];
    }
    case 'horizontalRule':
      return [{ type: 'rule' }];
    case 'hardBreak':
      return [{ type: 'hardBreak' }];
    case 'jiraImage': {
      const mediaId = typeof node.attrs?.mediaId === 'string' ? node.attrs.mediaId.trim() : '';
      if (!mediaId) return [];
      const mediaAttrs: Record<string, unknown> = {
        id: mediaId,
        type: 'file',
        collection: typeof node.attrs?.collection === 'string' ? node.attrs.collection : '',
      };
      if (typeof node.attrs?.alt === 'string' && node.attrs.alt.trim()) {
        mediaAttrs.alt = node.attrs.alt.trim();
      }
      if (typeof node.attrs?.width === 'number' && node.attrs.width > 0) {
        mediaAttrs.width = Math.round(node.attrs.width);
      }
      if (typeof node.attrs?.height === 'number' && node.attrs.height > 0) {
        mediaAttrs.height = Math.round(node.attrs.height);
      }
      return [
        {
          type: 'mediaSingle',
          attrs: { layout: 'center' },
          content: [{ type: 'media', attrs: mediaAttrs }],
        },
      ];
    }
    case 'table': {
      const content = convertChildren();
      if (content.length === 0) return [];
      return [{ type: 'table', content }];
    }
    case 'tableRow': {
      const content = convertChildren();
      if (content.length === 0) return [];
      return [{ type: 'tableRow', content }];
    }
    case 'tableHeader':
    case 'tableCell': {
      const content = convertChildren();
      const attrs: Record<string, unknown> = {};
      if (typeof node.attrs?.colspan === 'number' && node.attrs.colspan > 1) {
        attrs.colspan = node.attrs.colspan;
      }
      if (typeof node.attrs?.rowspan === 'number' && node.attrs.rowspan > 1) {
        attrs.rowspan = node.attrs.rowspan;
      }
      const out: AdfNode = {
        type: node.type,
        content: content.length > 0 ? content : [{ type: 'paragraph' }],
      };
      if (Object.keys(attrs).length > 0) out.attrs = attrs;
      return [out];
    }
    default: {
      // Unwrap unknown containers so user text is never silently lost
      return convertChildren();
    }
  }
}

function hasMeaningfulAdfContent(nodes: AdfNode[]): boolean {
  for (const node of nodes) {
    if (node.type === 'rule' || node.type === 'hardBreak' || node.type === 'media' || node.type === 'mediaSingle') {
      return true;
    }
    if (node.type === 'text' && typeof node.text === 'string' && node.text.trim().length > 0) {
      return true;
    }
    if (Array.isArray(node.content) && hasMeaningfulAdfContent(node.content)) {
      return true;
    }
  }
  return false;
}

export function tiptapToAdf(doc: JSONContent | null | undefined): AdfDoc {
  if (!doc || typeof doc !== 'object') {
    return { version: 1, type: 'doc', content: [] };
  }
  const sourceNodes = Array.isArray(doc.content) ? doc.content : [];
  const content: AdfNode[] = [];
  for (const node of sourceNodes) {
    content.push(...tiptapNodeToAdf(node));
  }
  if (!hasMeaningfulAdfContent(content)) {
    return { version: 1, type: 'doc', content: [] };
  }
  return {
    version: 1,
    type: 'doc',
    content,
  };
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function formatMentionText(attrs: Record<string, unknown> | undefined): string {
  const raw = typeof attrs?.text === 'string' ? attrs.text.trim() : '';
  if (!raw) return '@mention';
  return raw.startsWith('@') ? raw : `@${raw}`;
}

function isInlineContext(parentType: string): boolean {
  return parentType === 'paragraph' || parentType === 'heading';
}

function adfNodeToTiptap(
  rawNode: unknown,
  parentType: string,
  mediaUrlMap?: Record<string, string>,
): JSONContent[] {
  if (!isRecord(rawNode) || typeof rawNode.type !== 'string') return [];

  const type = rawNode.type;
  const attrs = isRecord(rawNode.attrs) ? rawNode.attrs : undefined;
  const rawContent = Array.isArray(rawNode.content) ? rawNode.content : [];

  const convertChildren = (ctxType: string): JSONContent[] => {
    const out: JSONContent[] = [];
    for (const child of rawContent) {
      out.push(...adfNodeToTiptap(child, ctxType, mediaUrlMap));
    }
    return out;
  };

  const wrapIfBlock = (inlineNodes: JSONContent[]): JSONContent[] => {
    if (inlineNodes.length === 0) return [];
    if (isInlineContext(parentType)) return inlineNodes;
    return [{ type: 'paragraph', content: inlineNodes }];
  };

  switch (type) {
    case 'doc': {
      const content = convertChildren('doc');
      return [{ type: 'doc', content: content.length > 0 ? content : [{ type: 'paragraph' }] }];
    }
    case 'text': {
      const text = typeof rawNode.text === 'string' ? rawNode.text : '';
      if (!text) return [];
      const out: JSONContent = { type: 'text', text };
      if (Array.isArray(rawNode.marks) && rawNode.marks.length > 0) {
        const marks = rawNode.marks
          .filter((m): m is AdfMark => isRecord(m) && typeof m.type === 'string')
          .map(adfMarkToTiptap)
          .filter((m): m is NonNullable<typeof m> => m !== null);
        if (marks.length > 0) out.marks = marks;
      }
      return wrapIfBlock([out]);
    }
    case 'paragraph': {
      const content = convertChildren('paragraph');
      return [content.length > 0 ? { type: 'paragraph', content } : { type: 'paragraph' }];
    }
    case 'heading': {
      const rawLevel = Number(attrs?.level);
      const level = Number.isInteger(rawLevel) && rawLevel >= 1 && rawLevel <= 6 ? rawLevel : 2;
      const content = convertChildren('heading');
      return [
        content.length > 0
          ? { type: 'heading', attrs: { level }, content }
          : { type: 'heading', attrs: { level } },
      ];
    }
    case 'bulletList': {
      const content = convertChildren('bulletList');
      if (content.length === 0) return [];
      return [{ type: 'bulletList', content }];
    }
    case 'orderedList': {
      const content = convertChildren('orderedList');
      if (content.length === 0) return [];
      const order = typeof attrs?.order === 'number' && attrs.order !== 1 ? attrs.order : undefined;
      return [
        order !== undefined
          ? { type: 'orderedList', attrs: { start: order }, content }
          : { type: 'orderedList', content },
      ];
    }
    case 'listItem': {
      const content = convertChildren('listItem');
      return [
        {
          type: 'listItem',
          content: content.length > 0 ? content : [{ type: 'paragraph' }],
        },
      ];
    }
    case 'blockquote': {
      const content = convertChildren('blockquote');
      if (content.length === 0) return [];
      return [{ type: 'blockquote', content }];
    }
    case 'codeBlock': {
      const content = convertChildren('paragraph').filter((n) => n.type === 'text');
      const language =
        typeof attrs?.language === 'string' && attrs.language.trim()
          ? attrs.language.trim()
          : undefined;
      const out: JSONContent = { type: 'codeBlock' };
      if (language) out.attrs = { language };
      if (content.length > 0) out.content = content;
      return [out];
    }
    case 'rule':
      return [{ type: 'horizontalRule' }];
    case 'hardBreak':
      return [{ type: 'hardBreak' }];
    case 'table': {
      const content = convertChildren('table');
      if (content.length === 0) return [];
      return [{ type: 'table', content }];
    }
    case 'tableRow': {
      const content = convertChildren('tableRow');
      if (content.length === 0) return [];
      return [{ type: 'tableRow', content }];
    }
    case 'tableHeader':
    case 'tableCell': {
      const content = convertChildren(type);
      const cellAttrs: Record<string, unknown> = {};
      if (typeof attrs?.colspan === 'number' && attrs.colspan > 1) {
        cellAttrs.colspan = attrs.colspan;
      }
      if (typeof attrs?.rowspan === 'number' && attrs.rowspan > 1) {
        cellAttrs.rowspan = attrs.rowspan;
      }
      const out: JSONContent = {
        type,
        content: content.length > 0 ? content : [{ type: 'paragraph' }],
      };
      if (Object.keys(cellAttrs).length > 0) out.attrs = cellAttrs;
      return [out];
    }
    case 'mention': {
      return wrapIfBlock([{ type: 'text', text: formatMentionText(attrs) }]);
    }
    case 'emoji': {
      const emojiText =
        (typeof attrs?.text === 'string' && attrs.text) ||
        (typeof attrs?.shortName === 'string' && attrs.shortName) ||
        '';
      if (!emojiText) return [];
      return wrapIfBlock([{ type: 'text', text: emojiText }]);
    }
    case 'inlineCard':
    case 'blockCard':
    case 'embedCard': {
      const url = sanitizeHref(attrs?.url);
      if (url) {
        const label =
          (isRecord(attrs?.data) && typeof attrs.data.name === 'string' && attrs.data.name.trim()) ||
          url;
        return wrapIfBlock([
          {
            type: 'text',
            text: label,
            marks: [{ type: 'link', attrs: { href: url } }],
          },
        ]);
      }
      return wrapIfBlock([{ type: 'text', text: '[链接卡片]', marks: [{ type: 'italic' }] }]);
    }
    case 'mediaSingle':
    case 'mediaGroup': {
      const converted: JSONContent[] = [];
      for (const child of rawContent) {
        if (isRecord(child) && child.type === 'media' && isRecord(child.attrs)) {
          const mediaId = typeof child.attrs.id === 'string' ? child.attrs.id.trim() : '';
          const mappedSrc = mediaId && mediaUrlMap ? mediaUrlMap[mediaId] : undefined;
          if (mediaId) {
            converted.push({
              type: 'jiraImage',
              attrs: {
                mediaId,
                src: mappedSrc ?? '',
                alt: typeof child.attrs.alt === 'string' ? child.attrs.alt : '图片',
                collection: typeof child.attrs.collection === 'string' ? child.attrs.collection : '',
                width: typeof child.attrs.width === 'number' ? child.attrs.width : null,
                height: typeof child.attrs.height === 'number' ? child.attrs.height : null,
              },
            });
            continue;
          }
        }
        converted.push(...adfNodeToTiptap(child, parentType, mediaUrlMap));
      }
      if (converted.length > 0) return converted;
      return wrapIfBlock([{ type: 'text', text: '[附件/图片]', marks: [{ type: 'italic' }] }]);
    }
    case 'media': {
      const mediaId = typeof attrs?.id === 'string' ? attrs.id.trim() : '';
      if (mediaId) {
        const mappedSrc = mediaUrlMap ? mediaUrlMap[mediaId] : undefined;
        return [
          {
            type: 'jiraImage',
            attrs: {
              mediaId,
              src: mappedSrc ?? '',
              alt: typeof attrs?.alt === 'string' ? attrs.alt : '图片',
              collection: typeof attrs?.collection === 'string' ? attrs.collection : '',
              width: typeof attrs?.width === 'number' ? attrs.width : null,
              height: typeof attrs?.height === 'number' ? attrs.height : null,
            },
          },
        ];
      }
      return wrapIfBlock([{ type: 'text', text: '[附件/图片]', marks: [{ type: 'italic' }] }]);
    }
    case 'status': {
      const label = typeof attrs?.text === 'string' ? attrs.text.trim() : '';
      if (!label) return [];
      return wrapIfBlock([{ type: 'text', text: `[${label}]` }]);
    }
    case 'date': {
      const ts = Number(attrs?.timestamp);
      if (Number.isFinite(ts) && ts > 0) {
        const d = new Date(ts);
        if (!Number.isNaN(d.getTime())) {
          const y = d.getFullYear();
          const m = String(d.getMonth() + 1).padStart(2, '0');
          const day = String(d.getDate()).padStart(2, '0');
          return wrapIfBlock([{ type: 'text', text: `${y}-${m}-${day}` }]);
        }
      }
      return [];
    }
    default: {
      return convertChildren(parentType);
    }
  }
}

export function adfToTiptap(adf: unknown, mediaUrlMap?: Record<string, string>): JSONContent {
  if (!isRecord(adf) || adf.type !== 'doc' || !Array.isArray(adf.content)) {
    return { type: 'doc', content: [{ type: 'paragraph' }] };
  }
  const content: JSONContent[] = [];
  for (const child of adf.content) {
    content.push(...adfNodeToTiptap(child, 'doc', mediaUrlMap));
  }
  return {
    type: 'doc',
    content: content.length > 0 ? content : [{ type: 'paragraph' }],
  };
}

export function docHasMedia(doc: JSONContent | null | undefined): boolean {
  if (!doc || typeof doc !== 'object') return false;
  if (doc.type === 'jiraImage') return true;
  if (Array.isArray(doc.content)) {
    return doc.content.some((child) => docHasMedia(child));
  }
  return false;
}

export function plainTextToTiptap(text: string): JSONContent {
  const normalized = text.replace(/\r\n/g, '\n');
  if (!normalized.trim()) {
    return { type: 'doc', content: [{ type: 'paragraph' }] };
  }
  const paragraphs = normalized.split('\n');
  return {
    type: 'doc',
    content: paragraphs.map((line) =>
      line.length > 0
        ? { type: 'paragraph', content: [{ type: 'text', text: line }] }
        : { type: 'paragraph' },
    ),
  };
}

const MARKDOWN_PATTERNS: RegExp[] = [
  /^#{1,6}\s+\S/m,
  /\*\*[^*\n]+\*\*/,
  /`[^`\n]+`/,
  /```/,
  /^\s*[-*+]\s+\S/m,
  /^\s*\d+\.\s+\S/m,
  /^>\s+\S/m,
  /\[[^\]\n]+\]\([^)\n]+\)/,
  /^\|.+\|$/m,
  /^---$/m,
];

export function looksLikeMarkdown(text: string): boolean {
  if (!text || text.trim().length < 2) return false;
  return MARKDOWN_PATTERNS.some((re) => re.test(text));
}

function sanitizeDomNode(node: Node, doc: Document): Node | null {
  if (node.nodeType === 3) {
    return doc.createTextNode(node.textContent ?? '');
  }
  if (node.nodeType !== 1) return null;

  const el = node as Element;
  const tag = el.tagName.toLowerCase();

  if (DROP_CONTENT_TAGS.has(tag)) {
    return null;
  }

  if (!ALLOWED_TAGS.has(tag)) {
    // Unwrap disallowed element, preserving sanitized children
    const frag = doc.createDocumentFragment();
    for (const child of Array.from(el.childNodes)) {
      const clean = sanitizeDomNode(child, doc);
      if (clean) frag.appendChild(clean);
    }
    return frag;
  }

  const out = doc.createElement(tag);

  if (tag === 'a') {
    const safeHref = sanitizeHref(el.getAttribute('href'));
    if (safeHref) {
      out.setAttribute('href', safeHref);
      out.setAttribute('target', '_blank');
      out.setAttribute('rel', 'noopener noreferrer');
    }
  } else if (tag === 'code') {
    const cls = el.getAttribute('class') ?? '';
    const match = /\b(language-[\w-]+)\b/.exec(cls);
    if (match) {
      out.setAttribute('class', match[1]);
    }
  } else if (tag === 'th' || tag === 'td') {
    const colspan = Number(el.getAttribute('colspan'));
    const rowspan = Number(el.getAttribute('rowspan'));
    if (Number.isInteger(colspan) && colspan > 1) out.setAttribute('colspan', String(colspan));
    if (Number.isInteger(rowspan) && rowspan > 1) out.setAttribute('rowspan', String(rowspan));
  }

  if (!VOID_TAGS.has(tag)) {
    for (const child of Array.from(el.childNodes)) {
      const clean = sanitizeDomNode(child, doc);
      if (clean) out.appendChild(clean);
    }
  }

  return out;
}

function sanitizeHtmlFallback(rawHtml: string): string {
  // Drop dangerous blocks including content
  let html = rawHtml;
  for (const tag of DROP_CONTENT_TAGS) {
    const blockRe = new RegExp(`<${tag}\\b[^>]*>[\\s\\S]*?<\\/${tag}>`, 'gi');
    html = html.replace(blockRe, '');
    const selfRe = new RegExp(`<${tag}\\b[^>]*\\/?>`, 'gi');
    html = html.replace(selfRe, '');
  }

  // Tokenize tags vs text
  const parts: string[] = [];
  const tagRe = /<\/?([a-zA-Z][a-zA-Z0-9]*)\b([^>]*)>/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;

  while ((match = tagRe.exec(html)) !== null) {
    if (match.index > lastIndex) {
      parts.push(html.slice(lastIndex, match.index));
    }
    const full = match[0];
    const isClosing = full.startsWith('</');
    const tag = match[1].toLowerCase();
    const rawAttrs = match[2] ?? '';

    if (!ALLOWED_TAGS.has(tag)) {
      lastIndex = tagRe.lastIndex;
      continue;
    }

    if (isClosing) {
      if (!VOID_TAGS.has(tag)) {
        parts.push(`</${tag}>`);
      }
      lastIndex = tagRe.lastIndex;
      continue;
    }

    if (VOID_TAGS.has(tag)) {
      parts.push(`<${tag}>`);
      lastIndex = tagRe.lastIndex;
      continue;
    }

    const attrs: string[] = [];
    if (tag === 'a') {
      const hrefMatch = /\bhref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>`]+))/i.exec(rawAttrs);
      const hrefVal = hrefMatch ? (hrefMatch[1] ?? hrefMatch[2] ?? hrefMatch[3] ?? '') : '';
      const safeHref = sanitizeHref(hrefVal);
      if (safeHref) {
        attrs.push(`href="${escapeHtmlAttr(safeHref)}"`);
        attrs.push('target="_blank"');
        attrs.push('rel="noopener noreferrer"');
      }
    } else if (tag === 'code') {
      const clsMatch = /\bclass\s*=\s*(?:"([^"]*)"|'([^']*)')/i.exec(rawAttrs);
      const clsVal = clsMatch ? (clsMatch[1] ?? clsMatch[2] ?? '') : '';
      const langMatch = /\b(language-[\w-]+)\b/.exec(clsVal);
      if (langMatch) {
        attrs.push(`class="${escapeHtmlAttr(langMatch[1])}"`);
      }
    } else if (tag === 'th' || tag === 'td') {
      const colspanMatch = /\bcolspan\s*=\s*"?(\d+)"?/i.exec(rawAttrs);
      const rowspanMatch = /\browspan\s*=\s*"?(\d+)"?/i.exec(rawAttrs);
      if (colspanMatch && Number(colspanMatch[1]) > 1) {
        attrs.push(`colspan="${Number(colspanMatch[1])}"`);
      }
      if (rowspanMatch && Number(rowspanMatch[1]) > 1) {
        attrs.push(`rowspan="${Number(rowspanMatch[1])}"`);
      }
    }

    parts.push(`<${tag}${attrs.length > 0 ? ` ${attrs.join(' ')}` : ''}>`);
    lastIndex = tagRe.lastIndex;
  }

  if (lastIndex < html.length) {
    parts.push(html.slice(lastIndex));
  }

  return parts.join('');
}

export function sanitizeHtml(rawHtml: string): string {
  if (!rawHtml) return '';
  if (typeof DOMParser !== 'undefined') {
    const parser = new DOMParser();
    const parsed = parser.parseFromString(rawHtml, 'text/html');
    const container = parsed.createElement('div');
    for (const child of Array.from(parsed.body.childNodes)) {
      const clean = sanitizeDomNode(child, parsed);
      if (clean) container.appendChild(clean);
    }
    return container.innerHTML;
  }
  return sanitizeHtmlFallback(rawHtml);
}

export function markdownToSafeHtml(md: string): string {
  if (!md) return '';
  const rendered = marked.parse(md, { async: false, gfm: true, breaks: true });
  const rawHtml = typeof rendered === 'string' ? rendered : escapeHtmlText(md);
  return sanitizeHtml(rawHtml).replace(/\n+(<\/code><\/pre>)/g, '$1');
}
