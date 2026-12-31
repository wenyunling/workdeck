import { describe, expect, it } from 'vitest';
import type { JSONContent } from '@tiptap/react';
import {
  adfToTiptap,
  looksLikeMarkdown,
  markdownToSafeHtml,
  tiptapToAdf,
} from '../src/shared/adf';

describe('adf converter', () => {
  it('round-trips headings, lists, marks, links, code blocks, hr, blockquote, and tables', () => {
    const doc: JSONContent = {
      type: 'doc',
      content: [
        { type: 'heading', attrs: { level: 2 }, content: [{ type: 'text', text: '排查结论' }] },
        {
          type: 'paragraph',
          content: [
            { type: 'text', text: '发现 ' },
            { type: 'text', text: '关键问题', marks: [{ type: 'bold' }] },
            { type: 'text', text: '，详见 ' },
            {
              type: 'text',
              text: '文档',
              marks: [{ type: 'link', attrs: { href: 'https://example.com/doc' } }],
            },
            { type: 'text', text: ' 和 ' },
            { type: 'text', text: 'retry()', marks: [{ type: 'code' }] },
          ],
        },
        {
          type: 'bulletList',
          content: [
            {
              type: 'listItem',
              content: [{ type: 'paragraph', content: [{ type: 'text', text: '步骤一' }] }],
            },
          ],
        },
        {
          type: 'codeBlock',
          attrs: { language: 'ts' },
          content: [{ type: 'text', text: 'console.log(1);' }],
        },
        { type: 'horizontalRule' },
        {
          type: 'blockquote',
          content: [{ type: 'paragraph', content: [{ type: 'text', text: '注意回滚方案' }] }],
        },
        {
          type: 'table',
          content: [
            {
              type: 'tableRow',
              content: [
                {
                  type: 'tableHeader',
                  content: [{ type: 'paragraph', content: [{ type: 'text', text: '项目' }] }],
                },
                {
                  type: 'tableHeader',
                  content: [{ type: 'paragraph', content: [{ type: 'text', text: '状态' }] }],
                },
              ],
            },
            {
              type: 'tableRow',
              content: [
                {
                  type: 'tableCell',
                  content: [{ type: 'paragraph', content: [{ type: 'text', text: 'API' }] }],
                },
                {
                  type: 'tableCell',
                  content: [{ type: 'paragraph', content: [{ type: 'text', text: '完成' }] }],
                },
              ],
            },
          ],
        },
      ],
    };

    const adf = tiptapToAdf(doc);
    expect(adf.version).toBe(1);
    expect(adf.type).toBe('doc');
    expect(adf.content[1].content?.[1].marks).toEqual([{ type: 'strong' }]);
    expect(adf.content[4]).toEqual({ type: 'rule' });

    const back = adfToTiptap(adf);
    expect(back).toEqual(doc);
  });

  it('prunes empty text nodes and returns empty content for blank docs', () => {
    const withEmptyText: JSONContent = {
      type: 'doc',
      content: [
        {
          type: 'paragraph',
          content: [
            { type: 'text', text: '' },
            { type: 'text', text: '保留内容' },
            { type: 'text', text: '', marks: [{ type: 'bold' }] },
          ],
        },
      ],
    };
    const adf = tiptapToAdf(withEmptyText);
    expect(adf.content[0].content).toEqual([{ type: 'text', text: '保留内容' }]);

    const blank = tiptapToAdf({
      type: 'doc',
      content: [{ type: 'paragraph', content: [{ type: 'text', text: '   ' }] }],
    });
    expect(blank).toEqual({ version: 1, type: 'doc', content: [] });
  });

  it('maps mentions, emoji, cards, and media nodes gracefully', () => {
    const rawAdf = {
      version: 1,
      type: 'doc',
      content: [
        {
          type: 'paragraph',
          content: [
            { type: 'mention', attrs: { text: '@Alice' } },
            { type: 'text', text: ' ' },
            { type: 'emoji', attrs: { text: 'OK' } },
            { type: 'text', text: ' ' },
            { type: 'inlineCard', attrs: { url: 'https://jira.example.com/browse/TMP-1' } },
          ],
        },
        {
          type: 'mediaSingle',
          content: [{ type: 'media', attrs: { id: 'abc', type: 'file' } }],
        },
      ],
    };

    const tiptap = adfToTiptap(rawAdf, { abc: '/api/issues/TMP-1/attachments/10/content' });
    expect(tiptap.content?.[0].content?.[0]).toEqual({ type: 'text', text: '@Alice' });
    expect(tiptap.content?.[0].content?.[2]).toEqual({ type: 'text', text: 'OK' });
    expect(tiptap.content?.[0].content?.[4]).toEqual({
      type: 'text',
      text: 'https://jira.example.com/browse/TMP-1',
      marks: [{ type: 'link', attrs: { href: 'https://jira.example.com/browse/TMP-1' } }],
    });
    expect(tiptap.content?.[1]).toEqual({
      type: 'jiraImage',
      attrs: {
        mediaId: 'abc',
        src: '/api/issues/TMP-1/attachments/10/content',
        alt: '图片',
        collection: '',
        width: null,
        height: null,
      },
    });
  });

  it('round-trips image-only docs via jiraImage <-> mediaSingle', () => {
    const imgDoc: JSONContent = {
      type: 'doc',
      content: [
        {
          type: 'jiraImage',
          attrs: {
            mediaId: '4f190a82-945d-4be6-cb21-9a815fb7f100',
            src: '/api/issues/CORE-1/attachments/55/content',
            alt: 'shot.png',
            collection: '',
            width: 800,
            height: 600,
          },
        },
      ],
    };
    const adf = tiptapToAdf(imgDoc);
    expect(adf).toEqual({
      version: 1,
      type: 'doc',
      content: [
        {
          type: 'mediaSingle',
          attrs: { layout: 'center' },
          content: [
            {
              type: 'media',
              attrs: {
                id: '4f190a82-945d-4be6-cb21-9a815fb7f100',
                type: 'file',
                collection: '',
                alt: 'shot.png',
                width: 800,
                height: 600,
              },
            },
          ],
        },
      ],
    });
    const back = adfToTiptap(adf, {
      '4f190a82-945d-4be6-cb21-9a815fb7f100': '/api/issues/CORE-1/attachments/55/content',
    });
    expect(back).toEqual(imgDoc);
  });

  it('detects common markdown patterns accurately', () => {
    expect(looksLikeMarkdown('## 标题')).toBe(true);
    expect(looksLikeMarkdown('这里有 **加粗** 文本')).toBe(true);
    expect(looksLikeMarkdown('调用 `fetchData()`')).toBe(true);
    expect(looksLikeMarkdown('```ts\nconst a = 1;\n```')).toBe(true);
    expect(looksLikeMarkdown('- 列表项')).toBe(true);
    expect(looksLikeMarkdown('1. 有序项')).toBe(true);
    expect(looksLikeMarkdown('> 引用')).toBe(true);
    expect(looksLikeMarkdown('[文档](https://example.com)')).toBe(true);
    expect(looksLikeMarkdown('| A | B |')).toBe(true);
    expect(looksLikeMarkdown('---')).toBe(true);

    expect(looksLikeMarkdown('普通的一段说明文字')).toBe(false);
    expect(looksLikeMarkdown('')).toBe(false);
  });

  it('converts markdown to safe sanitized html', () => {
    const html = markdownToSafeHtml(
      [
        '## 标题',
        '',
        '- **加粗**',
        '- <script>alert(1)</script>文本',
        '- [safe](https://example.com)',
        '- <a href="javascript:alert(2)" onclick="alert(3)">bad</a>',
      ].join('\n'),
    );
    expect(html).toContain('<h2>标题</h2>');
    expect(html).toContain('<strong>加粗</strong>');
    expect(html).toContain('href="https://example.com"');
    expect(html).not.toContain('<script');
    expect(html).not.toContain('alert(1)');
    expect(html).not.toContain('javascript:');
    expect(html).not.toContain('onclick');

    const codeHtml = markdownToSafeHtml('```go\nreturn nil\n```');
    expect(codeHtml).toContain('return nil</code></pre>');
    expect(codeHtml).not.toContain('return nil\n</code>');
  });
});
