import { createStore } from '../lib/store';

export const toasts = createStore<{ text: string }>({ text: '' });
let timer = 0;
/** "Message sent": an in-app notice, plus an OS notification where the browser allows one. */
export function toast(text: string) {
  clearTimeout(timer);
  toasts.set({ text });
  timer = window.setTimeout(() => toasts.set({ text: '' }), 4000);
  if (typeof Notification !== 'undefined' && Notification.permission === 'granted') new Notification('mailrat', { body: text });
}
