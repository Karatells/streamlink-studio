/* Shared by every screen: formatting, requests, translations, theme, dialogs, forms. */
import { languages, defaultLanguage } from '../languages.config.js';

export const $ = (s, r = document) => r.querySelector(s);
export const $$ = (s, r = document) => [...r.querySelectorAll(s)];
export const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
export const enc = encodeURIComponent;
export const encPath = (p) => p.split('/').map(enc).join('/');

/* --------------------------------------------------------------- i18n */
let dict = {}, fallback = {};
export let lang = defaultLanguage;
async function loadLocale(code) {
  try { const r = await fetch(`locales/${code}.json`); return r.ok ? await r.json() : {}; } catch { return {}; }
}
export function t(key, vars) {
  let s = dict[key] ?? fallback[key] ?? key;
  if (vars) s = s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? vars[k] : m));
  return s;
}
export const te = (key, vars) => esc(t(key, vars));
function detectLang() {
  const saved = localStorage.getItem('lang');
  if (saved && languages.some((l) => l.code === saved)) return saved;
  const nav = (navigator.language || '').toLowerCase().split('-')[0];
  return languages.some((l) => l.code === nav) ? nav : defaultLanguage;
}
export async function setLang(code) {
  lang = code || detectLang();
  if (code) localStorage.setItem('lang', code);
  document.documentElement.lang = lang;
  if (!Object.keys(fallback).length) fallback = await loadLocale(defaultLanguage);
  dict = lang === defaultLanguage ? fallback : await loadLocale(lang);
}

/* --------------------------------------------------------- formatting */
const num = (n, d) => n.toLocaleString(lang, { maximumFractionDigits: d, minimumFractionDigits: 0 });
export function fmtSize(b) {
  if (b >= 1e12) return num(b / 1e12, 2) + ' ' + t('u_tb');
  if (b >= 1e9) return num(b / 1e9, 1) + ' ' + t('u_gb');
  if (b >= 1e6) return num(b / 1e6, 0) + ' ' + t('u_mb');
  return num(Math.ceil(b / 1e3), 0) + ' ' + t('u_kb');
}
const two = (n) => String(n).padStart(2, '0');
export function fmtClock(sec) { // H:MM:SS
  sec = Math.max(0, Math.floor(sec || 0));
  return `${Math.floor(sec / 3600)}:${two(Math.floor(sec / 60) % 60)}:${two(sec % 60)}`;
}
export function fmtTime(sec) { // HH:MM:SS.mmm
  const ms = Math.round(Math.max(0, sec || 0) * 1000);
  return `${two(Math.floor(ms / 3600000))}:${two(Math.floor(ms / 60000) % 60)}:${two(Math.floor(ms / 1000) % 60)}.${String(ms % 1000).padStart(3, '0')}`;
}
export function parseTime(str) { // "HH:MM:SS.ms" | "MM:SS" | "SS.ms"
  const parts = String(str).trim().replace(',', '.').split(':').map(Number);
  if (parts.some((n) => Number.isNaN(n))) return NaN;
  return parts.reduce((acc, n) => acc * 60 + n, 0);
}
export const ymd = (d) => `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
export const fmtHM = (d) => new Date(d).toLocaleTimeString(lang, { hour: '2-digit', minute: '2-digit' });
export function dayLabel(d) {
  d = new Date(d);
  const now = new Date();
  if (ymd(d) === ymd(now)) return t('rec_today');
  if (ymd(d) === ymd(new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1))) return t('rec_yesterday');
  const opt = { day: 'numeric', month: 'long' };
  if (d.getFullYear() !== now.getFullYear()) opt.year = 'numeric';
  return d.toLocaleDateString(lang, opt);
}
export const fmtWhen = (d) => `${dayLabel(d)}, ${fmtHM(d)}`;
export const daysLeft = (d) => Math.max(0, Math.ceil((new Date(d) - Date.now()) / 864e5));
export function fmtSpan(sec) {
  const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
  return d ? t('st_uptime_d', { d, h }) : h ? t('st_uptime_h', { h, m }) : t('st_uptime_m', { m });
}

/* ----------------------------------------------------------- requests */
export async function api(method, path, body, raw) {
  const opt = { method, headers: {} };
  if (body !== undefined) {
    opt.body = raw ? body : JSON.stringify(body);
    opt.headers['Content-Type'] = raw ? 'text/plain' : 'application/json';
  }
  const r = await fetch('api' + path, opt);
  if (r.status === 401) { location.href = 'login.html'; throw new Error('unauthorized'); }
  if (r.status === 204) return null;
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || r.statusText);
  return data;
}

/* toast(text), toast(text, true) for errors, { href } or { label, act } for a button */
export function toast(msg, isErr, opt = {}) {
  const el = document.createElement('div');
  el.className = 'toast' + (isErr ? ' err' : '');
  el.innerHTML = `<span></span>${opt.label ? `<button type="button">${esc(opt.label)}</button>` : ''}`;
  el.firstChild.textContent = msg;
  if (opt.label) {
    $('button', el).onclick = async () => {
      el.remove();
      if (opt.href) location.hash = opt.href;
      else try { await opt.act(); } catch (e) { toast(e.message, true); }
    };
  }
  const box = $('#toasts');
  const top = $$('dialog[open]').pop(); // a modal dialog covers everything outside it
  (top || document.body).append(box);
  box.append(el);
  while (box.children.length > 3) box.firstChild.remove();
  setTimeout(() => el.remove(), isErr || opt.label ? 8000 : 3500);
}
export const guard = (fn) => async (...a) => { try { return await fn(...a); } catch (e) { toast(e.message, true); } };

/* -------------------------------------------------------------- icons */
const I = {
  play: 'M7 4 L20 12 L7 20 Z', pin: 'M6 3 H18 V21 L12 16 L6 21 Z', star: 'M13 2 L4 14 H11 L10 22 L20 9 H13 Z', chat: 'M4 4 H20 V16 H9 L4 20 Z',
  cut: 'M6 9 a3 3 0 1 0 0 -6 a3 3 0 0 0 0 6 M6 21 a3 3 0 1 0 0 -6 a3 3 0 0 0 0 6 M20 4 L8.1 15.9 M14.5 14.5 L20 20 M8.1 8.1 L12 12',
  zip: 'M4 9 H9 V4 M20 9 H15 V4 M4 15 H9 V20 M20 15 H15 V20', mp4: 'M4 12 H18 M13 6 L19 12 L13 18', down: 'M12 3 V15 M7 10 L12 15 L17 10 M4 20 H20',
  up: 'M12 16 V4 M7 9 L12 4 L17 9 M4 20 H20', edit: 'M4 20 H8 L19 9 L15 5 L4 16 Z', folder: 'M3 6 H9 L11 8 H21 V19 H3 Z', copy: 'M9 9 H20 V20 H9 Z M5 15 H4 V4 H15 V5',
  bin: 'M4 7 H20 M9 7 V4 H15 V7 M6 7 L7 21 H17 L18 7', x: 'M6 6 L18 18 M18 6 L6 18', search: 'M10.5 17 a6.5 6.5 0 1 0 0 -13 a6.5 6.5 0 0 0 0 13 M15.5 15.5 L21 21',
  filt: 'M4 6 H20 M7 12 H17 M10 18 H14', merge: 'M5 4 V8 L12 13 V21 M19 4 V8 L12 13', check: 'M5 12 L10 17 L19 7', tv: 'M3 6 H21 V18 H3 Z M8 22 H16',
  gear: 'M4 7 H14 M18 7 H20 M16 5 V9 M4 17 H6 M10 17 H20 M8 15 V19', act: 'M3 12 H8 L11 4 L14 20 L16 12 H21', back: 'M15 5 L8 12 L15 19', stop: 'M6 6 H18 V18 H6 Z',
  plus: 'M12 5 V19 M5 12 H19', key: 'M14 10 a5 5 0 1 0 -3 3 L13 15 H16 V18 H19 V21 H22 V18 Z', undo: 'M4 9 H14 a5 5 0 0 1 0 10 H8 M8 5 L4 9 L8 13', warn: 'M12 4 L22 20 H2 Z M12 10 V14 M12 17 V17.1',
  file: 'M6 3 H14 L19 8 V21 H6 Z M14 3 V8 H19', disk: 'M4 5 H20 V19 H4 Z M4 14 H20 M16 16.5 V16.6', out: 'M10 4 H4 V20 H10 M9 12 H20 M16 8 L20 12 L16 16', ext: 'M13 4 H20 V11 M20 4 L11 13 M18 14 V20 H4 V6 H10',
};
export const ic = (name, size = 18, cls = '') => `<svg class="ic ${cls}" viewBox="0 0 24 24" width="${size}" height="${size}" aria-hidden="true"><path d="${I[name]}"/></svg>`;
export const btn = (label, icon, attrs = '', cls = '') => `<button type="button" class="btn ${cls}" ${attrs}>${icon ? ic(icon) : ''}<span>${esc(label)}</span></button>`;
export const link = (label, icon, href, attrs = '', cls = '') => `<a class="btn ${cls}" href="${esc(href)}" ${attrs}>${icon ? ic(icon) : ''}<span>${esc(label)}</span></a>`;
export const iconBtn = (label, icon, attrs = '', cls = '') => `<button type="button" class="ibtn ${cls}" aria-label="${esc(label)}" title="${esc(label)}" ${attrs}>${ic(icon, 20)}</button>`;

/* Platform badges. Official logos are trademarked, so the default is a neutral monogram;
   a file <data>/icons/<platform>.svg|png|webp (e.g. twitch.svg) replaces it automatically. */
const HUE = { twitch: 265, youtube: 2, kick: 108, niconico: 30, tiktok: 335, facebook: 215, vimeo: 195, dailymotion: 220, trovo: 150, bilibili: 200, patreon: 12 };
const hash = (s) => { let h = 0; for (const c of s) h = (h * 31 + c.charCodeAt(0)) % 360; return h; };
export const platformName = (p) => ({ youtube: 'YouTube', tiktok: 'TikTok' }[p] || (p ? p.charAt(0).toUpperCase() + p.slice(1) : ''));
export function avatar(name, platform) {
  const n = String(platform || '').toLowerCase();
  const file = state.icons?.[n];
  if (file) return `<img class="ava" src="icons/${enc(file)}" alt="${esc(platformName(n))}">`;
  return `<span class="ava" style="--h:${HUE[n] ?? hash(name || n)}" aria-hidden="true">${esc([...(name || n || '?')][0].toUpperCase())}</span>`;
}

/* -------------------------------------------------------------- theme */
export const THEMES = ['dark', 'light', 'auto'];
export const theme = () => localStorage.getItem('theme') || 'dark';
export function applyTheme() {
  const dark = theme() === 'dark' || (theme() === 'auto' && matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.classList.toggle('dark', dark);
  const mt = $('meta[name=theme-color]');
  if (mt) mt.content = dark ? '#181b27' : '#ffffff';
}
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', applyTheme);

/* -------------------------------------------------------------- state */
export let state = { channels: [], active: [], jobs: [], counts: {}, update: { available: false } };
export let settings = {};
export const setState = (s) => { state = s; };
export const setSettings = (s) => { settings = s; };
export const saveSettings = async (b) => { settings = await api('PUT', '/settings', b); return settings; };
export let refresh = async () => {}; // set by app.js: reloads the state and the current screen
export const setRefresh = (f) => { refresh = f; };

/* ----------------------------------------------- unsaved form changes */
let pageDirty = null;
export function trackForm(root, extra) {
  const snap = () => JSON.stringify($$('input:not([type=file]):not([data-free]), select:not([data-free]), textarea', root)
    .map((el) => (el.type === 'checkbox' || el.type === 'radio' ? el.checked : el.value)));
  const before = snap();
  return () => root.isConnected && (snap() !== before || !!extra?.());
}
export const isDirty = () => !!pageDirty?.() || $$('dialog[open]').some((d) => d.dirty?.());
export const clearDirty = () => { pageDirty = null; };
export const mayLeave = () => !isDirty() || confirm(t('unsaved_confirm'));
window.addEventListener('beforeunload', (e) => { if (isDirty()) { e.preventDefault(); e.returnValue = ''; } });

/* Watches the form in root and shows the "unsaved changes" bar at its end.
   save() must reject on errors; reset() draws the form again. */
export function saveBar(root, save, reset, extra) {
  const bar = document.createElement('div');
  bar.className = 'savebar';
  bar.hidden = true;
  bar.innerHTML = `<span role="status">${te('sb_text')}</span>${btn(t('sb_undo'), '', 'data-u')}${btn(t('save'), '', 'data-s', 'primary')}`;
  root.append(bar);
  const dirty = trackForm(root, extra);
  const sync = () => { bar.hidden = !dirty(); };
  pageDirty = dirty;
  root.addEventListener('input', sync);
  root.addEventListener('change', sync);
  $('[data-u]', bar).onclick = () => { pageDirty = null; reset(); };
  const go = $('[data-s]', bar);
  go.onclick = guard(async () => {
    go.disabled = true;
    try { await save(); pageDirty = null; toast(t('saved')); reset(); } finally { go.disabled = false; }
  });
  return sync;
}

/* -------------------------------------------------------- form fields */
const hintHtml = (h) => (h ? `<small>${esc(h)}</small>` : '');
export const field = (label, id, value = '', { type = 'text', hint = '', ph = '', attrs = '' } = {}) =>
  `<label class="field"><b>${esc(label)}</b><input type="${type}" id="${id}" value="${esc(value)}" placeholder="${esc(ph)}" ${attrs} ${type === 'password' ? 'autocomplete="new-password"' : 'autocomplete="off"'}>${hintHtml(hint)}</label>`;
export const select = (label, id, opts, cur, hint = '', attrs = '') =>
  `<label class="field"><b>${esc(label)}</b><select id="${id}" ${attrs}>${opts.map(([v, l]) => `<option value="${esc(v)}" ${String(v) === String(cur) ? 'selected' : ''}>${esc(l)}</option>`).join('')}</select>${hintHtml(hint)}</label>`;
export const toggle = (label, attrs, on, hint = '') =>
  `<label class="tgl"><span><b>${esc(label)}</b>${hintHtml(hint)}</span><input type="checkbox" role="switch" ${attrs} ${on ? 'checked' : ''}></label>`;
export const pair = (...a) => `<div class="pair">${a.join('')}</div>`;
export const card = (title, ...body) => `<section class="card">${title ? `<h2>${esc(title)}</h2>` : ''}${body.join('')}</section>`;
export const bar = (pct, cls = '') => `<div class="bar ${cls}" role="progressbar" ${pct == null ? '' : `aria-valuenow="${Math.round(pct)}"`} aria-valuemin="0" aria-valuemax="100"><i style="width:${pct ?? 35}%"></i></div>`;
/* A stored secret is never sent to the browser: an empty field keeps it. */
export const secret = (label, id, has, hint, ph = '') => field(label, id, '', { type: 'password', hint, ph: has ? t('secret_set') : ph })
  + (has ? `<div class="row under">${btn(t('secret_clear'), 'bin', `data-clear="${id}"`, 'ghost danger')}</div>` : '');

/* ------------------------------------------------------------ dialogs */
/* openDialog({title, body, foot}) → the <dialog>; d.dirty may be a function, [data-x] closes. */
export function openDialog({ title, body, foot = '', cls = '', onClose }) {
  const d = document.createElement('dialog');
  d.className = cls;
  d.innerHTML = `<header><h2>${esc(title)}</h2>${iconBtn(t('close'), 'x', 'data-x')}</header><div class="dbody">${body}</div>${foot ? `<footer>${foot}</footer>` : ''}`;
  const tryClose = () => { if (!d.dirty?.() || confirm(t('unsaved_confirm'))) d.close(); };
  let down = false;
  d.addEventListener('mousedown', (e) => { down = e.target === d; });
  d.addEventListener('click', (e) => { if ((e.target === d && down) || e.target.closest('[data-x]')) tryClose(); });
  d.addEventListener('cancel', (e) => { e.preventDefault(); tryClose(); });
  d.addEventListener('close', () => { if (d.contains($('#toasts'))) document.body.append($('#toasts')); d.remove(); onClose?.(); });
  document.body.append(d);
  d.showModal();
  return d;
}
export const closeDialogs = () => $$('dialog[open]').forEach((d) => d.close());

export const ask = (title, text, ok, danger = true) => new Promise((resolve) => {
  let yes = false;
  const d = openDialog({ title, body: `<p>${esc(text)}</p>`, foot: btn(t('cancel'), '', 'data-x') + btn(ok, '', 'data-ok', danger ? 'danger' : 'primary'), onClose: () => resolve(yes) });
  $('[data-ok]', d).onclick = () => { yes = true; d.close(); };
});

/* One line of text; onOk may throw, the dialog then stays open. */
export function askName(title, value, ok, onOk) {
  const d = openDialog({ title, body: `<form>${field(t('f_name'), 'dlg-name', value, { attrs: 'maxlength="240" required' })}</form>`, foot: btn(t('cancel'), '', 'data-x') + btn(ok, '', 'data-ok', 'primary') });
  const go = guard(async () => { const v = $('#dlg-name', d).value.trim(); if (!v) return; await onOk(v); d.close(); });
  $('[data-ok]', d).onclick = go;
  $('form', d).onsubmit = (e) => { e.preventDefault(); go(); };
  $('#dlg-name', d).select();
}

/* ----------------------------------------------------- preview strips */
/* One JPEG with 8 frames side by side, slid under the mouse. */
const FRAMES = 8;
export const thumb = (ref, icon = 'play') => `<span class="thumb" data-ref="${esc(ref)}">${ic(icon, 26)}</span>`;
const ready = new Map(); // ref -> url; keeps previews in place when a list is drawn again
const show = (el, url) => { el.style.backgroundImage = `url("${url}")`; el.classList.add('ready'); };
function loadThumb(el) {
  const img = new window.Image(), url = `api/thumb?ref=${enc(el.dataset.ref)}`;
  img.onload = () => { ready.set(el.dataset.ref, url); show(el, url); };
  img.src = url;
}
const io = new window.IntersectionObserver((es) => {
  for (const e of es) if (e.isIntersecting) { io.unobserve(e.target); loadThumb(e.target); }
}, { rootMargin: '300px' });
export const hydrateThumbs = (root) => $$('.thumb[data-ref]:not([data-h])', root).forEach((el) => {
  el.dataset.h = '1';
  if (ready.has(el.dataset.ref)) show(el, ready.get(el.dataset.ref)); else io.observe(el);
});
document.addEventListener('mousemove', (e) => {
  const box = e.target.closest?.('.scrub'), el = box && $('.thumb.ready', box);
  if (!el) return;
  const r = el.getBoundingClientRect();
  const i = Math.max(0, Math.min(FRAMES - 1, Math.floor(((e.clientX - r.left) / r.width) * FRAMES)));
  el.style.backgroundPosition = `${(i / (FRAMES - 1)) * 100}% 0`;
});
document.addEventListener('mouseout', (e) => {
  const box = e.target.closest?.('.scrub');
  if (box && !box.contains(e.relatedTarget)) { const el = $('.thumb.ready', box); if (el) el.style.backgroundPosition = '0 0'; }
});
