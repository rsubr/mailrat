import { useEditorState, type Editor } from '@tiptap/react';
import { openDialog, openMenu, message } from '../../ui-state';
import { Buttons, noFocus } from '../../components/ui';
import { cleanLink } from '../../lib/outgoing';
import { useState } from 'react';

const COLORS: [string, string][] = [['Default', ''], ['Black', '#000000'], ['Red', '#d32f2f'], ['Orange', '#ef6c00'], ['Green', '#2e7d32'], ['Blue', '#1565c0'], ['Purple', '#6a1b9a'], ['Gray', '#757575']];

function LinkForm({ editor, close }: { editor: Editor; close: () => void }) {
  const [url, setUrl] = useState<string>(editor.getAttributes('link').href ?? '');
  const apply = (e: React.FormEvent) => {
    e.preventDefault();
    const href = cleanLink(url);
    if (href === null) return message('Link', 'Only http, https and mailto links are supported.');
    close();
    const chain = () => editor.chain().focus().extendMarkRange('link');
    if (!href) chain().unsetLink().run();
    else if (editor.state.selection.empty && !editor.isActive('link')) {
      editor.chain().focus().insertContent({ type: 'text', text: href, marks: [{ type: 'link', attrs: { href } }] }).run();
    } else chain().setLink({ href }).run();
  };
  return (
    <form className="dialog-form" onSubmit={apply}>
      <label>URL<input type="text" autoFocus placeholder="https://example.com (empty removes the link)" value={url} onChange={(e) => setUrl(e.target.value)} /></label>
      <Buttons>
        <button type="button" className="btn" onClick={close}>Cancel</button>
        <button type="submit" className="btn primary">Apply</button>
      </Buttons>
    </form>
  );
}
export const editLink = (editor: Editor) => openDialog({ title: 'Link', width: 440, render: (close) => <LinkForm editor={editor} close={close} /> });

export function FormatBar({ editor }: { editor: Editor }) {
  const s = useEditorState({
    editor,
    selector: ({ editor }) => ({
      undo: editor.can().undo(), redo: editor.can().redo(),
      bold: editor.isActive('bold'), italic: editor.isActive('italic'), underline: editor.isActive('underline'), strike: editor.isActive('strike'),
      color: (editor.getAttributes('textStyle').color as string) ?? '', size: (editor.getAttributes('textStyle').fontSize as string) ?? '',
      heading: [1, 2, 3].find((level) => editor.isActive('heading', { level })) ?? 0,
      link: editor.isActive('link'), bullet: editor.isActive('bulletList'), ordered: editor.isActive('orderedList'), quote: editor.isActive('blockquote'),
    }),
  });
  const chain = () => editor.chain().focus();
  const btn = (label: React.ReactNode, tip: string, active: boolean, run: (e: React.MouseEvent<HTMLButtonElement>) => void, disabled = false) => (
    <button type="button" className={'fbtn' + (active ? ' active' : '')} aria-label={tip} aria-pressed={active} disabled={disabled}
      tabIndex={-1} onMouseDown={noFocus} onClick={run}>{label}</button>
  );
  return (
    <div className="formatbar" role="toolbar">
      {btn('↶', 'Undo', false, () => chain().undo().run(), !s.undo)}
      {btn('↷', 'Redo', false, () => chain().redo().run(), !s.redo)}
      {btn(<b>B</b>, 'Bold', s.bold, () => chain().toggleBold().run())}
      {btn(<i>I</i>, 'Italic', s.italic, () => chain().toggleItalic().run())}
      {btn(<u>U</u>, 'Underline', s.underline, () => chain().toggleUnderline().run())}
      {btn(<s>S</s>, 'Strikethrough', s.strike, () => chain().toggleStrike().run())}
      {btn('Color', 'Color', !!s.color, (e) => openMenu(e.currentTarget, COLORS.map(([label, c]) => ({
        label, swatch: c || undefined, checked: s.color === c, onClick: () => (c ? chain().setColor(c).run() : chain().unsetColor().run()),
      }))))}
      <select aria-label="Size" tabIndex={-1} value={s.size} onChange={(e) => (e.target.value ? chain().setFontSize(e.target.value).run() : chain().unsetFontSize().run())}>
        <option value="" hidden>Size</option>
        <option value="11px">Small</option><option value="">Normal</option><option value="18px">Large</option><option value="28px">Huge</option>
      </select>
      <select aria-label="Paragraph style" tabIndex={-1} value={s.heading} onChange={(e) => {
        const level = +e.target.value as 0 | 1 | 2 | 3;
        level ? chain().setHeading({ level }).run() : chain().setParagraph().run();
      }}>
        <option value={0}>Text</option><option value={1}>Heading 1</option><option value={2}>Heading 2</option><option value={3}>Heading 3</option>
      </select>
      {btn('Link', 'Link', s.link, () => editLink(editor))}
      {btn('• List', 'Bulleted list', s.bullet, () => chain().toggleBulletList().run())}
      {btn('1. List', 'Numbered list', s.ordered, () => chain().toggleOrderedList().run())}
      {btn('Quote', 'Quote', s.quote, () => chain().toggleBlockquote().run())}
      {btn('Clear', 'Clear formatting', false, () => {
        const chained = chain();
        for (const m of ['bold', 'italic', 'underline', 'strike', 'code', 'textStyle']) chained.unsetMark(m);
        chained.run();
      })}
    </div>
  );
}
