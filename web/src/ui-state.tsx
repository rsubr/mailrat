// Transient UI layers: dialogs, menus and in-app windows.
import type { ReactNode } from 'react';
import { createStore } from './lib/store';
import type { Outbound } from './api/types';

export interface MenuItem { label?: string; onClick?: () => void; disabled?: boolean; checked?: boolean; separator?: boolean; swatch?: string }
export interface DialogSpec { id: number; title: string; width?: number; height?: number; render: (close: () => void) => ReactNode; onClose?: () => void }
export interface ComposeSpec { key: string; draft: Partial<Outbound>; messageId?: string }

interface UIState {
  dialogs: DialogSpec[];
  menu: { x: number; y: number; items: MenuItem[] } | null;
  composes: ComposeSpec[];
  settings: boolean;
  contacts: { accountId: string; title: string } | null;
  windowOrder: string[];
}
export const ui = createStore<UIState>({ dialogs: [], menu: null, composes: [], settings: false, contacts: null, windowOrder: [] });

let nextId = 1;
export function openDialog(spec: Omit<DialogSpec, 'id'>): number {
  const id = nextId++;
  ui.set((s) => ({ dialogs: [...s.dialogs, { ...spec, id }], menu: null }));
  return id;
}
export function closeDialog(id: number) {
  const d = ui.get().dialogs.find((x) => x.id === id);
  if (!d) return;
  ui.set((s) => ({ dialogs: s.dialogs.filter((x) => x.id !== id) }));
  d.onClose?.();
  restoreFocus();
}
export function openMenu(at: Element | { x: number; y: number }, items: MenuItem[]) {
  const p = at instanceof Element ? { x: at.getBoundingClientRect().left, y: at.getBoundingClientRect().bottom + 2 } : at;
  ui.set({ menu: { ...p, items } });
}
export const closeMenu = () => ui.set({ menu: null });
/** Esc: close the topmost menu or dialog; reports whether there was one. */
export function closeTopModal(): boolean {
  const { menu, dialogs } = ui.get();
  if (menu) { closeMenu(); return true; }
  if (dialogs.length) { closeDialog(dialogs[dialogs.length - 1].id); return true; }
  return false;
}
export const modalOpen = () => !!ui.get().menu || ui.get().dialogs.length > 0;

export function raiseWindow(id: string) {
  const o = ui.get().windowOrder;
  if (o[o.length - 1] !== id) ui.set({ windowOrder: [...o.filter((x) => x !== id), id] });
}
export function focusWindow(id: string) {
  raiseWindow(id);
  const el = document.querySelector<HTMLElement>(`[data-win="${CSS.escape(id)}"]`);
  if (el && !el.contains(document.activeElement)) el.focus(); // keep an autofocused field
}
/** After a dialog closes, give focus back to the topmost window it may have covered. */
function restoreFocus() {
  requestAnimationFrame(() => {
    if (document.activeElement !== document.body) return;
    const top = ui.get().windowOrder.at(-1);
    if (top) document.querySelector<HTMLElement>(`[data-win="${CSS.escape(top)}"]`)?.focus();
  });
}

export const message = (title: string, text: string) =>
  openDialog({
    title,
    render: (close) => (
      <>
        <div className="dialog-text">{text}</div>
        <div className="dialog-buttons"><button type="button" className="btn primary" onClick={close}>OK</button></div>
      </>
    ),
  });
export const showError = (e: unknown) => message('Error', e instanceof Error ? e.message : String(e));

export function confirmDialog(title: string, text: string, onYes: () => void) {
  openDialog({
    title,
    render: (close) => (
      <>
        <div className="dialog-text">{text}</div>
        <div className="dialog-buttons">
          <button type="button" className="btn" onClick={close}>No</button>
          <button type="button" className="btn primary" onClick={() => { close(); onYes(); }}>Yes</button>
        </div>
      </>
    ),
  });
}
