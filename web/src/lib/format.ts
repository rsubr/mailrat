const DAY = 86400000;
const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const WEEKDAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
const pad = (n: number) => String(n).padStart(2, '0');
const clock = (d: Date, sp: string) => `${d.getHours() % 12 || 12}:${pad(d.getMinutes())}${sp}${d.getHours() < 12 ? 'AM' : 'PM'}`;
const monthDay = (d: Date) => `${MONTHS[d.getMonth()]} ${d.getDate()}`;
const daysAgo = (d: Date, now: Date) => Math.round((midnight(now) - midnight(d)) / DAY);

export function listDate(ms: number, now = new Date()): string {
  if (!ms) return '';
  const d = new Date(ms), days = daysAgo(d, now);
  if (days <= 0) return clock(d, ' ');
  if (days === 1) return 'Yesterday';
  if (days < 7) return WEEKDAYS[d.getDay()];
  if (d.getFullYear() === now.getFullYear()) return monthDay(d);
  return `${d.getMonth() + 1}/${d.getDate()}/${pad(d.getFullYear() % 100)}`;
}

export function messageDate(ms: number, now = new Date()): string {
  if (!ms) return '';
  const d = new Date(ms), days = daysAgo(d, now), at = ' at ' + clock(d, '');
  if (days <= 0) return 'Today' + at;
  if (days === 1) return 'Yesterday' + at;
  if (d.getFullYear() === now.getFullYear()) return monthDay(d) + at;
  return `${monthDay(d)}, ${d.getFullYear()}` + at;
}

/** Error log timestamp: "Jan 2 15:04:05". */
export function logDate(ms: number): string {
  const d = new Date(ms);
  return `${monthDay(d)} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/** Splits a header address list on commas outside quotes and angle brackets. */
export function splitAddrs(s: string): string[] {
  const out: string[] = [];
  let depth = 0, quoted = false, start = 0;
  for (let i = 0; i <= s.length; i++) {
    const c = s[i];
    if (c === '"') quoted = !quoted;
    else if (!quoted && c === '<') depth++;
    else if (!quoted && c === '>') depth--;
    if (i === s.length || (c === ',' && !quoted && depth <= 0)) {
      const p = s.slice(start, i).trim();
      if (p) out.push(p);
      start = i + 1;
    }
  }
  return out;
}

export function displayName(addr: string): string {
  addr = addr.trim();
  const i = addr.indexOf('<');
  if (i > 0) {
    const n = addr.slice(0, i).trim().replace(/^"+|"+$/g, '');
    if (n) return n;
  }
  return addr.replace(/^[<>]+|[<>]+$/g, '');
}

export const bareAddress = (a: string) => (/<([^<>]*)>\s*$/.exec(a)?.[1] ?? a).trim();

/** Gmail's short recipient name: "me", a first name, or the local part. */
export function shortName(addr: string, own: string): string {
  if (own && bareAddress(addr).toLowerCase() === own.toLowerCase()) return 'me';
  const n = displayName(addr);
  return n.includes('@') ? n.split('@')[0] : n.split(/\s+/)[0].replace(/,$/, '');
}

export function participants(s: string): string {
  let names = splitAddrs(s).map(displayName);
  if (names.length > 1) names = names.map((n) => n.split(/\s+/)[0]);
  return names.join(', ');
}

export function initials(s: string): string {
  const words = s.replace(/<[^>]+>/g, '').split(/\s+/).filter(Boolean);
  return words.slice(0, 2).map((w) => [...w.toUpperCase()][0]).join('') || '?';
}

const AVATARS = ['#0a84ff', '#30b050', '#ff9f0a', '#bf5af2', '#ff453a', '#64d2ff', '#ac8e68', '#ff375f'];
/** Same colour as ui.avatarColor: 64-bit wrapping hash. */
export function avatarColor(s: string): string {
  let h = 0n;
  for (const ch of s) h = BigInt.asIntN(64, BigInt(ch.codePointAt(0)!) + BigInt.asIntN(64, h << 5n) - h);
  if (h < 0n) h = BigInt.asIntN(64, -h);
  return AVATARS[Math.abs(Number(h % 8n))];
}

export function humanSize(n: number): string {
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + ' MB';
  if (n >= 1 << 10) return Math.floor(n / 1024) + ' KB';
  return n + ' B';
}

export const escapeHtml = (s: string) =>
  s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&#34;', "'": '&#39;' })[c]!);

/** Black or white text for a label colour without its own text colour. */
export function contrastText(bg: string): string {
  const m = /^#([0-9a-f]{6})$/i.exec(bg);
  if (!m) return '#2b2b2b';
  const n = parseInt(m[1], 16);
  const lum = 0.299 * (n >> 16) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255);
  return lum > 140 ? '#2b2b2b' : '#ffffff';
}
