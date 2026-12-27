// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { buildMailDoc, plainToHtml } from './mailhtml';
import { cleanLink, splitQuote, toGmailHtml } from './outgoing';
import { avatarColor, listDate, participants, shortName } from './format';

describe('mail document', () => {
  const hostile = '<script>alert(1)</script><form action=x><input></form><iframe src=//e></iframe>' +
    '<img src="https://t/p.gif" width=1 height=1><img src="https://t/a.png" alt="Logo"><img src="/api/accounts"><a href="javascript:alert(1)" onclick="x()">j</a><a href="https://x.test">ok</a>';
  it('strips active content and blocks remote images', () => {
    const d = buildMailDoc(hostile, { theme: 'light' });
    expect(d.srcdoc).not.toMatch(/<script|<form|<iframe|<input|javascript:|onclick|https:\/\/t\//);
    expect(d.srcdoc).toMatch(/<img[^>]*alt="Logo"[^>]*data-noimg="quoted"/);
    expect(d.srcdoc).toContain("img-src 'self' data:\"");
    expect(d.srcdoc).toContain('rel="noopener noreferrer"');
    expect(d.srcdoc).not.toContain('/api/accounts');
  });
  const cached = `/api/image?k=${'a'.repeat(64)}`;
  it('shows images the server cached, never tracking pixels', () => {
    const d = buildMailDoc(`<img src="${cached}"><img src="/api/image?k=x"><img src="https://t/p.gif" width=1>` +
      `<div style='background:url("${cached}")'>b</div>`, { theme: 'light' });
    expect(d.srcdoc.split(cached).length - 1).toBe(2);
    expect(d.srcdoc).not.toMatch(/k=x|p\.gif/);
  });
  it('never fetches through CSS, srcset or hidden images', () => {
    const d = buildMailDoc('<style>.a{background:u\\72l(//t/1)}@import "//t/2";</style><table background="//t/3"><tr><td style="background:url(//t/4) red">x</td></tr></table>' +
      '<div style="background-image:image-set(\'//t/5\' 1x)">y</div><div style="display:none"><img src="//t/6"></div><img srcset="//t/7 2x">', { theme: 'light' });
    expect(d.srcdoc).not.toMatch(/(url|image-set)\(|@import|background="|src="(https?:)?\/\/|srcset/);
  });
  it('keeps the declared size of an image that is not loaded', () => {
    const k = 'b'.repeat(64);
    const html = `<a href="https://x.test"><img data-noimg="click" data-k="${k}" width="300" height="120"></a><img data-noimg="blocked" style="width:16px">`;
    const d = buildMailDoc(html, { theme: 'light' });
    const svg = [...d.srcdoc.matchAll(/data:image\/svg\+xml,([^"]+)/g)].map((m) => decodeURIComponent(m[1])).join("");
    expect(svg).toContain('width="300" height="120" viewBox="0 0 300 120"');
    expect(svg).toContain('>Click to load external image</text>');
    expect(svg).toContain('width="16" height="16"'); // tiny: no text, tooltip only
    expect(d.srcdoc).toContain('title="External image blocked"');
    expect(d.srcdoc).toContain('width="300" height="120"');
    const loaded = buildMailDoc(html, { theme: 'light', shown: (x) => x === k });
    expect(loaded.srcdoc).toContain(`src="/api/image?k=${k}"`);
  });
  it('folds the first quote unless the message starts with it', () => {
    expect(buildMailDoc('<div>hi</div><blockquote>q</blockquote>', { theme: 'light' }).hasQuote).toBe(true);
    expect(buildMailDoc('<blockquote>q</blockquote><div>hi</div>', { theme: 'light' }).hasQuote).toBe(false);
    expect(plainToHtml('yes\nOn Monday, A wrote:\n> q')).toContain('gmail_quote');
  });
});

describe('outgoing', () => {
  it('writes one div per line with Gmail list and quote styles', () => {
    expect(toGmailHtml('<p>a</p><p></p><ul><li><p>x</p></li></ul>'))
      .toBe('<div>a</div><div><br></div><ul style="margin-top:0;margin-bottom:0"><li style="margin-left:15px">x</li></ul>');
  });
  it('splits at the quote and rejoins losslessly', () => {
    const html = '<div>me</div><div class="gmail_quote"><table><tbody><tr><td>q</td></tr></tbody></table></div>';
    const { body, quote } = splitQuote(html);
    expect(body).toBe('<div>me</div>');
    expect(body + quote).toBe(html);
  });
  it('normalises links', () => {
    expect(cleanLink('example.com/a')).toBe('https://example.com/a');
    expect(cleanLink('a@b.co')).toBe('mailto:a@b.co');
    expect(cleanLink('javascript:alert(1)')).toBeNull();
  });
});

describe('format', () => {
  it('matches the native list formats', () => {
    const now = new Date(2026, 4, 20, 12);
    expect(listDate(+new Date(2026, 4, 20, 9, 5), now)).toBe('9:05 AM');
    expect(listDate(+new Date(2026, 4, 19), now)).toBe('Yesterday');
    expect(listDate(+new Date(2026, 4, 17), now)).toBe('Sunday');
    expect(listDate(+new Date(2026, 1, 12), now)).toBe('Feb 12');
    expect(listDate(+new Date(2025, 1, 2), now)).toBe('2/2/25');
    expect(participants('"Smith, Dan" <d@x>, Bruce W <b@x>')).toBe('Smith,, Bruce');
    expect(avatarColor('neil@personal.com')).toMatch(/^#/);
  });
  it('shortens recipient names like Gmail', () => {
    expect(shortName('Me Person <ME@x.com>', 'me@x.com')).toBe('me');
    expect(shortName('Alice Jones <a@x.com>', 'me@x.com')).toBe('Alice');
    expect(shortName('bob@x.com', 'me@x.com')).toBe('bob');
  });
});
