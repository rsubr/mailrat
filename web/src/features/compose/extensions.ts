import { Extension, Node, mergeAttributes } from '@tiptap/core';
import StarterKit from '@tiptap/starter-kit';
import { Color, FontSize, FontFamily, TextStyle } from '@tiptap/extension-text-style';
import Image from '@tiptap/extension-image';
import { TableKit } from '@tiptap/extension-table';
import { isMac } from '../../lib/platform';

/** Keeps the signature in its own div.gmail_signature so From can swap it. */
export const Signature = Node.create({
  name: 'signature',
  group: 'block',
  content: 'block+',
  defining: true,
  parseHTML: () => [{ tag: 'div.gmail_signature', priority: 100 }],
  renderHTML: ({ HTMLAttributes }) => ['div', mergeAttributes(HTMLAttributes, { class: 'gmail_signature' }), 0],
});

/** On macOS the editor also accepts Ctrl+B / I / U. */
const MacCtrl = Extension.create({
  name: 'macCtrl',
  addKeyboardShortcuts() {
    if (!isMac) return {} as Record<string, () => boolean>;
    return {
      'Ctrl-b': () => this.editor.commands.toggleBold(),
      'Ctrl-i': () => this.editor.commands.toggleItalic(),
      'Ctrl-u': () => this.editor.commands.toggleUnderline(),
    };
  },
});

export const extensions = [
  StarterKit.configure({
    heading: { levels: [1, 2, 3] },
    link: { openOnClick: false, autolink: false, linkOnPaste: true },
    trailingNode: false,
    undoRedo: { depth: 200 },
  }),
  TextStyle, Color, FontSize, FontFamily,
  Image.configure({ inline: true, allowBase64: true }),
  TableKit,
  Signature,
  MacCtrl,
];
