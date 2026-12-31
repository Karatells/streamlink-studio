/* Foreign text as safe HTML: links and emotes in chat messages, Markdown of release notes. */
import { esc, ic } from './core.js';

/* Endings that make a word without https:// a link. Other two-letter ones count only with a path (ab.cd/x),
   otherwise "well.it was" would become a link. */
const ZONES = new Set('com net org info biz pro tv gg live app dev io ai me co xyz site online store shop club link page wiki blog news media video stream games fun art tech cloud space world chat team ru рф su ua укр by kz de fr es pl cz uk eu us ca au nl se fi no jp kr cn br edu gov'.split(' '));
const BARE = /^(?:[\p{L}\d](?:[\p{L}\d-]*[\p{L}\d])?\.)+(\p{L}{2,24})(?::\d{2,5})?(?:[/?#].*)?$/u;

/* Marks after an address belong to the sentence; a bracket stays if it was opened inside: /wiki/Go_(game). */
const trimEnd = (s) => {
  for (;;) {
    const c = s.at(-1), open = { ')': '(', ']': '[', '}': '{' }[c];
    if (open ? s.split(c).length > s.split(open).length : /[.,!?:;'"»”’>*…]/.test(c || ' ')) s = s.slice(0, -1);
    else return s;
    if (!s) return s;
  }
};
const toUrl = (s) => { try { const u = new URL(s); return /^https?:$/.test(u.protocol) && u.hostname.includes('.') ? u : null; } catch { return null; } };

const findLink = (word) => {
  let at = word.search(/https?:\/\//i);
  if (at >= 0) { const raw = trimEnd(word.slice(at)); return { at, raw, url: toUrl(raw) }; }
  at = word.search(/[^("'«“‘[{<*]/);
  if (at < 0) return null;
  const raw = trimEnd(word.slice(at)), m = raw.match(BARE);
  if (!m) return null;
  const zone = m[1].toLowerCase();
  return ZONES.has(zone) || /^www\./i.test(raw) || (zone.length === 2 && raw.includes('/')) ? { at, raw, url: toUrl('https://' + raw) } : null;
};

/* Emotes of Twitch in a message, name -> id: "25:0-4,12-16/1902:6-10" are places in the text, in characters. */
export const twitchEmotes = (text, places) => {
  const c = Array.from(text), out = new Map();
  for (const e of places.split('/')) {
    const m = e.match(/^(\w+):(\d+)-(\d+)/), name = m && c.slice(+m[2], +m[3] + 1).join('');
    if (name && !/\s/.test(name)) out.set(name, 'twitch/' + m[1]);
  }
  return out;
};

/* A link becomes a small button with its site; the whole address is in the tooltip. */
export const chatText = (s, emote = () => '', links = true) => s.split(/(\s+)/).map((word) => {
  const pic = word && emote(word);
  if (pic) return `<img class="em" src="api/emote/${esc(pic)}" alt="${esc(word)}" title="${esc(word)}" decoding="sync">`;
  const l = links && word.includes('.') && findLink(word);
  if (!l || !l.url) return esc(word);
  return `${esc(word.slice(0, l.at))}<a class="lk" href="${esc(l.url.href)}" title="${esc(l.url.href)}" target="_blank" rel="noopener noreferrer">${ic('link', 14)}<span>${esc(l.url.hostname.replace(/^www\./, ''))}</span></a>${esc(word.slice(l.at + l.raw.length))}`;
}).join('');

/* The part of Markdown that CHANGELOG.md uses. */
const inline = (s) => esc(s).split(/(`[^`]+`)/).map((x) => (/^`.+`$/.test(x) ? `<code>${x.slice(1, -1)}</code>` : x
  .replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, '<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>')
  .replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>').replace(/\*([^*\s][^*]*)\*/g, '<em>$1</em>'))).join('');
export function markdown(src) {
  let out = '', list = false;
  for (const line of src.replace(/\r/g, '').split('\n')) {
    const li = line.match(/^\s*[-*] (.*)/), h = line.match(/^#+ (.*)/);
    if (!!li !== list && (li || line.trim())) { out += li ? '<ul>' : '</ul>'; list = !!li; }
    if (li) out += `<li>${inline(li[1])}</li>`;
    else if (h) out += `<h3>${inline(h[1])}</h3>`;
    else if (line.trim()) out += `<p>${inline(line)}</p>`;
  }
  return out + (list ? '</ul>' : '');
}
