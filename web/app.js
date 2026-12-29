import { languages, defaultLanguage } from './languages.config.js';
import { registerSW, installState, promptInstall, onInstallChange, clearAppCache } from './pwa.js';

/* ------------------------------------------------------------ helpers */
const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const enc = encodeURIComponent;

function fmtSize(b) {
  if (b >= 1e9) return (b / 1e9).toFixed(2) + ' GB';
  if (b >= 1e6) return (b / 1e6).toFixed(1) + ' MB';
  if (b >= 1e3) return (b / 1e3).toFixed(0) + ' KB';
  return b + ' B';
}
function fmtDur(sec) {
  sec = Math.max(0, Math.floor(sec));
  const h = Math.floor(sec / 3600), m = Math.floor((sec % 3600) / 60), s = sec % 60;
  return [h, m, s].map((n) => String(n).padStart(2, '0')).join(':');
}
function fmtTime(sec) { // HH:MM:SS.mmm
  sec = Math.max(0, sec || 0);
  const ms = Math.round((sec % 1) * 1000);
  const whole = Math.floor(sec) + (ms === 1000 ? 1 : 0);
  return fmtDur(whole) + '.' + String(ms === 1000 ? 0 : ms).padStart(3, '0');
}
function parseTime(str) { // "HH:MM:SS.ms" | "MM:SS" | "SS.ms"
  const parts = String(str).trim().split(':').map(Number);
  if (!parts.length || parts.some((n) => Number.isNaN(n))) return NaN;
  return parts.reduce((acc, n) => acc * 60 + n, 0);
}
function ymd(d) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

async function api(method, path, body, raw) {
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

function toast(msg, isErr, href) {
  const el = document.createElement('div');
  el.className = 'toast' + (isErr ? ' err' : '') + (href ? ' link' : '');
  el.textContent = msg;
  if (href) el.onclick = () => { location.hash = href; el.remove(); };
  $('#toasts').append(el);
  setTimeout(() => el.remove(), isErr ? 7000 : 3500);
}

/* Platform badges. Official logos are trademarked, so the default is a neutral monogram;
   a file <data>/icons/<platform>.svg|png|webp (e.g. twitch.svg) replaces it automatically. */
const PLATFORM_HUE = { twitch: 265, youtube: 2, kick: 108, niconico: 30, tiktok: 335, facebook: 215, vimeo: 195, dailymotion: 220, trovo: 150, bilibili: 200, patreon: 12 };
const PLATFORM_MONO = { twitch: 'Tw', youtube: 'YT', kick: 'K', niconico: 'Nn', tiktok: 'TT', facebook: 'Fb', patreon: 'Pa' };
function platformBadge(name, big) {
  const n = String(name || '').toLowerCase();
  if (!n) return '';
  const file = state.icons?.[n];
  if (file) return `<img class="pico${big ? ' lg' : ''}" src="icons/${encodeURIComponent(file)}" alt="${esc(n)}" title="${esc(n)}">`;
  let hue = PLATFORM_HUE[n];
  if (hue === undefined) { hue = 0; for (const ch of n) hue = (hue * 31 + ch.charCodeAt(0)) % 360; }
  const mono = PLATFORM_MONO[n] || (n.charAt(0).toUpperCase() + n.charAt(1));
  return `<span class="pbadge${big ? ' lg' : ''}" style="--h:${hue}" title="${esc(n)}" aria-label="${esc(n)}">${esc(mono)}</span>`;
}
const guard = (fn) => async (...a) => { try { return await fn(...a); } catch (e) { toast(e.message, true); } };

/* --------------------------------------------------------------- i18n */
let dict = {}, fallback = {}, lang = defaultLanguage;
async function loadLocale(code) {
  try { const r = await fetch(`locales/${code}.json`); return r.ok ? await r.json() : {}; } catch { return {}; }
}
function t(key, vars) {
  let s = dict[key] ?? fallback[key] ?? key;
  if (vars) s = s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? vars[k] : m));
  return s;
}
function detectLang() {
  const saved = localStorage.getItem('lang');
  if (saved && languages.some((l) => l.code === saved)) return saved;
  const nav = (navigator.language || '').toLowerCase().split('-')[0];
  return languages.some((l) => l.code === nav) ? nav : defaultLanguage;
}
async function setLang(code) {
  lang = code;
  localStorage.setItem('lang', code);
  document.documentElement.lang = code;
  dict = code === defaultLanguage ? fallback : await loadLocale(code);
  $('#lang').value = code;
  renderShell();
  route();
}

/* -------------------------------------------------------------- theme */
const THEMES = ['dark', 'light', 'auto'];
const THEME_ICON = { dark: '🌙', light: '☀️', auto: '🌓' };
function applyTheme() {
  const th = localStorage.getItem('theme') || 'dark';
  const dark = th === 'dark' || (th === 'auto' && matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.classList.toggle('dark', dark);
  $('#theme').textContent = THEME_ICON[th];
  $('#theme').title = t('theme_' + th);
  $('#logout').title = t('logout');
  $('#logout').setAttribute('aria-label', t('logout'));
  const mt = document.querySelector('meta[name=theme-color]');
  if (mt) mt.content = dark ? '#0f111a' : '#ffffff';
}
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', applyTheme);


/* ------------------------------------------------------- install banner */
function renderInstallBanner() {
  const bn = $('#install-banner');
  if (!bn) return;
  let dismissed = false;
  try { dismissed = localStorage.getItem('installDismissed') === '1'; } catch { /* ignore */ }
  const st = installState();
  bn.hidden = !(st.canInstall && !st.standalone && !dismissed);
  if (bn.hidden) return;
  bn.innerHTML = `<span>${esc(t('pwa_banner'))}</span><button class="btn sm primary" id="ib-go">${esc(t('pwa_install'))}</button><button class="btn sm" id="ib-no">${esc(t('pwa_dismiss'))}</button>`;
  $('#ib-go').onclick = async () => { await promptInstall(); renderInstallBanner(); };
  $('#ib-no').onclick = () => { try { localStorage.setItem('installDismissed', '1'); } catch { /* ignore */ } bn.hidden = true; };
}

/* -------------------------------------------------------------- state */
let state = { channels: [], active: [], jobs: [], counts: { channels: 0, recordings: 0, saved: 0 }, update: { available: false } };
let settings = {};
let recs = [];
let current = null; // current view object

function renderShell() {
  const names = {
    channels: [t('nav_channels'), state.counts.channels],
    recordings: [t('nav_recordings'), state.counts.recordings],
    saved: [t('nav_saved'), state.counts.saved || 0],
    settings: [t('nav_settings'), null],
  };
  const upd = state.update?.available;
  $$('#nav a').forEach((a) => {
    const [label, count] = names[a.dataset.route];
    // label and count are separate spans: on narrow screens the count always drops to its own line
    a.innerHTML = `<span class="nl">${esc(label)}</span>${count === null ? '' : ` <span class="nc">(${count})</span>`}`;
    if (a.dataset.route === 'settings' && upd) a.insertAdjacentHTML('beforeend', '<i class="dot"></i>');
  });
  const unread = state.notifications?.unread || 0;
  const badge = $('#bell-badge');
  if (badge) { badge.hidden = !unread; badge.textContent = unread > 99 ? '99+' : String(unread); }
  const bell = $('#bell');
  if (bell) { bell.title = t('nav_notifications'); bell.setAttribute('aria-label', t('nav_notifications')); bell.classList.toggle('active', location.hash.startsWith('#/notifications')); }
  const bn = $('#update-banner');
  if (bn) {
    bn.hidden = !upd || /^#\/settings\/updates/.test(location.hash);
    if (!bn.hidden) bn.innerHTML = `<span>⬆ ${esc(t('upd_banner', { version: state.update.version }))}</span> <a class="btn sm primary" href="#/settings/updates">${esc(t('upd_banner_view'))}</a>`;
  }
  applyTheme();
}

/* toasts for events that happened while the page was open */
let seenNote = null;
async function announceNew() {
  const last = state.notifications?.last_id ?? 0;
  if (seenNote === null) { seenNote = last; return; }
  if (last <= seenNote) return;
  const from = seenNote;
  seenNote = last;
  if (location.hash.startsWith('#/notifications')) return;
  try {
    const d = await api('GET', '/notifications');
    d.items.filter((n) => n.id > from && n.type !== 'job_started').slice(0, 3).reverse()
      .forEach((n) => toast(notifIcon(n) + ' ' + notifText(n), n.level === 'error', notifLink(n)));
  } catch { /* ignore */ }
}

async function refresh() {
  if (document.hidden) return;
  try {
    state = await api('GET', '/state');
    renderShell();
    announceNew();
    if (current?.update) await current.update();
  } catch { /* server temporarily unreachable */ }
}

/* -------------------------------------------------------------- modal */
let modalCleanup = null;

/* Unsaved changes: a form is dirty when its fields differ from what was rendered. */
let modalDirty = null, pageDirty = null; // () => boolean, set while an editable form is on screen
function trackForm(root, extra) {
  const snap = () => JSON.stringify($$('input:not([type=file]), select, textarea', root)
    .map((el) => (el.type === 'checkbox' || el.type === 'radio' ? el.checked : el.value)));
  const before = snap();
  return () => root.isConnected && (snap() !== before || !!extra?.());
}
const confirmDiscard = (...checks) => !checks.some((dirty) => dirty?.()) || confirm(t('unsaved_confirm'));
const dismissModal = () => { if (confirmDiscard(modalDirty)) closeModal(); };
window.addEventListener('beforeunload', (e) => { if (modalDirty?.() || pageDirty?.()) { e.preventDefault(); e.returnValue = ''; } });

function openModal({ title, body, footer, wide, onClose }) {
  closeModal();
  const root = $('#modal-root');
  root.innerHTML = `<div class="overlay"><div class="modal${wide ? ' wide' : ''}" role="dialog" aria-modal="true">
    <header><span>${esc(title)}</span><button class="btn sm" data-close>✕</button></header>
    <div class="body">${body}</div><footer>${footer || ''}</footer></div></div>`;
  const overlay = $('.overlay', root);
  let downOnOverlay = false;
  overlay.addEventListener('mousedown', (e) => (downOnOverlay = e.target === overlay));
  overlay.addEventListener('click', (e) => { if (e.target === overlay && downOnOverlay) dismissModal(); });
  $$('[data-close]', root).forEach((b) => b.addEventListener('click', dismissModal));
  modalCleanup = onClose || null;
  return $('.modal', root);
}
function closeModal() {
  if (modalCleanup) { try { modalCleanup(); } catch { /* ignore */ } modalCleanup = null; }
  modalDirty = null;
  $('#modal-root').innerHTML = '';
}
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') dismissModal(); });

/* ------------------------------------------------------ channels view */
function statusBadge(ch) {
  return `<span class="badge ${esc(ch.status)}">${esc(t('status_' + ch.status))}</span>`;
}
function authLine(ch) {
  if (ch.plugin === 'twitch') {
    const has = ch.auth_mode === 'custom' ? ch.has_token : settings.has_twitch_token;
    return `${t('token_label')}: ${has ? '🟢 ' + t('token_set') : '⚪ ' + t('token_none')}`;
  }
  if (ch.plugin === 'patreon') return `session_id: ${ch.auth_active ? '🟢 ' + t('token_set') : '⚪ ' + t('token_none')}`;
  const has = ch.has_cookies || settings.has_cookies;
  return `${t('cookie_label')}: ${has ? '🟢 ' + t('cookie_loaded') : '⚪ ' + t('cookie_none')}`;
}

function channelsView() {
  const el = $('#view');
  el.innerHTML = `<div id="cv">
    <div class="row"><button class="btn primary" id="add">${esc(t('add_channel'))}</button></div>
    <h2>${esc(t('active_recordings'))}</h2><div class="card" id="active"></div>
    <h2>${esc(t('channel_list'))}</h2><div class="grid" id="list"></div></div>`;
  $('#add').onclick = () => channelModal(null);
  $('#cv').addEventListener('click', guard(async (e) => {
    const b = e.target.closest('[data-act]');
    if (!b) return;
    const id = b.dataset.id;
    const ch = state.channels.find((c) => c.id === id);
    switch (b.dataset.act) {
      case 'edit': channelModal(ch); break;
      case 'stop': await api('POST', `/channels/${id}/stop`); refresh(); break;
      case 'record': await api('POST', `/channels/${id}/record`); refresh(); break;
      case 'check': await api('POST', `/channels/${id}/check`); toast(t('check_now')); break;
    }
  }));
  const update = () => {
    const act = state.active;
    $('#active').innerHTML = act.length
      ? act.map((c) => `<div class="active-row">
          <span class="badge recording">LIVE</span>${platformBadge(c.plugin)}<b>${esc(c.display_name)}</b>
          <span class="muted">${esc(c.recording_quality || c.quality || settings.default_quality || 'best')}</span>
          ${c.auth_active ? `<span class="badge ok">🔑 ${esc(t('auth_active'))}</span>` : ''}
          <span class="muted small">${esc(t('recording_for'))} ${fmtDur((Date.now() - new Date(c.recording_since)) / 1000)}</span>
          ${c.chat_messages != null ? `<span class="badge" title="${esc(t('chat_capturing'))}">💬 ${c.chat_messages}</span>` : ''}
          <span class="grow"></span>
          <button class="btn sm danger" data-act="stop" data-id="${c.id}">■ ${esc(t('stop'))}</button></div>`).join('')
      : `<div class="muted">${esc(t('no_active'))}</div>`;
    $('#list').innerHTML = state.channels.length
      ? state.channels.map((c) => `<div class="card ch">
          <div class="head">${platformBadge(c.plugin, true) || `<div class="avatar">${esc(c.display_name.slice(0, 1))}</div>`}
            <div style="min-width:0;flex:1"><div class="name" title="${esc(c.url)}">${esc(c.display_name)}</div>
            <div class="muted small">${esc(c.plugin)}</div></div>${statusBadge(c)}</div>
          <div class="kv"><span>${esc(t('auto_rec'))}: <b>${c.auto_record ? t('on') : t('off')}</b></span><span>${esc(authLine(c))}</span></div>
          ${c.title ? `<div class="small muted" style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="${esc(c.title)}">${esc(c.title)}</div>` : ''}
          ${c.error ? `<div class="errtxt">${esc(c.error)}</div>` : ''}
          <div class="muted small">${esc(t('last_check'))}: ${c.last_check ? new Date(c.last_check).toLocaleTimeString() : esc(t('never'))}</div>
          <div class="row" style="margin-top:auto">
            <button class="btn sm" data-act="edit" data-id="${c.id}">⚙ ${esc(t('settings_btn'))}</button>
            <a class="btn sm" href="${esc(c.url)}" target="_blank" rel="noopener noreferrer">${esc(t('watch_stream'))}</a>
            ${c.status === 'recording' ? `<button class="btn sm danger" data-act="stop" data-id="${c.id}">■ ${esc(t('stop'))}</button>`
              : c.status === 'live' ? `<button class="btn sm primary" data-act="record" data-id="${c.id}">● ${esc(t('record_now'))}</button>`
              : `<button class="btn sm" data-act="check" data-id="${c.id}" title="${esc(t('check_now'))}">↻</button>`}
          </div></div>`).join('')
      : `<div class="empty card" style="grid-column:1/-1">${esc(t('no_channels'))}</div>`;
  };
  return { update };
}

function channelModal(ch) {
  const isNew = !ch;
  ch = ch || { url: '', name: '', quality: '', auto_record: true, check_interval: 0, filename_template: '', auth_mode: 'global',
    disable_ads: true, low_latency: false, proxy: '', headers: '', email: '', extra_args: '' };
  let cookiesAction = null; // null | {text} | 'remove'
  const body = `
    <div class="field"><label>${esc(t('ch_url'))}</label><input type="text" id="f-url" value="${esc(ch.url)}" placeholder="https://twitch.tv/streamer"></div>
    <div class="two">
      <div class="field"><label>${esc(t('ch_name'))}</label><input type="text" id="f-name" value="${esc(ch.name)}" placeholder="${esc(t('ch_name_hint'))}"></div>
      <div class="field"><label>${esc(t('ch_quality'))}</label><input type="text" id="f-quality" value="${esc(ch.quality)}" placeholder="${esc(settings.default_quality || 'best')}" title="${esc(t('ch_quality_hint'))}"></div>
    </div>
    <div class="muted small" style="margin-top:-6px">${esc(t('ch_quality_hint'))}</div>
    <label class="check"><input type="checkbox" id="f-auto" ${ch.auto_record ? 'checked' : ''}> ${esc(t('ch_auto'))}</label>
    <fieldset id="twitch-box"><legend>${esc(t('ch_auth'))} (Twitch)</legend>
      <label class="check"><input type="radio" name="authmode" value="global" ${ch.auth_mode !== 'custom' ? 'checked' : ''}> ${esc(t('auth_global'))}</label>
      <label class="check"><input type="radio" name="authmode" value="custom" ${ch.auth_mode === 'custom' ? 'checked' : ''}> ${esc(t('auth_custom'))}</label>
      <div class="field" id="token-box"><label>${esc(t('oauth_token'))}</label>
        <input type="password" id="f-token" autocomplete="off" placeholder="${ch.has_token ? esc(t('token_keep')) : ''}"></div>
      <label class="check"><input type="checkbox" id="f-ads" ${ch.disable_ads ? 'checked' : ''}> ${esc(t('disable_ads'))}</label>
      <label class="check"><input type="checkbox" id="f-ll" ${ch.low_latency ? 'checked' : ''}> ${esc(t('low_latency'))}</label>
    </fieldset>
    <fieldset><legend>${esc(t('cookies_file'))}</legend>
      <div class="row"><span id="cookie-state" class="badge"></span>
        <button class="btn sm" type="button" id="cookie-up">${esc(t('upload_cookies'))}</button>
        <button class="btn sm danger" type="button" id="cookie-rm">${esc(t('remove_cookies'))}</button>
        <input type="file" id="cookie-file" accept=".txt,text/plain" hidden></div>
      <div class="muted small" id="cookie-hint"></div>
    </fieldset>
    <details><summary>${esc(t('advanced'))}</summary><div class="body" style="padding:0;gap:12px">
      <div class="two">
        <div class="field"><label>${esc(t('ch_interval'))}</label><input type="number" id="f-interval" min="0" value="${ch.check_interval || 0}" title="${esc(t('ch_interval_hint'))}"></div>
        <div class="field"><label>${esc(t('proxy'))}</label><input type="text" id="f-proxy" value="${esc(ch.proxy)}" placeholder="http://user:pass@host:port"></div>
      </div>
      <div class="field"><label>${esc(t('chat_ch'))}</label>
        <select id="f-chat">${[['', t('chat_ch_default')], ['on', t('chat_ch_on')], ['off', t('chat_ch_off')]].map(([k, l]) => `<option value="${k}" ${(ch.chat || '') === k ? 'selected' : ''}>${esc(l)}</option>`).join('')}</select>
        <span class="muted small">${esc(t('chat_ch_hint'))}</span></div>
      <div class="field"><label>${esc(t('ch_template'))}</label><input type="text" id="f-tpl" value="${esc(ch.filename_template)}" placeholder="${esc(settings.default_template || '')}"><span class="muted small">${esc(t('ch_template_hint'))}</span></div>
      <div class="field"><label>${esc(t('headers'))} (${esc(t('headers_hint'))})</label><textarea id="f-headers">${esc(ch.headers)}</textarea></div>
      <div class="two">
        <div class="field"><label>${esc(t('email'))}</label><input type="text" id="f-email" value="${esc(ch.email)}" autocomplete="off"></div>
        <div class="field"><label>${esc(t('password'))}</label><input type="password" id="f-pass" autocomplete="new-password" placeholder="${ch.has_password ? esc(t('token_keep')) : ''}"></div>
      </div>
      <div class="field"><label>${esc(t('extra_args'))}</label><input type="text" id="f-extra" value="${esc(ch.extra_args)}" placeholder="--stream-segment-threads 2"></div>
    </div></details>
    <div id="testres" class="result" hidden></div>`;
  const footer = `${isNew ? '' : `<button class="btn danger" id="del" style="margin-right:auto">${esc(t('delete'))}</button>`}
    <button class="btn" id="test">${esc(t('test_stream'))}</button><button class="btn primary" id="save">${esc(t('save'))}</button>`;
  const m = openModal({ title: isNew ? t('add_channel').replace(/^\+\s*/, '') : `${t('edit_channel')}: ${ch.display_name}`, body, footer });

  const val = (id) => $(id, m).value;
  const platform = () => {
    const u = val('#f-url').toLowerCase();
    if (/(^|[/.])twitch\.tv/.test(u)) return 'twitch';
    if (/(^|[/.])patreon\.com/.test(u)) return 'patreon';
    return 'other';
  };
  const syncUI = () => {
    $('#twitch-box', m).hidden = platform() !== 'twitch';
    $('#cookie-hint', m).textContent = t(platform() === 'patreon' ? 'patreon_ch_hint' : 'cookies_hint');
    $('#token-box', m).hidden = (m.querySelector('input[name=authmode]:checked')?.value) !== 'custom';
    const has = cookiesAction === 'remove' ? false : cookiesAction ? true : ch.has_cookies;
    const cs = $('#cookie-state', m);
    cs.textContent = has ? '🟢 ' + t('cookie_loaded') : '⚪ ' + t('cookie_none');
    $('#cookie-rm', m).hidden = !has;
  };
  syncUI();
  modalDirty = trackForm(m, () => cookiesAction !== null);
  $('#f-url', m).addEventListener('input', syncUI);
  $$('input[name=authmode]', m).forEach((r) => r.addEventListener('change', syncUI));
  $('#cookie-up', m).onclick = () => $('#cookie-file', m).click();
  $('#cookie-rm', m).onclick = () => { cookiesAction = 'remove'; syncUI(); };
  $('#cookie-file', m).onchange = async (e) => {
    const f = e.target.files[0];
    if (f) { cookiesAction = { text: await f.text() }; syncUI(); }
  };

  const collect = () => {
    const b = {
      url: val('#f-url'), name: val('#f-name'), quality: val('#f-quality'),
      auto_record: $('#f-auto', m).checked,
      auth_mode: m.querySelector('input[name=authmode]:checked').value,
      disable_ads: $('#f-ads', m).checked, low_latency: $('#f-ll', m).checked,
      check_interval: parseInt(val('#f-interval'), 10) || 0, proxy: val('#f-proxy'),
      chat: val('#f-chat'), filename_template: val('#f-tpl'), headers: val('#f-headers'), email: val('#f-email'), extra_args: val('#f-extra'),
    };
    if (val('#f-token')) b.oauth_token = val('#f-token'); // secrets only when changed
    if (val('#f-pass')) b.password = val('#f-pass');
    return b;
  };

  $('#test', m).onclick = guard(async () => {
    const box = $('#testres', m);
    box.hidden = false; box.textContent = t('testing');
    const body = collect();
    if (!isNew) body.id = ch.id;
    const r = await api('POST', '/channels/test', body);
    if (r.live) box.textContent = '🟢 ' + t('test_live', { streams: r.streams.join(', ') || 'best' }) + (r.title ? ` — ${r.title}` : '') + (r.plugin ? ` [${r.plugin}]` : '')
      + (r.resolved ? '\n' + t('test_resolved', { resolved: r.resolved, requested: r.requested }) : '');
    else if (r.auth_error) box.textContent = '🔴 ' + t('test_auth_error', { error: r.error });
    else if (r.error) box.textContent = '🔴 ' + t('test_error', { error: r.error });
    else box.textContent = '⚪ ' + t('test_offline');
  });
  $('#save', m).onclick = guard(async () => {
    const saved = isNew ? await api('POST', '/channels', collect()) : await api('PUT', `/channels/${ch.id}`, collect());
    if (cookiesAction === 'remove') { if (!isNew && ch.has_cookies) await api('DELETE', `/channels/${saved.id}/cookies`); }
    else if (cookiesAction) await api('PUT', `/channels/${saved.id}/cookies`, cookiesAction.text, true);
    closeModal(); toast(t('saved')); refresh();
  });
  if (!isNew) $('#del', m).onclick = guard(async () => {
    if (!confirm(t('confirm_delete_channel', { name: ch.display_name }))) return;
    await api('DELETE', `/channels/${ch.id}`);
    closeModal(); toast(t('deleted')); refresh();
  });
}

/* ---------------------------------------------------- recordings view */
const NATIVE = ['mp4', 'm4v', 'webm', 'mov']; // containers browsers can play natively

const filters = {
  all: { q: '', streamer: '', from: '', to: '', sort: 'date_desc' },
};

function dayLabel(key) { // key = yyyy-mm-dd
  const [y, m, d] = key.split('-').map(Number);
  const date = new Date(y, m - 1, d);
  const now = new Date();
  if (key === ymd(now)) return t('rec_today');
  const yest = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  if (key === ymd(yest)) return t('rec_yesterday');
  const opt = { weekday: 'long', day: 'numeric', month: 'long' };
  if (y !== now.getFullYear()) opt.year = 'numeric';
  const s = date.toLocaleDateString(lang, opt);
  return s.charAt(0).toUpperCase() + s.slice(1);
}

function recTabs(active) {
  const running = state.jobs.filter((j) => j.status === 'running').length;
  return `<div class="tabs" role="tablist">
    <a role="tab" class="tab${active === 'list' ? ' active' : ''}" href="#/recordings">${esc(t('rec_tab_list'))}</a>
    <a role="tab" class="tab${active === 'jobs' ? ' active' : ''}" href="#/recordings/jobs">${esc(t('rec_tab_jobs'))}<span class="tab-badge" id="jt-badge" ${running ? '' : 'hidden'}>${running}</span></a></div>`;
}

const fmtJobTime = (d) => new Date(d).toLocaleString([], { hour: '2-digit', minute: '2-digit', day: '2-digit', month: '2-digit' });

function jobsView() {
  $('#view').innerHTML = `${recTabs('jobs')}<div id="jobs-wrap"></div>`;
  let sig = '';
  const update = () => {
    const s = JSON.stringify(state.jobs);
    if (s === sig) return;
    sig = s;
    const jobs = state.jobs;
    $('#jobs-wrap').innerHTML = jobs.length ? jobs.map((j) => {
      const pct = j.progress >= 0 ? Math.round(j.progress * 100) : null;
      const label = j.status === 'queued' ? t('job_queued') : j.status === 'running' ? t('job_running') : j.status === 'done' ? t('job_done') : t('job_failed');
      return `<div class="card job ${j.status}">
        <div class="job-head"><b>${esc(t('job_' + j.type))}</b><span class="badge ${j.status === 'done' ? 'ok' : j.status === 'error' ? 'error' : ''}">${esc(label)}</span>
          <span class="grow"></span><span class="muted small">${esc(fmtJobTime(j.started))}</span></div>
        <div class="job-files"><div class="muted small">${esc(t('job_from'))}</div><div class="fname">${esc(j.input)}</div>
          <div class="muted small">${esc(t('job_to'))}</div><div class="fname">${esc(j.output)}</div></div>
        ${j.status === 'running' ? `<div class="row"><div class="progress ${pct === null ? 'indet' : ''}" style="flex:1"><i style="width:${pct ?? 35}%"></i></div><span class="small">${pct === null ? '' : pct + '%'}</span></div>` : ''}
        ${j.error ? `<div class="errtxt">${esc(j.error)}</div>` : ''}</div>`;
    }).join('') : `<div class="card"><div class="empty">${esc(t('jobs_none'))}</div></div>`;
  };
  update();
  return { update };
}

/* shared dialogs */
function mergeDialog(items, onDone) {
  const ordered = [...items].sort((a, b) => new Date(a.started) - new Date(b.started));
  const exts = new Set(ordered.map((r) => r.ext));
  const streamers = new Set(ordered.map((r) => r.streamer));
  const total = ordered.reduce((a, r) => a + r.size, 0);
  const mixed = exts.size > 1;
  const m = openModal({
    title: t('rec_merge_title'),
    body: `<div class="muted small">${esc(t('rec_merge_hint'))}</div>
      <ol class="mergelist">${ordered.map((r) => `<li><span class="name">${esc(r.label || r.name)}</span><span class="muted small">${esc(new Date(r.started).toLocaleString())} · ${fmtSize(r.size)}</span></li>`).join('')}</ol>
      ${mixed ? `<div class="result error">${esc(t('rec_merge_mixed'))}</div>` : ''}
      ${streamers.size > 1 ? `<div class="result">${esc(t('rec_merge_streamers'))}</div>` : ''}
      <label class="check mdel"><input type="checkbox" id="mdel"> <span>${esc(t('rec_merge_delete'))}<br><span class="muted small">${esc(t('rec_merge_delete_hint'))}</span></span></label>
      <div class="muted small">${esc(t('rec_merge_total', { count: ordered.length, size: fmtSize(total) }))}</div>`,
    footer: `<button class="btn" data-close>${esc(t('cancel'))}</button><button class="btn primary" id="mgo" ${mixed ? 'disabled' : ''}>⛓ ${esc(t('rec_merge'))}</button>`,
  });
  $('#mgo', m).onclick = guard(async () => {
    await api('POST', '/recordings/merge', { names: ordered.map((r) => r.name), delete_sources: $('#mdel', m).checked });
    closeModal(); toast(t('rec_merge_started')); onDone();
  });
}

async function compressDialog(items, onDone) {
  const cfg = await api('GET', '/settings');
  const total = items.reduce((a, r) => a + r.size, 0);
  const opt = (v, cur, label) => `<option value="${v}" ${String(v) === String(cur) ? 'selected' : ''}>${esc(label)}</option>`;
  const m = openModal({
    title: t('rec_compress_title'),
    body: `<div class="muted small">${esc(t('rec_compress_hint'))}</div>
      <div class="two">
        <div class="field"><label>${esc(t('cmp_codec'))}</label><select id="cmp-codec">${opt('h264', cfg.compress_codec, 'H.264 (' + t('cmp_codec_h264') + ')')}${opt('h265', cfg.compress_codec, 'H.265 / HEVC (' + t('cmp_codec_h265') + ')')}</select></div>
        <div class="field"><label>${esc(t('cmp_level'))}</label><select id="cmp-level">${['light', 'balanced', 'strong'].map((k) => opt(k, cfg.compress_level, t('cmp_level_' + k))).join('')}</select></div>
      </div>
      <div class="field"><label>${esc(t('cmp_height'))}</label><select id="cmp-height">${opt(0, cfg.compress_height, t('cmp_height_keep'))}${[1080, 720, 540, 480].map((h) => opt(h, cfg.compress_height, h + 'p')).join('')}</select><span class="muted small">${esc(t('cmp_height_hint'))}</span></div>
      <label class="check mdel"><input type="checkbox" id="cmp-replace"> <span>${esc(t('cmp_replace'))}<br><span class="muted small">${esc(t('cmp_replace_hint'))}</span></span></label>
      <div class="muted small">${esc(t('cmp_total', { count: items.length, size: fmtSize(total) }))}</div>`,
    footer: `<button class="btn" data-close>${esc(t('cancel'))}</button><button class="btn primary" id="cmp-go">🗜 ${esc(t('rec_compress'))}</button>`,
  });
  $('#cmp-go', m).onclick = guard(async () => {
    await api('POST', '/recordings/compress', { names: items.map((r) => r.name), codec: $('#cmp-codec', m).value, level: $('#cmp-level', m).value,
      max_height: parseInt($('#cmp-height', m).value, 10) || 0, replace: $('#cmp-replace', m).checked });
    closeModal(); toast(t('cmp_started', { count: items.length })); onDone();
  });
}


function recordingsView(sub) {
  if (sub === 'jobs') return jobsView();
  const filter = filters.all;
  const sel = new Set();          // selected file names
  const collapsed = new Set();    // collapsed group keys
  let visible = [];               // names in display order (for shift-click ranges)
  let lastIdx = -1;
  let lastSig = '';
  $('#view').innerHTML = `${recTabs('list')}
    <div class="row filters" style="margin-bottom:8px">
      <input type="search" id="q" class="grow" placeholder="${esc(t('rec_search'))}" value="${esc(filter.q)}">
      <select id="st"></select>
      <select id="so">${['date_desc', 'date_asc', 'name', 'streamer', 'size'].map((k) => `<option value="${k}" ${filter.sort === k ? 'selected' : ''}>${esc(t('sort_' + k))}</option>`).join('')}</select>
      <label class="row small muted">${esc(t('rec_from'))} <input type="date" id="df" value="${filter.from}" style="width:auto"></label>
      <label class="row small muted">${esc(t('rec_to'))} <input type="date" id="dt" value="${filter.to}" style="width:auto"></label>
    </div>
    <div id="chips" class="chips"></div>
    <div id="tbl"></div>
    <div class="muted small" id="sum" style="margin-top:8px"></div>
    <div id="bulk" class="bulkbar" hidden></div>`;

  const byName = () => new Map(recs.map((r) => [r.name, r]));
  const selectable = (r) => !r.recording;
  const selRecs = () => { const m = byName(); return [...sel].map((n) => m.get(n)).filter(Boolean); };

  const filtered = () => {
    const q = filter.q.toLowerCase();
    const rows = recs.filter((r) =>
      (!q || r.name.toLowerCase().includes(q) || r.streamer.toLowerCase().includes(q)) && (!filter.streamer || r.streamer === filter.streamer) &&
      (!filter.from || ymd(new Date(r.started)) >= filter.from) && (!filter.to || ymd(new Date(r.started)) <= filter.to));
    const cmp = {
      date_desc: (a, b) => new Date(b.started) - new Date(a.started),
      date_asc: (a, b) => new Date(a.started) - new Date(b.started),
      name: (a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }),
      streamer: (a, b) => a.streamer.localeCompare(b.streamer) || new Date(b.started) - new Date(a.started),
      size: (a, b) => b.size - a.size,
    }[filter.sort] || (() => 0);
    return rows.sort(cmp);
  };

  // date sorts -> one group per day, "streamer" sort -> one group per streamer, others -> flat
  const groupsOf = (rows) => {
    if (filter.sort !== 'date_desc' && filter.sort !== 'date_asc' && filter.sort !== 'streamer') return [{ key: '', label: '', rows }];
    const map = new Map();
    for (const r of rows) {
      const key = filter.sort === 'streamer' ? r.streamer : ymd(new Date(r.started));
      if (!map.has(key)) map.set(key, { key, label: filter.sort === 'streamer' ? r.streamer : dayLabel(key), rows: [] });
      map.get(key).rows.push(r);
    }
    return [...map.values()];
  };

  const rowHtml = (r) => `<tr class="${sel.has(r.name) ? 'selected' : ''}">
    <td class="sel"><input type="checkbox" data-sel="${esc(r.name)}" aria-label="${esc(t('rec_select'))}" ${sel.has(r.name) ? 'checked' : ''} ${selectable(r) ? '' : 'disabled'}></td>
    <td class="name"><div class="namebox">${r.recording ? '' : thumbHtml(r.name)}<div class="nm">${esc(r.name)} ${r.recording ? `<span class="badge recording">${esc(t('rec_recording_now'))}</span>` : ''}</div></div></td>
    <td data-label="${esc(t('col_streamer'))}"><button class="nick${filter.streamer === r.streamer ? ' on' : ''}" data-a="streamer" data-n="${esc(r.streamer)}" title="${esc(t('rec_filter_streamer'))}">${esc(r.streamer)}</button>${r.platform ? ` ${platformBadge(r.platform)}` : ''}</td>
    <td class="num" data-label="${esc(t('col_size'))}">${fmtSize(r.size)}</td>
    <td class="num" data-label="${esc(t('col_date'))}">${new Date(r.started).toLocaleString()}</td>
    <td><div class="actions">
      <button class="btn sm" data-a="play" data-n="${esc(r.name)}">▶ ${esc(t('rec_play'))}</button>
      ${(r.chat || []).length ? `<button class="btn sm" data-a="chat" data-n="${esc(r.name)}" title="${esc(t('chat_open'))}">💬</button>` : ''}
      ${(r.chat || []).includes('jsonl') && !r.recording ? `<button class="btn sm" data-a="moments" data-n="${esc(r.name)}" title="${esc(t('mom_title'))}">⚡</button>` : ''}
      ${r.ext !== 'mp4' && !r.recording ? `<button class="btn sm" data-a="conv" data-n="${esc(r.name)}">${esc(t('rec_convert'))}</button>` : ''}
      ${r.recording ? '' : `<button class="btn sm" data-a="trim" data-n="${esc(r.name)}">✂ ${esc(t('rec_trim'))}</button>`}
      ${r.recording ? '' : `<button class="btn sm" data-a="save" data-n="${esc(r.name)}">☆ ${esc(t('rec_save'))}</button>`}
      <a class="btn sm" href="api/recordings/${enc(r.name)}/download" download>⬇</a>
      ${r.recording ? '' : `<button class="btn sm danger" data-a="del" data-n="${esc(r.name)}">🗑</button>`}
    </div></td></tr>`;

  const render = () => {
    const rows = filtered();
    visible = [];
    const groups = groupsOf(rows);
    $('#tbl').innerHTML = rows.length ? groups.map((g) => {
      const open = !collapsed.has(g.key);
      if (open) g.rows.forEach((r) => visible.push(r.name));
      const sels = g.rows.filter(selectable);
      const nSel = sels.filter((r) => sel.has(r.name)).length;
      const head = g.label ? `<div class="grp-head" data-grp="${esc(g.key)}">
        <input type="checkbox" data-grpsel="${esc(g.key)}" aria-label="${esc(t('rec_select_group'))}" ${sels.length ? '' : 'disabled'} ${nSel && nSel === sels.length ? 'checked' : ''}>
        <button class="grp-title" data-a="toggle" data-g="${esc(g.key)}" aria-expanded="${open}"><span class="chev">${open ? '▾' : '▸'}</span> <b>${esc(g.label)}</b></button>
        <span class="muted small">${esc(t('rec_group_info', { count: g.rows.length, size: fmtSize(g.rows.reduce((a, r) => a + r.size, 0)) }))}</span>
        ${nSel ? `<span class="badge">${esc(t('rec_n_selected', { count: nSel }))}</span>` : ''}</div>` : '';
      const table = open ? `<div class="card tblcard" style="padding:4px 8px"><table><thead><tr><th class="sel"></th><th>${esc(t('col_name'))}</th><th>${esc(t('col_streamer'))}</th>
        <th class="num">${esc(t('col_size'))}</th><th class="num">${esc(t('col_date'))}</th><th></th></tr></thead><tbody>${g.rows.map(rowHtml).join('')}</tbody></table></div>` : '';
      return `<section class="grp">${head}${table}</section>`;
    }).join('') : `<div class="card"><div class="empty">${esc(t('rec_none'))}</div></div>`;
    // indeterminate state of the group checkboxes
    $$('[data-grpsel]').forEach((cb) => {
      const g = groups.find((x) => x.key === cb.dataset.grpsel);
      const sels = g ? g.rows.filter(selectable) : [];
      const n = sels.filter((r) => sel.has(r.name)).length;
      cb.indeterminate = n > 0 && n < sels.length;
    });
    $('#sum').textContent = t('rec_total', { count: rows.length, size: fmtSize(rows.reduce((a, r) => a + r.size, 0)) });
    renderChips(); renderBulk(); hydrateThumbs($('#tbl'));
  };

  const renderChips = () => {
    $('#chips').innerHTML = filter.streamer
      ? `<span class="chip">👤 ${esc(filter.streamer)} <button data-a="clear-streamer" aria-label="${esc(t('close'))}">✕</button></span>` : '';
  };

  const renderBulk = () => {
    const items = selRecs();
    const bar = $('#bulk');
    bar.hidden = items.length === 0;
    if (!items.length) { bar.innerHTML = ''; return; }
    const total = items.reduce((a, r) => a + r.size, 0);
    bar.innerHTML = `<span class="bulk-info"><b>${esc(t('rec_n_selected', { count: items.length }))}</b> · ${fmtSize(total)}</span>
      <span class="grow"></span>
      <button class="btn sm" data-b="selall">${esc(t('rec_select_all'))}</button>
      <button class="btn sm" data-b="merge" ${items.length < 2 ? 'disabled' : ''} title="${esc(items.length < 2 ? t('rec_merge_need_two') : '')}">⛓ ${esc(t('rec_merge'))}</button>
      <button class="btn sm" data-b="compress">🗜 ${esc(t('rec_compress'))}</button>
      <button class="btn sm" data-b="save">☆ ${esc(t('rec_save'))}</button>
      <button class="btn sm danger" data-b="del">🗑 ${esc(t('delete'))}</button>
      <button class="btn sm" data-b="clear">✕ ${esc(t('rec_clear_sel'))}</button>`;
  };

  const renderStreamers = () => {
    const sel_ = $('#st');
    const names = [...new Set(recs.map((r) => r.streamer))].sort();
    if (filter.streamer && !names.includes(filter.streamer)) filter.streamer = '';
    const html = `<option value="">${esc(t('rec_all_streamers'))}</option>` + names.map((n) => `<option ${n === filter.streamer ? 'selected' : ''} value="${esc(n)}">${esc(n)}</option>`).join('');
    if (sel_.innerHTML !== html) sel_.innerHTML = html;
  };

  const renderJobsBadge = () => {
    const el = $('#jt-badge');
    if (!el) return;
    const running = state.jobs.filter((j) => j.status === 'running').length;
    el.hidden = !running; el.textContent = running;
  };

  const setStreamer = (name) => { filter.streamer = name; renderStreamers(); render(); };
  $('#q').oninput = (e) => { filter.q = e.target.value; render(); };
  $('#st').onchange = (e) => setStreamer(e.target.value);
  $('#so').onchange = (e) => { filter.sort = e.target.value; render(); };
  $('#df').onchange = (e) => { filter.from = e.target.value; render(); };
  $('#dt').onchange = (e) => { filter.to = e.target.value; render(); };
  $('#chips').addEventListener('click', (e) => { if (e.target.closest('[data-a=clear-streamer]')) setStreamer(''); });

  // selection: single, shift-range and whole group
  let shift = false; // the change event carries no modifier keys: take them from the click before it
  $('#tbl').addEventListener('click', (e) => { shift = !!e.shiftKey; }, true);
  $('#tbl').addEventListener('change', (e) => {
    const cb = e.target;
    if (cb.dataset.sel !== undefined) {
      const name = cb.dataset.sel;
      const idx = visible.indexOf(name);
      if (shift && lastIdx >= 0 && idx >= 0) {
        const [a, b] = [Math.min(lastIdx, idx), Math.max(lastIdx, idx)];
        const m = byName();
        for (const n of visible.slice(a, b + 1)) if (m.get(n) && selectable(m.get(n))) cb.checked ? sel.add(n) : sel.delete(n);
      } else cb.checked ? sel.add(name) : sel.delete(name);
      lastIdx = idx;
      render();
    } else if (cb.dataset.grpsel !== undefined) {
      const g = groupsOf(filtered()).find((x) => x.key === cb.dataset.grpsel);
      if (g) g.rows.filter(selectable).forEach((r) => (cb.checked ? sel.add(r.name) : sel.delete(r.name)));
      render();
    }
  });
  $('#tbl').addEventListener('click', guard(async (e) => {
    const b = e.target.closest('[data-a]');
    if (!b) return;
    const name = b.dataset.n;
    const rec = recs.find((r) => r.name === name);
    switch (b.dataset.a) {
      case 'toggle': collapsed.has(b.dataset.g) ? collapsed.delete(b.dataset.g) : collapsed.add(b.dataset.g); render(); break;
      case 'streamer': setStreamer(filter.streamer === name ? '' : name); break;
      case 'play': playerModal(rec); break;
      case 'chat': chatDialog(name, rec.chat, (f, dl) => `api/recordings/${enc(name)}/chat/${f}${dl ? '?dl=1' : ''}`); break;
      case 'trim': trimModal(rec); break;
      case 'moments': momentsModal(rec); break;
      case 'conv': await refConvert(name); refresh(); break;
      case 'save':
        pickFolderDialog({ title: t('f_save_to_title'), confirm: t('f_save_here'), onPick: async (dest) => {
          const res = await api('POST', '/recordings/save', { names: [name], dest });
          toast(res.failed.length ? res.failed[0].error : t('rec_saved_toast'), res.failed.length > 0); refresh(); update();
        } }); break;
      case 'del':
        if (!confirm(t('confirm_delete_file', { name }))) return;
        await api('DELETE', `/recordings/${enc(name)}`);
        sel.delete(name); toast(t('deleted')); refresh(); update(); break;
    }
  }));

  $('#bulk').addEventListener('click', guard(async (e) => {
    const b = e.target.closest('[data-b]');
    if (!b) return;
    const items = selRecs();
    const names = items.map((r) => r.name);
    switch (b.dataset.b) {
      case 'clear': sel.clear(); render(); break;
      case 'selall': filtered().filter(selectable).forEach((r) => sel.add(r.name)); render(); break;
      case 'merge': mergeDialog(items, () => { sel.clear(); refresh(); update(); }); break;
      case 'compress': compressDialog(items, () => { sel.clear(); refresh(); update(); }); break;
      case 'save':
        pickFolderDialog({ title: t('f_save_to_title'), confirm: t('f_save_here'), onPick: async (dest) => {
          const res = await api('POST', '/recordings/save', { names, dest });
          sel.clear(); toast(t('rec_saved_toast_n', { count: res.done.length }) + (res.failed.length ? ' · ' + t('f_failed', { count: res.failed.length }) : ''), res.failed.length > 0); refresh(); update();
        } }); break;
      case 'del': {
        if (!confirm(t('confirm_delete_many', { count: names.length, size: fmtSize(items.reduce((a, r) => a + r.size, 0)) }))) return;
        const res = await api('POST', '/recordings/delete', { names });
        sel.clear();
        toast(t('rec_deleted_n', { count: res.deleted.length }) + (res.failed.length ? ' · ' + t('rec_delete_failed', { count: res.failed.length }) : ''), res.failed.length > 0);
        refresh(); update(); break;
      }
    }
  }));

  const update = async () => {
    const all = await api('GET', '/recordings');
    recs = all;
    const sig = JSON.stringify(recs);
    const names = new Set(recs.map((r) => r.name));
    for (const n of [...sel]) if (!names.has(n)) sel.delete(n); // files that vanished
    renderStreamers(); renderJobsBadge();
    if (sig !== lastSig) { lastSig = sig; render(); }
  };
  update().catch(() => {});
  return { update: () => { renderJobsBadge(); return update(); } };
}

const encPath = (p) => p.split('/').map(enc).join('/');
/* ---- preview strips: one JPEG with 8 frames, slid under the mouse ---- */
const THUMB_FRAMES = 8;
const thumbHtml = (ref, fallback = '🎬') => `<span class="thumb" data-ref="${esc(ref)}"><span class="thumb-ic">${fallback}</span></span>`;
const thumbIO = 'IntersectionObserver' in window ? new window.IntersectionObserver((es) => {
  for (const e of es) {
    if (!e.isIntersecting) continue;
    thumbIO.unobserve(e.target);
    loadThumb(e.target);
  }
}, { rootMargin: '200px' }) : null;
function loadThumb(el) {
  const img = new window.Image();
  img.onload = () => { el.style.backgroundImage = `url("${img.src}")`; el.classList.add('ready'); };
  img.onerror = () => el.classList.add('none');
  img.src = `api/thumb?ref=${enc(el.dataset.ref)}`;
}
function hydrateThumbs(root = document) {
  root.querySelectorAll('.thumb:not([data-h])').forEach((el) => {
    el.dataset.h = '1';
    if (thumbIO) thumbIO.observe(el); else loadThumb(el);
  });
}
function scrubThumb(e) {
  const el = e.target.closest?.('.thumb.ready');
  if (!el) return;
  const pt = e.touches ? e.touches[0] : e;
  const r = el.getBoundingClientRect();
  const i = Math.max(0, Math.min(THUMB_FRAMES - 1, Math.floor(((pt.clientX - r.left) / r.width) * THUMB_FRAMES)));
  el.style.backgroundPosition = `${(i / (THUMB_FRAMES - 1)) * 100}% 0`;
}
document.addEventListener('mousemove', scrubThumb);
document.addEventListener('touchmove', scrubThumb, { passive: true });
document.addEventListener('mouseout', (e) => {
  const el = e.target.closest?.('.thumb.ready');
  if (el && !el.contains(e.relatedTarget)) el.style.backgroundPosition = '0 0';
});

/* a ref is "name.mp4" (recording) or "saved/<path>" (file manager) */
const refUrl = (ref, kind) => ref.startsWith('saved/') ? `api/files/${kind}/${encPath(ref.slice(6))}` : `api/recordings/${enc(ref)}/${kind}`;
const refConvert = (ref) => ref.startsWith('saved/') ? api('POST', '/files/convert', { path: ref.slice(6) }) : api('POST', `/recordings/${enc(ref)}/convert`);

/* Chat viewer: preview (searchable) and downloads of the saved chat of a video.
   urlFor(fmt, dl) builds the URL of one chat file. */
function chatDialog(title, formats, urlFor) {
  const first = ['txt', 'srt', 'jsonl'].find((f) => formats.includes(f)) || formats[0];
  const m = openModal({
    title: `💬 ${title}`, wide: true,
    body: `<div class="row" style="margin-bottom:8px"><input type="search" id="chat-q" class="grow" placeholder="${esc(t('chat_search'))}"><span class="muted small" id="chat-n"></span></div>
      <pre class="chat-view" id="chat-pre">…</pre>`,
    footer: `${formats.map((f) => `<a class="btn" href="${urlFor(f, true)}" download>⬇ .${esc(f)}</a>`).join('')}<button class="btn" data-close>${esc(t('close'))}</button>`,
  });
  let lines = [];
  const paint = () => {
    const q = $('#chat-q', m).value.trim().toLowerCase();
    const shown = q ? lines.filter((l) => l.toLowerCase().includes(q)) : lines;
    const cap = 4000;
    $('#chat-pre', m).textContent = shown.slice(0, cap).join('\n') || t('chat_empty');
    $('#chat-n', m).textContent = shown.length > cap ? t('chat_first', { count: cap }) : t('chat_lines', { count: shown.length });
  };
  $('#chat-q', m).oninput = paint;
  fetch(urlFor(first, false), { headers: { Range: 'bytes=0-1048575' }, credentials: 'same-origin' })
    .then((r) => (r.ok ? r.text() : Promise.reject(new Error(r.statusText))))
    .then((txt) => { lines = txt.split('\n').filter((l) => l && !l.startsWith('#')); paint(); })
    .catch((e) => { $('#chat-pre', m).textContent = e.message; });
}

function playerModal(rec) {
  const note = !NATIVE.includes(rec.ext);
  const ref = rec.ref || rec.name;
  const m = openModal({
    title: rec.label || rec.name, wide: true,
    body: `<video controls autoplay src="${refUrl(ref, 'stream')}"></video>
      <div class="result" id="pnote" ${note ? '' : 'hidden'}>${esc(t('rec_not_native'))}</div>`,
    footer: `${note ? `<button class="btn" id="pconv">${esc(t('rec_convert'))}</button>` : ''}
      <a class="btn" href="${refUrl(ref, 'download')}" download>⬇ ${esc(t('download'))}</a><button class="btn" data-close>${esc(t('close'))}</button>`,
    onClose: () => { const v = $('video'); if (v) { v.pause(); v.removeAttribute('src'); v.load(); } },
  });
  $('video', m).onerror = () => { $('#pnote', m).hidden = false; };
  const c = $('#pconv', m);
  if (c) c.onclick = guard(async () => { await refConvert(ref); closeModal(); refresh(); });
}

function trimModal(rec) {
  const ref = rec.ref || rec.name;
  let dest = null; // null = next to the original, otherwise a folder of Saved
  const m = openModal({
    title: `${t('trim_title')}: ${rec.label || rec.name}`, wide: true,
    body: `<video controls preload="metadata" src="${refUrl(ref, 'stream')}"></video>
      <div class="result" id="tnote" hidden>${esc(t('rec_not_native'))}</div>
      <div class="timeline" id="tl"><div class="track"></div><div class="sel"></div><div class="head"></div>
        <input type="range" id="rin" min="0" max="1" step="0.01" value="0"><input type="range" id="rout" min="0" max="1" step="0.01" value="1"></div>
      <div class="trimbar">
        <div class="trimrow"><span class="lbl">${esc(t('trim_in'))}</span><input type="text" class="timeinput" id="tin" value="00:00:00.000">
          <button class="btn sm" id="setin">${esc(t('trim_set_in'))}</button></div>
        <div class="trimrow"><span class="lbl">${esc(t('trim_out'))}</span><input type="text" class="timeinput" id="tout" value="00:00:00.000">
          <button class="btn sm" id="setout">${esc(t('trim_set_out'))}</button></div>
      </div>
      <div class="muted small">${esc(t('trim_duration'))}: <b id="tdur">–</b></div>
      <div class="field"><span class="lbl">${esc(t('trim_mode'))}</span>
        <label class="check"><input type="radio" name="tmode" value="fast" checked> ${esc(t('trim_fast'))}</label>
        <label class="check"><input type="radio" name="tmode" value="accurate"> ${esc(t('trim_accurate'))}</label></div>
      <div class="field"><span class="lbl">${esc(t('f_trim_dest'))}</span>
        <div class="row destrow"><span class="fname grow" id="tdest"></span><button class="btn sm" id="tpick">${esc(t('f_trim_pick'))}</button><button class="btn sm" id="treset" hidden>${esc(t('f_trim_same'))}</button></div></div>`,
    footer: `<button class="btn" data-close>${esc(t('cancel'))}</button><button class="btn primary" id="texp" disabled>✂ ${esc(t('trim_export'))}</button>`,
    onClose: () => { const v = $('video'); if (v) { v.pause(); v.removeAttribute('src'); v.load(); } },
  });
  const v = $('video', m), rin = $('#rin', m), rout = $('#rout', m), tin = $('#tin', m), tout = $('#tout', m);
  let dur = 0, a = 0, b = 0;
  const paint = () => {
    const sel = $('.sel', m);
    sel.style.left = (a / dur) * 100 + '%';
    sel.style.width = ((b - a) / dur) * 100 + '%';
    rin.value = a; rout.value = b;
    tin.value = fmtTime(a); tout.value = fmtTime(b);
    $('#tdur', m).textContent = fmtTime(b - a);
  };
  v.addEventListener('loadedmetadata', () => {
    dur = isFinite(v.duration) ? v.duration : 0;
    if (!dur) { $('#tnote', m).hidden = false; return; }
    rin.max = rout.max = dur;
    a = 0; b = dur; paint();
    $('#texp', m).disabled = false;
  });
  v.addEventListener('error', () => { $('#tnote', m).hidden = false; });
  v.addEventListener('timeupdate', () => { if (dur) $('.head', m).style.left = (v.currentTime / dur) * 100 + '%'; });
  rin.oninput = () => { a = Math.min(parseFloat(rin.value), b - 0.1); paint(); };
  rout.oninput = () => { b = Math.max(parseFloat(rout.value), a + 0.1); paint(); };
  const fromText = (inp, isIn) => () => {
    const s = parseTime(inp.value);
    if (!Number.isNaN(s)) { if (isIn) a = Math.max(0, Math.min(s, b - 0.1)); else b = Math.min(dur, Math.max(s, a + 0.1)); }
    paint();
  };
  tin.onchange = fromText(tin, true); tout.onchange = fromText(tout, false);
  $('#setin', m).onclick = () => { a = Math.min(v.currentTime, b - 0.1); paint(); };
  $('#setout', m).onclick = () => { b = Math.max(v.currentTime, a + 0.1); paint(); };
  $('#tl', m).addEventListener('click', (e) => {
    if (!dur || e.target.tagName === 'INPUT') return;
    const r = e.currentTarget.getBoundingClientRect();
    v.currentTime = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)) * dur;
  });
  const paintDest = () => {
    $('#tdest', m).textContent = dest === null ? t('f_trim_dest_same') : '📁 ' + t('f_root') + (dest ? ' / ' + dest.split('/').join(' / ') : '');
    $('#treset', m).hidden = dest === null;
  };
  paintDest();
  $('#tpick', m).onclick = () => pickFolderDialog({ title: t('f_trim_dest'), confirm: t('f_trim_here'), start: dest || '', onPick: (d) => { dest = d; paintDest(); } });
  $('#treset', m).onclick = () => { dest = null; paintDest(); };
  $('#texp', m).onclick = guard(async () => {
    const mode = m.querySelector('input[name=tmode]:checked').value;
    const body = { start: a, end: b, mode };
    if (dest !== null) body.dest = dest;
    if (ref.startsWith('saved/')) await api('POST', '/files/trim', { ...body, path: ref.slice(6) });
    else await api('POST', `/recordings/${enc(ref)}/trim`, body);
    closeModal(); toast(t(dest !== null ? 'f_clip_started_saved' : 'trim_started')); refresh();
  });
}

/* Smart moments: chat-activity bursts suggested as clips */
function momentsModal(rec) {
  const ref = rec.ref || rec.name;
  let dest = 'clips', list = [];
  const m = openModal({
    title: `⚡ ${t('mom_title')}: ${rec.label || rec.name}`, wide: true,
    body: `<video controls preload="metadata" src="${refUrl(ref, 'stream')}"></video>
      <div class="muted small" style="margin:6px 0">${esc(t('mom_hint'))}</div>
      <div class="row"><label class="muted small" for="mom-sens">${esc(t('mom_sens'))}</label>
        <select id="mom-sens"><option value="low">${esc(t('mom_sens_low'))}</option><option value="normal" selected>${esc(t('mom_sens_normal'))}</option><option value="high">${esc(t('mom_sens_high'))}</option></select></div>
      <div id="mom-list" class="mom-list"><div class="loading muted">${esc(t('loading'))}</div></div>
      <div class="field"><span class="lbl">${esc(t('trim_mode'))}</span>
        <label class="check"><input type="radio" name="mmode" value="fast" checked> ${esc(t('trim_fast'))}</label>
        <label class="check"><input type="radio" name="mmode" value="accurate"> ${esc(t('trim_accurate'))}</label></div>
      <div class="field"><span class="lbl">${esc(t('f_trim_dest'))}</span>
        <div class="row destrow"><span class="fname grow" id="mdest"></span><button class="btn sm" id="mpick">${esc(t('f_trim_pick'))}</button><button class="btn sm" id="mreset" hidden>${esc(t('f_trim_same'))}</button></div></div>`,
    footer: `<button class="btn" data-close>${esc(t('cancel'))}</button><button class="btn primary" id="mgo" disabled>✂ ${esc(t('mom_create'))}</button>`,
    onClose: () => { const v = $('video'); if (v) { v.pause(); v.removeAttribute('src'); v.load(); } },
  });
  const v = $('video', m);
  const paintDest = () => {
    $('#mdest', m).textContent = dest === null ? t('f_trim_dest_same') : '📁 ' + t('f_root') + (dest ? ' / ' + dest.split('/').join(' / ') : '');
    $('#mreset', m).hidden = dest === null;
  };
  paintDest();
  $('#mpick', m).onclick = () => pickFolderDialog({ title: t('f_trim_dest'), confirm: t('f_trim_here'), start: dest || '', onPick: (d) => { dest = d; paintDest(); } });
  $('#mreset', m).onclick = () => { dest = null; paintDest(); };
  const paintGo = () => {
    const n = $$('input[data-mi]:checked', m).length;
    $('#mgo', m).disabled = n === 0;
    $('#mgo', m).textContent = `✂ ${t('mom_create')}${n ? ` (${n})` : ''}`;
  };
  const load = guard(async () => {
    const box = $('#mom-list', m);
    box.innerHTML = `<div class="loading muted">${esc(t('loading'))}</div>`;
    let r;
    try { r = await api('GET', `/moments?ref=${enc(ref)}&sens=${$('#mom-sens', m).value}`); } catch (e) {
      box.innerHTML = `<div class="muted">${esc(e.message)}</div>`; list = []; paintGo(); return;
    }
    list = r.moments;
    box.innerHTML = list.length ? list.map((x, i) => `<label class="mom-row" data-i="${i}">
        <input type="checkbox" data-mi="${i}" checked>
        <span class="mom-t"><b>${fmtTime(x.start).slice(0, 8)}</b> – ${fmtTime(x.end).slice(0, 8)} <span class="muted small">(${Math.round(x.end - x.start)} s)</span></span>
        <span class="muted small">${esc(t('mom_msgs', { count: x.count }))} · ×${x.score}</span>
        <span class="mom-top">${(x.top || []).map((w) => `<code>${esc(w)}</code>`).join(' ')}</span>
        <button class="btn sm" type="button" data-play="${i}">▶</button></label>`).join('')
      : `<div class="muted">${esc(t('mom_none', { count: r.messages }))}</div>`;
    paintGo();
  });
  m.addEventListener('change', (e) => { if (e.target.id === 'mom-sens') load(); else if (e.target.dataset?.mi !== undefined) paintGo(); });
  m.addEventListener('click', (e) => {
    const b = e.target.closest('[data-play]');
    if (!b) return;
    e.preventDefault();
    v.currentTime = list[+b.dataset.play].start; v.play().catch(() => {});
  });
  load();
  $('#mgo', m).onclick = guard(async () => {
    const clips = $$('input[data-mi]:checked', m).map((c) => ({ start: list[+c.dataset.mi].start, end: list[+c.dataset.mi].end }));
    const body = { ref, clips, mode: m.querySelector('input[name=mmode]:checked').value };
    if (dest !== null) body.dest = dest;
    await api('POST', '/moments/clip', body);
    closeModal(); toast(t('mom_started', { count: clips.length })); refresh();
  });
}

/* ------------------------------------------------- Saved: file manager */
const fileIcon = (e) => (e.dir ? '📁' : e.media ? '🎬' : /^(zip|rar|7z|tar|gz)$/.test(e.ext) ? '🗜' : /^(png|jpe?g|gif|webp)$/.test(e.ext) ? '🖼' : /^(txt|md|log|srt|vtt|json)$/.test(e.ext) ? '📝' : '📄');
const fmDefaults = { q: '', sort: 'name' };
const fmPrefs = { ...fmDefaults };

/* Folder picker layered above whatever dialog is open. onPick(dest) gets a path ('' = root). */
function pickFolderDialog({ title, confirm: confirmLabel, start = '', exclude = [], onPick }) {
  let cur = start;
  let folders = [];
  const root = document.createElement('div');
  root.className = 'overlay picker';
  root.innerHTML = `<div class="modal" role="dialog" aria-modal="true"><header><span>${esc(title)}</span><button class="btn sm" data-x>✕</button></header>
    <div class="body"><div class="pk-list" id="pk-list"></div></div>
    <footer><button class="btn" id="pk-new">📁+ ${esc(t('f_new_folder'))}</button><span class="grow"></span>
      <button class="btn" data-x>${esc(t('cancel'))}</button><button class="btn primary" id="pk-ok">${esc(confirmLabel)}</button></footer></div>`;
  document.body.append(root);
  const close = () => { window.removeEventListener('keydown', onKey, true); root.remove(); };
  const onKey = (e) => { if (e.key === 'Escape') { e.stopImmediatePropagation(); close(); } };
  window.addEventListener('keydown', onKey, true);
  $$('[data-x]', root).forEach((b) => (b.onclick = close));
  const blocked = (p) => exclude.some((x) => p === x || p.startsWith(x + '/'));
  const paint = () => {
    const rows = [{ path: '', name: t('f_root'), depth: 0 }, ...folders.map((f) => ({ ...f, depth: f.depth + 1 }))];
    $('#pk-list', root).innerHTML = rows.map((f) => `<button class="pk-row${f.path === cur ? ' on' : ''}" style="padding-left:${10 + f.depth * 18}px" data-p="${esc(f.path)}" ${blocked(f.path) ? 'disabled' : ''}>${f.path === '' ? '🗄' : '📁'} ${esc(f.name)}</button>`).join('');
  };
  const load = async () => { folders = (await api('GET', '/files/tree')).folders; if (cur && !folders.some((f) => f.path === cur)) cur = ''; paint(); };
  $('#pk-list', root).onclick = (e) => { const b = e.target.closest('[data-p]'); if (b && !b.disabled) { cur = b.dataset.p; paint(); } };
  $('#pk-new', root).onclick = guard(async () => {
    const name = window.prompt(t('f_folder_name'));
    if (!name) return;
    const r = await api('POST', '/files/mkdir', { path: cur, name });
    cur = r.path; await load();
  });
  $('#pk-ok', root).onclick = guard(async () => { const p = cur; close(); await onPick(p); });
  load().catch((e) => { toast(e.message, true); close(); });
}

function filesView() {
  const hashPath = () => new URLSearchParams(location.hash.split('?')[1] || '').get('p') || '';
  const path = hashPath().replace(/^\/+|\/+$/g, '');
  const here = (p) => `#/saved${p ? '?p=' + enc(p) : ''}`;
  let listing = { entries: [], files: 0, folders: 0, size: 0 };
  const sel = new Set();
  let lastSig = '';
  let dragPaths = null;
  let busyUpload = false;

  $('#view').innerHTML = `
    <div class="fm-top"><div class="crumbs" id="crumbs"></div>
      <div class="fm-tools row">
        <input type="search" id="fq" class="grow" placeholder="${esc(t('f_search'))}" value="${esc(fmPrefs.q)}">
        <select id="fso">${['name', 'date_desc', 'date_asc', 'size'].map((k) => `<option value="${k}" ${fmPrefs.sort === k ? 'selected' : ''}>${esc(t('sort_' + k))}</option>`).join('')}</select>
        <button class="btn" id="fnew">📁+ ${esc(t('f_new_folder'))}</button>
        <button class="btn primary" id="fup">⬆ ${esc(t('f_upload'))}</button><input type="file" id="ffile" multiple hidden>
      </div></div>
    <div id="fprog"></div>
    <div id="ftbl" class="fm-list"></div>
    <div class="muted small" id="fsum" style="margin-top:8px"></div>
    <div id="fbulk" class="bulkbar" hidden></div>`;

  const ref = (p) => 'saved/' + p;
  const byPath = () => new Map(listing.entries.map((e) => [e.path, e]));
  const shown = () => {
    const q = fmPrefs.q.toLowerCase();
    const rows = listing.entries.filter((e) => !q || e.name.toLowerCase().includes(q) || (e.streamer || '').toLowerCase().includes(q));
    const when = (e) => new Date(e.dir ? e.mod_time : e.started).getTime();
    const cmp = {
      name: (a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' }),
      date_desc: (a, b) => when(b) - when(a),
      date_asc: (a, b) => when(a) - when(b),
      size: (a, b) => b.size - a.size,
    }[fmPrefs.sort];
    return rows.sort((a, b) => (a.dir !== b.dir ? (a.dir ? -1 : 1) : cmp(a, b)));
  };
  const selEntries = () => { const m = byPath(); return [...sel].map((p) => m.get(p)).filter(Boolean); };

  const renderCrumbs = () => {
    const segs = path ? path.split('/') : [];
    let acc = '';
    $('#crumbs').innerHTML = `<a data-drop="" href="${here('')}">🗄 ${esc(t('f_root'))}</a>` + segs.map((s) => {
      acc = acc ? acc + '/' + s : s;
      return `<span class="sep">›</span><a data-drop="${esc(acc)}" href="${here(acc)}">${esc(s)}</a>`;
    }).join('');
  };

  const rowHtml = (e) => {
    const on = sel.has(e.path);
    const meta = e.dir ? esc(t('f_items', { count: e.items || 0 }))
      : `${e.streamer ? `${esc(e.streamer)} ${platformBadge(e.platform)} · ` : ''}${fmtSize(e.size)} · ${new Date(e.media ? e.started : e.mod_time).toLocaleString()}`;
    const dl = e.dir ? `api/files/zip?path=${enc(e.path)}` : `api/files/download/${encPath(e.path)}`;
    return `<div class="fm-row${on ? ' selected' : ''}" draggable="true" data-p="${esc(e.path)}" ${e.dir ? 'data-drop="' + esc(e.path) + '"' : ''}>
      <input type="checkbox" data-sel="${esc(e.path)}" aria-label="${esc(t('rec_select'))}" ${on ? 'checked' : ''}>
      <button class="fm-name" data-open="${esc(e.path)}">${e.media ? thumbHtml(ref(e.path), fileIcon(e)) : `<span class="fm-ic">${fileIcon(e)}</span>`}<span class="nm" title="${esc(e.name)}">${esc(e.name)}</span></button>
      <span class="fm-meta muted small">${meta}</span>
      <span class="actions fm-act">
        ${e.media ? `<button class="btn sm" data-a="play" data-p="${esc(e.path)}" title="${esc(t('rec_play'))}">▶</button><button class="btn sm" data-a="trim" data-p="${esc(e.path)}" title="${esc(t('rec_trim'))}">✂</button>${(e.chat || []).length ? `<button class="btn sm" data-a="chat" data-p="${esc(e.path)}" title="${esc(t('chat_open'))}">💬</button>` : ''}${(e.chat || []).includes('jsonl') ? `<button class="btn sm" data-a="moments" data-p="${esc(e.path)}" title="${esc(t('mom_title'))}">⚡</button>` : ''}` : ''}
        <button class="btn sm" data-a="ren" data-p="${esc(e.path)}" title="${esc(t('f_rename'))}">✎</button>
        <button class="btn sm" data-a="mv" data-p="${esc(e.path)}" title="${esc(t('f_move'))}">⇄</button>
        <a class="btn sm" href="${dl}" download title="${esc(e.dir ? t('f_zip') : t('download'))}">⬇</a>
        <button class="btn sm danger" data-a="del" data-p="${esc(e.path)}" title="${esc(t('delete'))}">🗑</button>
      </span></div>`;
  };

  const render = () => {
    const rows = shown();
    const allOn = rows.length > 0 && rows.every((e) => sel.has(e.path));
    $('#ftbl').innerHTML = rows.length
      ? `<div class="fm-row fm-headrow"><input type="checkbox" id="fall" ${allOn ? 'checked' : ''} aria-label="${esc(t('rec_select_all'))}"><span class="muted small">${esc(t('col_name'))}</span></div>` + rows.map(rowHtml).join('')
      : `<div class="card"><div class="empty">${esc(fmPrefs.q ? t('rec_none') : t('f_empty'))}</div></div>`;
    $('#fsum').textContent = t('f_summary', { folders: listing.folders, files: listing.files, size: fmtSize(listing.size) });
    renderCrumbs(); renderBulk(); hydrateThumbs($('#ftbl'));
  };

  const renderBulk = () => {
    const items = selEntries();
    const bar = $('#fbulk');
    bar.hidden = items.length === 0;
    if (!items.length) { bar.innerHTML = ''; return; }
    const media = items.filter((e) => e.media);
    const allMedia = media.length === items.length;
    const total = items.reduce((a, e) => a + e.size, 0);
    bar.innerHTML = `<span class="bulk-info"><b>${esc(t('rec_n_selected', { count: items.length }))}</b>${total ? ' · ' + fmtSize(total) : ''}</span><span class="grow"></span>
      <button class="btn sm" data-b="mv">⇄ ${esc(t('f_move'))}</button>
      <button class="btn sm" data-b="cp">⧉ ${esc(t('f_copy'))}</button>
      ${allMedia && media.length > 1 ? `<button class="btn sm" data-b="merge">⛓ ${esc(t('rec_merge'))}</button>` : ''}
      ${allMedia ? `<button class="btn sm" data-b="compress">🗜 ${esc(t('rec_compress'))}</button><button class="btn sm" data-b="restore">↩ ${esc(t('f_to_rec'))}</button>` : ''}
      <button class="btn sm" data-b="zip">🗜 ${esc(t('f_zip'))}</button>
      <button class="btn sm danger" data-b="del">🗑 ${esc(t('delete'))}</button>
      <button class="btn sm" data-b="clear">✕ ${esc(t('rec_clear_sel'))}</button>`;
  };

  const load = async () => {
    try { listing = await api('GET', '/files?path=' + enc(path)); } catch (e) {
      if (path) { location.hash = here(''); return; }
      throw e;
    }
    for (const p of [...sel]) if (!listing.entries.some((e) => e.path === p)) sel.delete(p);
    const sig = JSON.stringify(listing) + fmPrefs.q + fmPrefs.sort;
    if (sig !== lastSig && !dragPaths) { lastSig = sig; render(); }
  };
  const reload = async () => { lastSig = ''; await load(); refresh(); };

  const report = (res, okKey) => {
    const n = res.done.length;
    toast(t(okKey, { count: n }) + (res.failed.length ? ' · ' + t('f_failed', { count: res.failed.length }) + ': ' + res.failed[0].error : ''), res.failed.length > 0 && n === 0);
  };
  const transfer = guard(async (paths, dest, copy) => {
    report(await api('POST', copy ? '/files/copy' : '/files/move', { paths, dest }), copy ? 'f_copied' : 'f_moved');
    sel.clear(); await reload();
  });
  const pickAndTransfer = (paths, copy) => {
    const dirs = paths.filter((p) => byPath().get(p)?.dir);
    pickFolderDialog({ title: t(copy ? 'f_copy_to' : 'f_move_to'), confirm: t(copy ? 'f_copy_here' : 'f_move_here'), start: path, exclude: copy ? [] : dirs, onPick: (d) => transfer(paths, d, copy) });
  };
  const remove = guard(async (paths) => {
    const items = paths.map((p) => byPath().get(p)).filter(Boolean);
    const msg = items.length === 1 ? t('f_delete_one', { name: items[0].name }) : t('f_delete_many', { count: items.length, size: fmtSize(items.reduce((a, e) => a + e.size, 0)) });
    if (!confirm(msg + (items.some((e) => e.dir) ? '\n\n' + t('f_delete_folder_warn') : ''))) return;
    report(await api('POST', '/files/delete', { paths }), 'f_deleted');
    sel.clear(); await reload();
  });
  const nameDialog = (title, value, okLabel, onOk, selectStem) => {
    const m = openModal({ title, body: `<div class="field"><input type="text" id="fnm" value="${esc(value)}" maxlength="255" autocomplete="off"></div>`,
      footer: `<button class="btn" data-close>${esc(t('cancel'))}</button><button class="btn primary" id="fnm-ok">${esc(okLabel)}</button>` });
    const inp = $('#fnm', m);
    const go = guard(async () => { await onOk(inp.value.trim()); closeModal(); });
    $('#fnm-ok', m).onclick = go;
    inp.onkeydown = (e) => { if (e.key === 'Enter') go(); };
    inp.focus();
    const dot = selectStem ? value.lastIndexOf('.') : -1;
    inp.setSelectionRange(0, dot > 0 ? dot : value.length);
  };

  /* uploads: one request per file with a progress bar */
  const upload = async (files, dest) => {
    files = [...files].filter((f) => f.size > 0);
    if (!files.length || busyUpload) return;
    busyUpload = true;
    let ok = 0;
    for (const [i, f] of files.entries()) {
      const bar = $('#fprog');
      const paint = (pct) => { if (bar) bar.innerHTML = `<div class="card fm-up"><div class="small">${esc(t('f_uploading', { name: f.name, n: i + 1, total: files.length }))}</div><div class="progress"><i style="width:${pct}%"></i></div></div>`; };
      paint(0);
      try {
        await new Promise((resolve, reject) => {
          const x = new window.XMLHttpRequest();
          x.open('POST', `api/files/upload?path=${enc(dest)}&name=${enc(f.name)}`);
          x.upload.onprogress = (e) => { if (e.lengthComputable) paint(Math.round((e.loaded / e.total) * 100)); };
          x.onload = () => {
            if (x.status === 401) { location.href = 'login.html'; return; }
            if (x.status < 300) resolve(); else { let m = x.statusText; try { m = JSON.parse(x.responseText).error || m; } catch { /* ignore */ } reject(new Error(f.name + ': ' + m)); }
          };
          x.onerror = () => reject(new Error(f.name + ': network error'));
          x.send(f);
        });
        ok++;
      } catch (e) { toast(e.message, true); }
    }
    busyUpload = false;
    if ($('#fprog')) $('#fprog').innerHTML = '';
    if (ok) toast(t('f_uploaded', { count: ok }));
    if ($('#ftbl')) await reload();
  };

  /* ---- events */
  $('#fq').oninput = (e) => { fmPrefs.q = e.target.value; render(); };
  $('#fso').onchange = (e) => { fmPrefs.sort = e.target.value; render(); };
  $('#fnew').onclick = () => nameDialog(t('f_new_folder'), '', t('f_create'), async (name) => {
    await api('POST', '/files/mkdir', { path, name }); toast(t('f_folder_created')); await reload();
  });
  $('#fup').onclick = () => $('#ffile').click();
  $('#ffile').onchange = (e) => { upload(e.target.files, path); e.target.value = ''; };

  $('#ftbl').addEventListener('change', (e) => {
    const cb = e.target;
    if (cb.id === 'fall') { shown().forEach((x) => (cb.checked ? sel.add(x.path) : sel.delete(x.path))); render(); }
    else if (cb.dataset.sel !== undefined) { cb.checked ? sel.add(cb.dataset.sel) : sel.delete(cb.dataset.sel); render(); }
  });
  $('#ftbl').addEventListener('click', guard(async (e) => {
    const open = e.target.closest('[data-open]');
    const b = e.target.closest('[data-a]');
    const m = byPath();
    if (open) {
      const en = m.get(open.dataset.open);
      if (!en) return;
      if (en.dir) location.hash = here(en.path);
      else if (en.media) playerModal({ ref: ref(en.path), label: en.name, ext: en.ext });
      else window.open(`api/files/download/${encPath(en.path)}`, '_blank', 'noopener');
      return;
    }
    if (!b) return;
    const en = m.get(b.dataset.p);
    if (!en) return;
    switch (b.dataset.a) {
      case 'play': playerModal({ ref: ref(en.path), label: en.name, ext: en.ext }); break;
      case 'chat': chatDialog(en.name, en.chat, (f, dl) => `api/files/chat/${f}/${encPath(en.path)}${dl ? '?dl=1' : ''}`); break;
      case 'trim': trimModal({ ref: ref(en.path), label: en.name, ext: en.ext }); break;
      case 'moments': momentsModal({ ref: ref(en.path), label: en.name }); break;
      case 'ren': nameDialog(t('f_rename'), en.name, t('f_rename'), async (name) => {
        if (name === en.name) return;
        await api('POST', '/files/rename', { path: en.path, name }); await reload();
      }, !en.dir); break;
      case 'mv': pickAndTransfer([en.path], false); break;
      case 'del': remove([en.path]); break;
    }
  }));

  $('#fbulk').addEventListener('click', guard(async (e) => {
    const b = e.target.closest('[data-b]');
    if (!b) return;
    const items = selEntries();
    const paths = items.map((x) => x.path);
    const asRecs = () => items.map((x) => ({ name: ref(x.path), label: x.name, started: x.started, ext: x.ext, streamer: x.streamer, size: x.size }));
    const done = () => { sel.clear(); reload(); };
    switch (b.dataset.b) {
      case 'clear': sel.clear(); render(); break;
      case 'mv': pickAndTransfer(paths, false); break;
      case 'cp': pickAndTransfer(paths, true); break;
      case 'del': remove(paths); break;
      case 'merge': mergeDialog(asRecs(), done); break;
      case 'compress': compressDialog(asRecs(), done); break;
      case 'restore': report(await api('POST', '/files/restore', { paths }), 'f_restored'); sel.clear(); await reload(); break;
      case 'zip': { const a = document.createElement('a'); a.href = 'api/files/zip?' + paths.map((p) => 'path=' + enc(p)).join('&'); a.download = ''; document.body.append(a); a.click(); a.remove(); break; }
    }
  }));

  /* ---- drag & drop: rows / breadcrumbs as targets for moves, any folder or the list for uploads */
  const hasFiles = (e) => [...(e.dataTransfer?.types || [])].includes('Files');
  const dropTarget = (e) => e.target.closest('[data-drop]');
  const view = $('#view');
  view.addEventListener('dragstart', (e) => {
    const row = e.target.closest?.('.fm-row[data-p]');
    if (!row) return;
    dragPaths = sel.has(row.dataset.p) ? [...sel] : [row.dataset.p];
    e.dataTransfer.effectAllowed = 'copyMove';
    e.dataTransfer.setData('text/plain', dragPaths.join('\n'));
  });
  view.addEventListener('dragend', () => { dragPaths = null; $$('.dropping').forEach((x) => x.classList.remove('dropping')); });
  view.addEventListener('dragover', (e) => {
    if (!dragPaths && !hasFiles(e)) return;
    e.preventDefault();
    $$('.dropping').forEach((x) => x.classList.remove('dropping'));
    const tg = dropTarget(e);
    const ok = tg && !(dragPaths && dragPaths.some((p) => tg.dataset.drop === p || tg.dataset.drop.startsWith(p + '/')));
    (ok ? tg : $('#ftbl')).classList.add('dropping');
    e.dataTransfer.dropEffect = dragPaths ? 'move' : 'copy';
  });
  view.addEventListener('dragleave', (e) => { if (!view.contains(e.relatedTarget)) $$('.dropping').forEach((x) => x.classList.remove('dropping')); });
  view.addEventListener('drop', (e) => {
    if (!dragPaths && !hasFiles(e)) return;
    e.preventDefault();
    $$('.dropping').forEach((x) => x.classList.remove('dropping'));
    const tg = dropTarget(e);
    const dest = tg ? tg.dataset.drop : path;
    if (dragPaths) {
      const paths = dragPaths; dragPaths = null;
      if (tg && !paths.some((p) => dest === p || dest.startsWith(p + '/'))) transfer(paths, dest, e.altKey || e.ctrlKey);
    } else upload(e.dataTransfer.files, dest);
  });

  render();
  load().catch(() => {});
  return { update: load };
}

/* ------------------------------------------------------ settings view */
const SET_TABS = ['general', 'auth', 'notifications', 'telegram', 'ftp', 'storage', 'tools', 'stats', 'system', 'log', 'updates'];
const settingsTabLabel = (k) => t('set_tab_' + k);

function settingsView(tab) {
  tab = SET_TABS.includes(tab) ? tab : 'general';
  const alive = { stop: false, timers: [] };
  const view = { destroy() { alive.stop = true; alive.timers.forEach(clearTimeout); } };
  $('#view').innerHTML = `<div class="settings">
    <h2>${esc(t('set_title'))}</h2>
    <div class="tabs" role="tablist">${SET_TABS.map((k) => `<a role="tab" href="#/settings/${k}" class="tab${k === tab ? ' active' : ''}" aria-selected="${k === tab}">${esc(settingsTabLabel(k))}${k === 'updates' && state.update?.available ? '<i class="dot"></i>' : ''}</a>`).join('')}</div>
    <div id="stab" class="stab"><div class="loading muted">${esc(t('loading'))}</div></div></div>`;
  const body = $('#stab');
  $('.tabs .tab.active')?.scrollIntoView({ inline: 'center', block: 'nearest' });
  (async () => {
    settings = await api('GET', '/settings');
    if (alive.stop) return;
    if (tab === 'updates') return updatesTab(body, alive);
    if (tab === 'stats') return statsTab(body, alive);
    if (tab === 'notifications') return notificationsTab(body, alive);
    if (tab === 'telegram') return telegramTab(body, alive);
    if (tab === 'ftp') return ftpTab(body, alive);
    if (tab === 'storage') return storageTab(body, alive);
    if (tab === 'system') return systemTab(body, alive);
    if (tab === 'log') return logTab(body, alive);
    const ver = await api('GET', '/version');
    if (alive.stop) return;
    const v = (id) => $(id).value;
    const saveBar = `<div class="row"><button class="btn primary" id="s-save">${esc(t('save'))}</button></div>`;
    const save = (collect) => ($('#s-save').onclick = guard(async () => {
      const b = collect();
      settings = await api('PUT', '/settings', b);
      toast(t('saved')); settingsView(tab);
    }));
    const reload = guard(async () => settingsView(tab));
    if (tab === 'general') {
      body.innerHTML = `<fieldset class="card"><legend>${esc(t('set_defaults'))}</legend>
        <div class="two">
          <div class="field"><label>${esc(t('set_def_quality'))}</label><input type="text" id="s-q" value="${esc(settings.default_quality)}"><span class="muted small">${esc(t('ch_quality_hint'))}</span></div>
          <div class="field"><label>${esc(t('set_def_interval'))}</label><input type="number" min="15" id="s-iv" value="${settings.default_interval}"></div>
        </div>
        <div class="field"><label>${esc(t('set_def_template'))}</label><input type="text" id="s-tpl" value="${esc(settings.default_template)}"><span class="muted small">${esc(t('ch_template_hint'))}</span></div>
        <label class="check"><input type="checkbox" id="s-remux" ${settings.remux_after ? 'checked' : ''}> ${esc(t('set_remux'))}</label>
      </fieldset>
      <fieldset class="card"><legend>💬 ${esc(t('chat_settings'))}</legend>
        <div class="muted small" style="margin-bottom:8px">${esc(t('chat_settings_hint'))}</div>
        <label class="check"><input type="checkbox" id="s-chatall" ${settings.chat_all ? 'checked' : ''}> ${esc(t('chat_all'))}</label>
        <div class="field" style="margin-top:10px"><label>${esc(t('chat_formats'))}</label>
          <div id="s-chatfmt">${['txt', 'jsonl', 'srt'].map((f) => `<label class="check"><input type="checkbox" data-f="${f}" ${(settings.chat_formats || ['txt']).includes(f) ? 'checked' : ''}> <span><b>.${f}</b> — ${esc(t('chat_fmt_' + f))}</span></label>`).join('')}</div></div>
      </fieldset>
      <fieldset class="card"><legend>${esc(t('cmp_settings'))}</legend>
        <div class="muted small" style="margin-bottom:8px">${esc(t('cmp_settings_hint'))}</div>
        <div class="two">
          <div class="field"><label>${esc(t('cmp_codec'))}</label><select id="s-ccodec"><option value="h264" ${settings.compress_codec === 'h265' ? '' : 'selected'}>H.264</option><option value="h265" ${settings.compress_codec === 'h265' ? 'selected' : ''}>H.265 / HEVC</option></select></div>
          <div class="field"><label>${esc(t('cmp_level'))}</label><select id="s-clevel">${['light', 'balanced', 'strong'].map((k) => `<option value="${k}" ${settings.compress_level === k ? 'selected' : ''}>${esc(t('cmp_level_' + k))}</option>`).join('')}</select></div>
        </div>
        <div class="two">
          <div class="field"><label>${esc(t('cmp_height'))}</label><select id="s-cheight">${[0, 1080, 720, 540, 480].map((h) => `<option value="${h}" ${settings.compress_height === h ? 'selected' : ''}>${h ? h + 'p' : esc(t('cmp_height_keep'))}</option>`).join('')}</select></div>
          <div class="field"><label>${esc(t('cmp_auto_days'))}</label><input type="number" min="0" max="3650" id="s-cdays" value="${settings.compress_auto_days || 0}"><span class="muted small">${esc(t('cmp_auto_hint'))}</span></div>
        </div>
      </fieldset>${saveBar}`;
      save(() => ({ chat_all: $('#s-chatall').checked, chat_formats: $$('#s-chatfmt [data-f]').filter((c) => c.checked).map((c) => c.dataset.f), compress_codec: v('#s-ccodec'), compress_level: v('#s-clevel'), compress_height: parseInt(v('#s-cheight'), 10) || 0, compress_auto_days: parseInt(v('#s-cdays'), 10) || 0, default_quality: v('#s-q'), default_interval: parseInt(v('#s-iv'), 10) || 60, default_template: v('#s-tpl'), remux_after: $('#s-remux').checked }));
      pageDirty = trackForm(body);
    } else if (tab === 'auth') {
      body.innerHTML = `<fieldset class="card"><legend>${esc(t('set_global_auth'))}</legend>
        <div class="field"><label>${esc(t('set_twitch_token'))}</label>
          <div class="row"><input type="password" id="s-token" class="grow" autocomplete="off" placeholder="${settings.has_twitch_token ? esc(t('token_keep')) : ''}">
          ${settings.has_twitch_token ? `<button class="btn sm danger" id="s-token-clear">${esc(t('remove_cookies'))}</button>` : ''}</div></div>
        <div class="field"><label>${esc(t('set_patreon'))}</label>
          <div class="row"><input type="password" id="s-patreon" class="grow" autocomplete="off" placeholder="${settings.has_patreon_session ? esc(t('token_keep')) : ''}">
          ${settings.has_patreon_session ? `<button class="btn sm danger" id="s-patreon-clear">${esc(t('remove_cookies'))}</button>` : ''}</div>
          <span class="muted small">${esc(t('set_patreon_hint'))}</span></div>
        <div class="field"><label>${esc(t('set_global_cookies'))}</label>
          <div class="row"><span class="badge">${settings.has_cookies ? '🟢 ' + esc(t('cookie_loaded')) : '⚪ ' + esc(t('cookie_none'))}</span>
            <button class="btn sm" id="s-ck-up">${esc(t('upload_cookies'))}</button>
            ${settings.has_cookies ? `<button class="btn sm danger" id="s-ck-rm">${esc(t('remove_cookies'))}</button>` : ''}
            <input type="file" id="s-ck-file" accept=".txt,text/plain" hidden></div></div>
        <div class="field"><label>${esc(t('set_proxy'))}</label><input type="text" id="s-proxy" value="${esc(settings.proxy)}" placeholder="http://user:pass@host:port"></div>
      </fieldset>${saveBar}`;
      save(() => { const b = { proxy: v('#s-proxy') }; if (v('#s-token')) b.twitch_token = v('#s-token'); if (v('#s-patreon')) b.patreon_session = v('#s-patreon'); return b; });
      const clr = $('#s-token-clear');
      if (clr) clr.onclick = guard(async () => { if (!confirmDiscard(pageDirty)) return; await api('PUT', '/settings', { twitch_token: '' }); reload(); });
      const pclr = $('#s-patreon-clear');
      if (pclr) pclr.onclick = guard(async () => { if (!confirmDiscard(pageDirty)) return; await api('PUT', '/settings', { patreon_session: '' }); reload(); });
      $('#s-ck-up').onclick = () => { if (confirmDiscard(pageDirty)) $('#s-ck-file').click(); };
      $('#s-ck-file').onchange = guard(async (e) => {
        const f = e.target.files[0];
        if (f) { await api('PUT', '/settings/cookies', await f.text(), true); toast(t('saved')); reload(); }
      });
      const rm = $('#s-ck-rm');
      if (rm) rm.onclick = guard(async () => { if (!confirmDiscard(pageDirty)) return; await api('DELETE', '/settings/cookies'); reload(); });
      pageDirty = trackForm(body);
    } else {
      const tool = (name, x) => `<span class="badge ${x.found ? 'ok' : 'error'}">${esc(name)}: ${x.found ? esc(t('tool_found')) + ' — ' + esc(x.version || '') : esc(t('tool_missing'))}</span>`;
      body.innerHTML = `<fieldset class="card"><legend>${esc(t('set_tools'))}</legend>
        <div class="row">${tool('streamlink', ver.streamlink)} ${tool('ffmpeg', ver.ffmpeg)}</div>
        <div class="two">
          <div class="field"><label>${esc(t('set_streamlink_path'))}</label><input type="text" id="s-sl" value="${esc(settings.streamlink_bin)}" placeholder="streamlink"></div>
          <div class="field"><label>${esc(t('set_ffmpeg_path'))}</label><input type="text" id="s-ff" value="${esc(settings.ffmpeg_bin)}" placeholder="ffmpeg"></div>
        </div><div class="muted small">${esc(t('set_tools_hint'))}</div>
      </fieldset><div class="row">${'<button class="btn primary" id="s-save">' + esc(t('save')) + '</button>'}</div>`;
      save(() => ({ streamlink_bin: v('#s-sl'), ffmpeg_bin: v('#s-ff') }));
      pageDirty = trackForm(body);
    }
  })().catch((e) => toast(e.message, true));
  return view;
}

/* ---------------------------------------------------- statistics tab */
function fmtUptime(sec) {
  const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
  return d ? t('st_uptime_d', { d, h }) : h ? t('st_uptime_h', { h, m }) : t('st_uptime_m', { m });
}

const platformIcon = (name) => (PLATFORM_HUE[String(name).toLowerCase()] !== undefined || state.icons?.[String(name).toLowerCase()]) ? platformBadge(name) + ' ' : '';

/* Settings → Notifications: Gotify delivery */
function notificationsTab(body, alive) {
  const types = ['stream_live', 'stream_ended', 'rec_failed', 'auth_error', 'job_started', 'job_done', 'job_failed', 'disk_low', 'cleanup_done', 'update_available'];
  const sel = new Set(settings.gotify_types || types);
  const fmt = (d) => new Date(d).toLocaleString();
  const gl = settings.gotify_lang || lang;
  body.innerHTML = `<fieldset class="card"><legend>Gotify</legend>
    <div class="muted small" style="margin-bottom:8px">${esc(t('gotify_hint'))}</div>
    <label class="check"><input type="checkbox" id="g-on" ${settings.gotify_on ? 'checked' : ''}> ${esc(t('gotify_enable'))}</label>
    <div class="two" style="margin-top:10px">
      <div class="field"><label>${esc(t('gotify_url'))}</label><input type="url" id="g-url" value="${esc(settings.gotify_url)}" placeholder="https://gotify.example.com" autocomplete="off" inputmode="url"></div>
      <div class="field"><label>${esc(t('gotify_token'))}</label>
        <div class="row"><input type="password" id="g-token" class="grow" autocomplete="off" placeholder="${settings.has_gotify_token ? esc(t('token_keep')) : ''}">
        ${settings.has_gotify_token ? `<button class="btn sm danger" id="g-token-clear">${esc(t('remove_cookies'))}</button>` : ''}</div>
        <span class="muted small">${esc(t('gotify_token_hint'))}</span></div>
    </div>
    <div class="field"><label>${esc(t('gotify_lang'))}</label>
      <select id="g-lang">${languages.map((l) => `<option value="${l.code}" ${l.code === gl ? 'selected' : ''}>${esc(l.name)}</option>`).join('')}</select></div>
    <div class="field"><label>${esc(t('gotify_types'))}</label>
      <div class="row" style="gap:8px;margin-bottom:4px"><button class="btn sm" id="g-all" type="button">${esc(t('gotify_all'))}</button><button class="btn sm" id="g-none" type="button">${esc(t('gotify_none'))}</button></div>
      <div id="g-types">${types.map((k) => `<label class="check"><input type="checkbox" data-type="${k}" ${sel.has(k) ? 'checked' : ''}> ${notifIcon({ type: k })} ${esc(t('ntf_type_' + k))}</label>`).join('')}</div>
      <span class="muted small">${esc(t('gotify_types_hint'))}</span></div>
    <div id="g-status" class="muted small"></div>
  </fieldset>
  <div class="row"><button class="btn primary" id="g-save">${esc(t('save'))}</button><button class="btn" id="g-test">${esc(t('gotify_test'))}</button></div>`;

  const v = (id) => $(id).value.trim();
  const collect = () => {
    const b = { gotify_on: $('#g-on').checked, gotify_url: v('#g-url'), gotify_lang: $('#g-lang').value,
      gotify_types: $$('#g-types [data-type]').filter((c) => c.checked).map((c) => c.dataset.type) };
    if (v('#g-token')) b.gotify_token = v('#g-token');
    return b;
  };
  const status = async () => {
    try {
      const s = await api('GET', '/gotify');
      if (alive.stop) return;
      $('#g-status').textContent = s.last_error ? '⚠ ' + t('gotify_last_error') + ' (' + fmt(s.last_error_at) + '): ' + s.last_error
        : s.last_ok ? '✓ ' + t('gotify_last_ok') + ': ' + fmt(s.last_ok) : '';
    } catch { /* ignore */ }
  };
  status();
  $('#g-all').onclick = () => $$('#g-types [data-type]').forEach((c) => { c.checked = true; });
  $('#g-none').onclick = () => $$('#g-types [data-type]').forEach((c) => { c.checked = false; });
  $('#g-save').onclick = guard(async () => {
    settings = await api('PUT', '/settings', collect());
    toast(t('saved')); notificationsTab(body, alive);
  });
  const clr = $('#g-token-clear');
  if (clr) clr.onclick = guard(async () => {
    if (!confirmDiscard(pageDirty)) return;
    settings = await api('PUT', '/settings', { gotify_on: false, gotify_token: '' });
    toast(t('saved')); notificationsTab(body, alive);
  });
  $('#g-test').onclick = guard(async () => {
    const b = collect();
    await api('POST', '/gotify/test', { url: b.gotify_url, token: b.gotify_token, lang: b.gotify_lang });
    toast(t('gotify_test_ok')); status();
  });
  pageDirty = trackForm(body);
}

/* Settings → Telegram: bot token, allow-list, control switch, notification types */
function ftpTab(body, alive) {
  const host = location.hostname || 'server';
  body.innerHTML = `<fieldset class="card"><legend>FTP</legend>
    <div class="muted small" style="margin-bottom:8px">${esc(t('ftp_hint'))}</div>
    <label class="check"><input type="checkbox" id="ftp-on" ${settings.ftp_on ? 'checked' : ''}> ${esc(t('ftp_enable'))}</label>
    <div class="two" style="margin-top:10px">
      <div class="field"><label>${esc(t('ftp_user'))}</label><input type="text" id="ftp-user" autocomplete="off" value="${esc(settings.ftp_user || '')}"></div>
      <div class="field"><label>${esc(t('ftp_pass'))}</label>
        <input type="password" id="ftp-pass" autocomplete="new-password" placeholder="${settings.has_ftp_pass ? esc(t('token_keep')) : ''}"></div>
    </div>
    <div class="two">
      <div class="field"><label>${esc(t('ftp_port'))}</label><input type="number" id="ftp-port" min="1" max="65535" value="${settings.ftp_port || 2121}"></div>
      <div class="field"><label>${esc(t('ftp_passive'))}</label><input type="text" id="ftp-passive" placeholder="50000-50100" value="${esc(settings.ftp_passive || '')}"></div>
    </div>
    <div class="field"><label>${esc(t('ftp_public_ip'))}</label><input type="text" id="ftp-ip" placeholder="203.0.113.5" value="${esc(settings.ftp_public_ip || '')}">
      <span class="muted small">${esc(t('ftp_ports_hint'))}</span></div>
    <label class="check"><input type="checkbox" id="ftp-ro" ${settings.ftp_readonly ? 'checked' : ''}> <span>${esc(t('ftp_readonly'))}<br><span class="muted small">${esc(t('ftp_readonly_hint'))}</span></span></label>
    <label class="check"><input type="checkbox" id="ftp-tls" ${settings.ftp_require_tls ? 'checked' : ''}> <span>${esc(t('ftp_require_tls'))}<br><span class="muted small">${esc(t('ftp_require_tls_hint'))}</span></span></label>
    <div id="ftp-status" class="muted small"></div>
  </fieldset>
  <div class="row"><button class="btn primary" id="ftp-save">${esc(t('save'))}</button></div>`;
  const status = async () => {
    try {
      const s = await api('GET', '/ftp');
      if (alive.stop) return;
      const parts = [];
      if (s.error) parts.push(`⚠ ${esc(s.error)}`);
      else if (s.running) {
        parts.push(`✓ ${esc(t('ftp_running', { n: s.sessions }))}`);
        parts.push(`<code>ftp://${esc(settings.ftp_user || 'user')}@${esc(host)}:${s.port}/</code>`);
        if (s.fingerprint) parts.push(`${esc(t('ftp_fp'))}: <code style="word-break:break-all">${esc(s.fingerprint)}</code>`);
      } else parts.push(esc(t('ftp_stopped')));
      $('#ftp-status').innerHTML = parts.join('<br>');
    } catch { /* ignore */ }
  };
  status();
  const timer = setInterval(status, 4000);
  alive.timers.push(timer);
  $('#ftp-save').onclick = guard(async () => {
    const b = { ftp_on: $('#ftp-on').checked, ftp_user: $('#ftp-user').value.trim(), ftp_port: parseInt($('#ftp-port').value, 10) || 2121,
      ftp_passive: $('#ftp-passive').value.trim(), ftp_public_ip: $('#ftp-ip').value.trim(),
      ftp_readonly: $('#ftp-ro').checked, ftp_require_tls: $('#ftp-tls').checked };
    if ($('#ftp-pass').value) b.ftp_pass = $('#ftp-pass').value;
    settings = await api('PUT', '/settings', b);
    toast(t('saved')); ftpTab(body, alive);
    setTimeout(status, 2500);
  });
  pageDirty = trackForm(body);
}

function storageTab(body, alive) {
  const num = (id) => Math.max(0, parseInt($(id).value, 10) || 0);
  body.innerHTML = `<fieldset class="card"><legend>${esc(t('set_tab_storage'))}</legend>
    <div class="muted small" style="margin-bottom:8px">${esc(t('stor_hint'))}</div>
    <div id="stor-disk" class="muted small"></div>
    <div class="two" style="margin-top:10px">
      <div class="field"><label>${esc(t('stor_days'))}</label><input type="number" id="st-days" min="0" value="${settings.retain_days || 0}"><span class="muted small">${esc(t('stor_days_hint'))}</span></div>
      <div class="field"><label>${esc(t('stor_maxgb'))}</label><input type="number" id="st-max" min="0" value="${settings.retain_max_gb || 0}"><span class="muted small">${esc(t('stor_maxgb_hint'))}</span></div>
    </div>
    <div class="two">
      <div class="field"><label>${esc(t('stor_minfree'))}</label><input type="number" id="st-free" min="0" value="${settings.min_free_gb || 0}"></div>
      <div class="field"><label>${esc(t('stor_action'))}</label><select id="st-act">
        <option value="warn" ${settings.min_free_action !== 'clean' ? 'selected' : ''}>${esc(t('stor_act_warn'))}</option>
        <option value="clean" ${settings.min_free_action === 'clean' ? 'selected' : ''}>${esc(t('stor_act_clean'))}</option></select></div>
    </div>
    <label class="check"><input type="checkbox" id="st-auto" ${settings.retain_auto ? 'checked' : ''}> <span>${esc(t('stor_auto'))}<br><span class="muted small">${esc(t('stor_auto_hint'))}</span></span></label>
  </fieldset>
  <div class="row"><button class="btn primary" id="st-save">${esc(t('save'))}</button>
    <button class="btn" id="st-prev">${esc(t('stor_preview'))}</button>
    <button class="btn danger" id="st-run">${esc(t('stor_run'))}</button></div>
  <div id="st-plan"></div>`;
  const q = () => `?days=${num('#st-days')}&max_gb=${num('#st-max')}&min_free_gb=${num('#st-free')}&min_free_action=${$('#st-act').value}`;
  const disk = (d) => { $('#stor-disk').textContent = d ? t('stor_disk', { free: fmtSize(d.free), total: fmtSize(d.total) }) : ''; };
  const preview = async () => {
    const r = await api('GET', '/cleanup' + q());
    if (alive.stop) return;
    disk(r.disk);
    const p = r.plan;
    if (!p.count) { $('#st-plan').innerHTML = `<div class="card muted">${esc(t('stor_nothing', { count: p.lib_count, size: fmtSize(p.lib_size) }))}</div>`; return; }
    $('#st-plan').innerHTML = `<div class="card"><div>${esc(t('stor_plan', { count: p.count, size: fmtSize(p.size) }))}</div>
      <ul class="plist">${p.items.slice(0, 100).map((i) => `<li><span class="name">${esc(i.name)}</span> <span class="muted small">${esc(new Date(i.mod_time).toLocaleDateString())} · ${fmtSize(i.size)} · ${esc(t('stor_why_' + i.reason))}</span></li>`).join('')}</ul>
      ${p.items.length > 100 ? `<div class="muted small">… +${p.items.length - 100}</div>` : ''}</div>`;
  };
  api('GET', '/cleanup').then((r) => !alive.stop && disk(r.disk)).catch(() => {});
  $('#st-prev').onclick = guard(preview);
  $('#st-save').onclick = guard(async () => {
    settings = await api('PUT', '/settings', { retain_days: num('#st-days'), retain_max_gb: num('#st-max'), min_free_gb: num('#st-free'),
      min_free_action: $('#st-act').value, retain_auto: $('#st-auto').checked });
    toast(t('saved')); storageTab(body, alive);
  });
  $('#st-run').onclick = guard(async () => {
    if (!confirm(t('stor_run_confirm'))) return;
    settings = await api('PUT', '/settings', { retain_days: num('#st-days'), retain_max_gb: num('#st-max'), min_free_gb: num('#st-free'),
      min_free_action: $('#st-act').value, retain_auto: $('#st-auto').checked });
    const r = await api('POST', '/cleanup/run');
    toast(t('stor_done', { count: r.deleted, size: fmtSize(r.freed) }));
    storageTab(body, alive);
  });
  pageDirty = trackForm(body);
}

function telegramTab(body, alive) {
  const types = ['stream_live', 'stream_ended', 'rec_failed', 'auth_error', 'job_started', 'job_done', 'job_failed', 'disk_low', 'cleanup_done', 'update_available'];
  const sel = new Set(settings.telegram_types || types);
  const gl = settings.telegram_lang || lang;
  const fmt = (d) => new Date(d).toLocaleString();
  body.innerHTML = `<fieldset class="card"><legend>Telegram</legend>
    <div class="muted small" style="margin-bottom:8px">${esc(t('tgs_hint'))}</div>
    <label class="check"><input type="checkbox" id="tg-on" ${settings.telegram_on ? 'checked' : ''}> ${esc(t('tgs_enable'))}</label>
    <div class="field" style="margin-top:10px"><label>${esc(t('tgs_token'))}</label>
      <div class="row"><input type="password" id="tg-token" class="grow" autocomplete="off" placeholder="${settings.has_telegram_token ? esc(t('token_keep')) : '123456:ABC-DEF…'}">
      ${settings.has_telegram_token ? `<button class="btn sm danger" id="tg-token-clear">${esc(t('remove_cookies'))}</button>` : ''}</div>
      <span class="muted small">${esc(t('tgs_token_hint'))}</span></div>
    <div class="field"><label>${esc(t('tgs_users'))}</label>
      <textarea id="tg-users" rows="3" inputmode="numeric" placeholder="123456789">${esc((settings.telegram_users || []).join('\n'))}</textarea>
      <span class="muted small">${esc(t('tgs_users_hint'))}</span>
      <div id="tg-nousers" class="errtxt small" ${(settings.telegram_users || []).length ? 'hidden' : ''}>${esc(t('tgs_no_users'))}</div></div>
    <label class="check"><input type="checkbox" id="tg-control" ${settings.telegram_control ? 'checked' : ''}> <span>${esc(t('tgs_control'))}<br><span class="muted small">${esc(t('tgs_control_hint'))}</span></span></label>
    <div class="field" style="margin-top:10px"><label>${esc(t('tgs_lang'))}</label>
      <select id="tg-lang">${languages.map((l) => `<option value="${l.code}" ${l.code === gl ? 'selected' : ''}>${esc(l.name)}</option>`).join('')}</select></div>
    <div class="field"><label>${esc(t('tgs_types'))}</label>
      <div class="row" style="gap:8px;margin-bottom:4px"><button class="btn sm" id="tg-all" type="button">${esc(t('gotify_all'))}</button><button class="btn sm" id="tg-none" type="button">${esc(t('gotify_none'))}</button></div>
      <div id="tg-types">${types.map((k) => `<label class="check"><input type="checkbox" data-type="${k}" ${sel.has(k) ? 'checked' : ''}> ${notifIcon({ type: k })} ${esc(t('ntf_type_' + k))}</label>`).join('')}</div>
      <span class="muted small">${esc(t('tgs_types_hint'))}</span></div>
    <div id="tg-status" class="muted small"></div>
  </fieldset>
  <div class="row"><button class="btn primary" id="tg-save">${esc(t('save'))}</button><button class="btn" id="tg-test">${esc(t('tgs_test'))}</button></div>`;

  const val = (id) => $(id).value.trim();
  const parseUsers = () => {
    const parts = val('#tg-users').split(/[\s,;]+/).filter(Boolean);
    if (parts.some((p) => !/^\d{1,15}$/.test(p) || Number(p) <= 0)) throw new Error(t('tgs_users') + ': ' + parts.find((p) => !/^\d{1,15}$/.test(p) || Number(p) <= 0));
    return [...new Set(parts.map(Number))];
  };
  const collect = () => {
    const b = { telegram_on: $('#tg-on').checked, telegram_users: parseUsers(), telegram_control: $('#tg-control').checked,
      telegram_lang: $('#tg-lang').value, telegram_types: $$('#tg-types [data-type]').filter((c) => c.checked).map((c) => c.dataset.type) };
    if (val('#tg-token')) b.telegram_token = val('#tg-token');
    return b;
  };
  const status = async () => {
    try {
      const s = await api('GET', '/telegram');
      if (alive.stop) return;
      const parts = [];
      if (s.username) parts.push(`${t('tgs_bot')}: <a href="https://t.me/${esc(s.username)}" target="_blank" rel="noopener">@${esc(s.username)}</a>`);
      if (s.last_error) parts.push(`⚠ ${esc(t('tgs_last_error'))} (${esc(fmt(s.last_error_at))}): ${esc(s.last_error)}`);
      else if (s.last_ok) parts.push(`✓ ${esc(t('tgs_last_ok'))}: ${esc(fmt(s.last_ok))}`);
      if (s.sent) parts.push(esc(t('tgs_sent', { n: s.sent })));
      $('#tg-status').innerHTML = parts.join('<br>');
    } catch { /* ignore */ }
  };
  status();
  clearTimeout(alive.tgTimer);
  alive.tgTimer = setInterval(status, 10000);
  alive.timers.push(alive.tgTimer);
  $('#tg-users').oninput = () => { $('#tg-nousers').hidden = val('#tg-users') !== ''; };
  $('#tg-all').onclick = () => $$('#tg-types [data-type]').forEach((c) => { c.checked = true; });
  $('#tg-none').onclick = () => $$('#tg-types [data-type]').forEach((c) => { c.checked = false; });
  $('#tg-save').onclick = guard(async () => {
    settings = await api('PUT', '/settings', collect());
    toast(t('saved')); telegramTab(body, alive);
  });
  const clr = $('#tg-token-clear');
  if (clr) clr.onclick = guard(async () => {
    if (!confirmDiscard(pageDirty)) return;
    settings = await api('PUT', '/settings', { telegram_on: false, telegram_token: '' });
    toast(t('saved')); telegramTab(body, alive);
  });
  $('#tg-test').onclick = guard(async () => {
    const r = await api('POST', '/telegram/test', { token: val('#tg-token') || undefined, lang: $('#tg-lang').value });
    let m = t('tgs_test_ok', { bot: r.username, n: r.sent_to.length });
    if (r.failed_to.length) m += t('tgs_test_fail', { ids: r.failed_to.join(', ') });
    toast(m, r.failed_to.length > 0); status();
  });
  pageDirty = trackForm(body);
}

/* Settings → System: health checks + monitoring (Prometheus / Grafana) */
function systemTab(body, alive) {
  const later = (fn, ms) => { const id = setTimeout(fn, ms); alive.timers.push(id); };
  const ICON = { ok: '🟢', warn: '🟡', error: '🔴' };
  const base = location.origin + location.pathname.replace(/[^/]*$/, '');
  const scrape = `scrape_configs:\n  - job_name: streamlink-studio\n    metrics_path: /metrics\n    authorization:\n      credentials: <STUDIO_METRICS_TOKEN>\n    static_configs:\n      - targets: ['${location.host}']`;
  body.innerHTML = `<fieldset class="card"><legend>${esc(t('hc_title'))}</legend><div id="hc"><div class="muted">${esc(t('loading'))}</div></div></fieldset>
    <fieldset class="card"><legend>${esc(t('pwa_title'))}</legend><div id="pwa-card"></div></fieldset>
    <fieldset class="card"><legend>${esc(t('mon_title'))}</legend>
      <div class="muted small" style="margin-bottom:8px">${esc(t('mon_hint'))}</div>
      <div class="field"><label>${esc(t('mon_metrics_url'))}</label><div class="cmd"><code>${esc(base)}metrics</code><button class="btn sm" data-copy="${esc(base)}metrics">${esc(t('upd_copy'))}</button></div></div>
      <div class="field"><label>${esc(t('mon_scrape'))}</label><pre class="snippet">${esc(scrape)}</pre><button class="btn sm" data-copy="${esc(scrape)}">${esc(t('upd_copy'))}</button>
        <div class="muted small" style="margin-top:6px">${esc(t('mon_token_hint'))}</div></div>
      <div class="field"><label>${esc(t('mon_grafana'))}</label>
        <div class="row"><a class="btn sm" href="grafana/streamlink-studio-dashboard.json" download>⬇ ${esc(t('mon_grafana_dl'))}</a></div>
        <span class="muted small">${esc(t('mon_grafana_hint'))}</span></div>
    </fieldset>`;
  const renderPwa = () => {
    const el = $('#pwa-card');
    if (!el || alive.stop) return;
    const st = installState();
    let html = `<div class="muted small" style="margin-bottom:8px">${esc(t('pwa_hint'))}</div>`;
    if (st.standalone) html += `<div>✓ ${esc(t('pwa_installed'))}</div>`;
    else if (st.canInstall) html += `<button class="btn primary" id="pwa-install">⬇ ${esc(t('pwa_install'))}</button>`;
    else if (st.ios) html += `<div class="small">${esc(t('pwa_ios'))}</div>`;
    else if (!st.secure) html += `<div class="small">${esc(t('pwa_need_https'))}</div>`;
    else html += `<div class="small">${esc(t('pwa_menu'))}</div>`;
    el.innerHTML = html;
    const b = $('#pwa-install', el);
    if (b) b.onclick = async () => { await promptInstall(); renderPwa(); };
  };
  renderPwa();
  onInstallChange(renderPwa);
  body.addEventListener('click', (e) => {
    const b = e.target.closest('[data-copy]');
    if (b) navigator.clipboard?.writeText(b.dataset.copy).then(() => toast(t('copied')), () => {});
  });
  const load = async () => {
    if (alive.stop) return;
    try {
      const h = await api('GET', '/health');
      if (alive.stop) return;
      const label = (c) => { const k = 'hc_' + c.id; const l = t(k); return l === k ? c.id : l; };
      $('#hc').innerHTML = `<div class="hc-overall ${h.status}">${ICON[h.status]} ${esc(t('hc_overall_' + h.status))} <span class="muted small">· ${esc(t('hc_uptime'))}: ${esc(fmtDuration(h.uptime_seconds))}</span></div>
        <ul class="hc-list">${h.checks.map((c) => `<li class="${c.status}"><span>${ICON[c.status]}</span><b>${esc(label(c))}</b><span class="muted small">${esc(c.detail || '')}</span></li>`).join('')}</ul>`;
    } catch (e) { if (!alive.stop) $('#hc').innerHTML = `<div class="errtxt">${esc(e.message)}</div>`; }
    later(load, 10000);
  };
  load();
}

function fmtDuration(sec) {
  sec = Math.max(0, Math.round(sec));
  const d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
  return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m ${sec % 60}s`;
}

/* Settings → Log: what streamlink / ffmpeg reported */
function logTab(body, alive) {
  const f = { channel: '', level: 'info' };
  let sig = '';
  const LV = { info: 'ℹ️', warn: '⚠️', error: '❌' };
  body.innerHTML = `<div class="row filters" style="margin-bottom:10px">
      <select id="lg-ch"></select>
      <select id="lg-lv">${['info', 'warn', 'error'].map((k) => `<option value="${k}">${esc(t('log_lv_' + k))}</option>`).join('')}</select>
      <span class="grow"></span>
      <button class="btn sm" id="lg-reload">↻ ${esc(t('log_refresh'))}</button>
      <button class="btn sm danger" id="lg-clear">🗑 ${esc(t('ntf_clear'))}</button></div>
    <div class="muted small" style="margin-bottom:8px">${esc(t('log_hint'))}</div>
    <div id="lg-list"></div>`;
  const load = async () => {
    if (alive.stop) return;
    try {
      const q = new URLSearchParams({ level: f.level, limit: '300' });
      if (f.channel) q.set('channel', f.channel);
      const r = await api('GET', '/events?' + q);
      if (alive.stop) return;
      const chSel = $('#lg-ch');
      const opts = `<option value="">${esc(t('log_all_channels'))}</option>` + r.channels.map((c) => `<option value="${esc(c.id)}" ${c.id === f.channel ? 'selected' : ''}>${esc(c.name)}</option>`).join('');
      if (chSel.innerHTML !== opts) chSel.innerHTML = opts;
      const s = JSON.stringify(r.items);
      if (s !== sig) {
        sig = s;
        $('#lg-list').innerHTML = r.items.length ? r.items.map((e) => `<div class="card logrow ${e.level}">
          <div class="lg-head"><span>${LV[e.level] || ''}</span>${e.platform ? platformBadge(e.platform) : ''}<b>${esc(e.channel || t('log_system'))}</b>
            <span class="grow"></span><span class="muted small">${esc(new Date(e.last || e.time).toLocaleString())}</span></div>
          <div class="lg-msg">${esc(e.msg)}${e.count > 1 ? ` <span class="badge">×${e.count}</span>` : ''}</div>
          ${e.detail ? `<details><summary class="muted small">${esc(t('log_details'))}</summary><pre class="lg-detail">${esc(e.detail)}</pre></details>` : ''}</div>`).join('')
          : `<div class="card"><div class="empty">${esc(t('log_none'))}</div></div>`;
      }
    } catch (e) { toast(e.message, true); }
    alive.timers.push(setTimeout(load, 5000));
  };
  $('#lg-ch').onchange = (e) => { f.channel = e.target.value; sig = ''; load(); };
  $('#lg-lv').onchange = (e) => { f.level = e.target.value; sig = ''; load(); };
  $('#lg-reload').onclick = () => { sig = ''; load(); };
  $('#lg-clear').onclick = guard(async () => {
    if (!confirm(t('log_clear_confirm'))) return;
    await api('DELETE', '/events'); sig = ''; load();
  });
  load();
}

function statsTab(body, alive) {
  const bars = (items, total) => items.length ? `<div class="hbars">${items.map((g) => `<div class="hbar">
      <div class="hbar-top"><span class="hbar-name">${platformIcon(g.name)}${esc(g.name)}</span><span class="muted small">${esc(t('st_files_n', { count: g.count }))} · ${fmtSize(g.size)}</span></div>
      <div class="meter"><i style="width:${total ? Math.max(2, (g.size / total) * 100) : 0}%"></i></div></div>`).join('')}</div>` : `<div class="muted">${esc(t('st_no_data'))}</div>`;

  async function load() {
    const s = await api('GET', '/stats');
    if (alive.stop) return;
    const d = s.disk, lib = s.library, sys = s.system;
    const pct = d && d.total ? Math.round((d.used / d.total) * 100) : 0;
    const level = pct >= 90 ? 'bad' : pct >= 75 ? 'warn' : 'ok';
    const libPct = d && d.total ? Math.min(100, (lib.size / d.total) * 100) : 0;
    const otherPct = d && d.total ? Math.max(0, pct - libPct) : 0;
    const maxDay = Math.max(1, ...s.days.map((x) => x.size));
    const memUsed = sys.mem_total ? sys.mem_total - sys.mem_avail : 0;
    const left = s.days_left > 0 ? (s.days_left > 3650 ? t('st_days_left_many') : t('st_days_left', { days: Math.floor(s.days_left) })) : t('st_days_left_unknown');
    body.innerHTML = `
      <fieldset class="card"><legend>${esc(t('st_disk'))}</legend>
        ${d ? `<div class="diskbar ${level}" role="img" aria-label="${pct}%"><i class="lib" style="width:${libPct}%"></i><i class="other" style="width:${otherPct}%"></i></div>
        <div class="disk-legend">
          <span><i class="sw lib"></i>${esc(t('st_recordings'))}: <b>${fmtSize(lib.size)}</b></span>
          <span><i class="sw other"></i>${esc(t('st_other_used'))}: <b>${fmtSize(Math.max(0, d.used - lib.size))}</b></span>
          <span><i class="sw free"></i>${esc(t('st_free'))}: <b>${fmtSize(d.free)}</b></span></div>
        <div class="muted small">${esc(t('st_disk_line', { used: fmtSize(d.used), total: fmtSize(d.total), pct }))} · ${esc(left)}</div>
        <div class="muted small">${esc(lib.recordings_dir)}</div>` : `<div class="muted">${esc(t('st_no_data'))}</div>`}
      </fieldset>
      <div class="tiles">
        <div class="tile"><div class="tile-n">${lib.count}</div><div class="muted small">${esc(t('st_tile_files'))}</div><div class="small">${fmtSize(lib.size)}</div></div>
        <div class="tile"><div class="tile-n">${lib.saved_count}</div><div class="muted small">${esc(t('st_tile_saved'))}</div><div class="small">${fmtSize(lib.saved_size)}</div></div>
        <div class="tile"><div class="tile-n">${s.channels.recording}<span class="muted"> / ${s.channels.total}</span></div><div class="muted small">${esc(t('st_tile_channels'))}</div><div class="small">${esc(t('st_recording_now'))}</div></div>
        <div class="tile"><div class="tile-n">${fmtSize(s.week_size)}</div><div class="muted small">${esc(t('st_tile_week'))}</div><div class="small">${esc(t('st_per_day', { size: fmtSize(s.week_size / 7) }))}</div></div>
      </div>
      <fieldset class="card"><legend>${esc(t('st_activity'))}</legend>
        <div class="daychart">${s.days.map((x) => `<div class="daycol" title="${esc(x.date)}: ${esc(t('st_files_n', { count: x.count }))}, ${fmtSize(x.size)}">
          <div class="daybar" style="height:${x.size ? Math.max(4, (x.size / maxDay) * 100) : 0}%"></div></div>`).join('')}</div>
        <div class="row between small muted"><span>${esc(s.days[0].date)}</span><span>${esc(t('st_max_day', { size: fmtSize(maxDay === 1 ? 0 : maxDay) }))}</span><span>${esc(s.days[13].date)}</span></div>
      </fieldset>
      <div class="two">
        <fieldset class="card"><legend>${esc(t('st_by_streamer'))}</legend>${bars(s.streamers, s.streamers[0]?.size)}</fieldset>
        <fieldset class="card"><legend>${esc(t('st_by_platform'))}</legend>${bars(s.platforms, s.platforms[0]?.size)}</fieldset>
      </div>
      <fieldset class="card"><legend>${esc(t('st_largest'))}</legend>
        ${s.largest.length ? `<ol class="mergelist">${s.largest.map((r) => `<li><span class="name">${esc(r.name)}</span><span class="muted small">${esc(r.streamer)} · ${fmtSize(r.size)}</span></li>`).join('')}</ol>` : `<div class="muted">${esc(t('st_no_data'))}</div>`}
      </fieldset>
      <fieldset class="card"><legend>${esc(t('st_system'))}</legend>
        <dl class="kv">
          <dt>${esc(t('st_uptime_app'))}</dt><dd>${esc(fmtUptime(sys.uptime_app))}</dd>
          <dt>${esc(t('st_uptime_host'))}</dt><dd>${sys.uptime_host ? esc(fmtUptime(sys.uptime_host)) : '—'}</dd>
          <dt>${esc(t('st_load'))}</dt><dd>${sys.load1.toFixed(2)} (${esc(t('st_cpus', { n: sys.cpus }))})</dd>
          ${sys.mem_total ? `<dt>${esc(t('st_memory'))}</dt><dd>${fmtSize(memUsed)} / ${fmtSize(sys.mem_total)}</dd>` : ''}
          <dt>${esc(t('st_app_memory'))}</dt><dd>${fmtSize(sys.app_mem)}</dd>
          <dt>${esc(t('st_data_size'))}</dt><dd>${fmtSize(lib.data_size)}</dd>
        </dl>
      </fieldset>
      <div class="row"><button class="btn" id="st-refresh">${esc(t('st_refresh'))}</button><span class="muted small">${esc(t('st_auto'))}</span></div>`;
    $('#st-refresh').onclick = guard(load);
    const id = setTimeout(() => load().catch(() => {}), 15000);
    alive.timers.push(id);
  }
  load().catch((e) => toast(e.message, true));
}

/* ------------------------------------------------------- updates tab */
function updatesTab(body, alive) {
  let st = null, pollTimer = null;
  const later = (fn, ms) => { const id = setTimeout(fn, ms); alive.timers.push(id); return id; };
  const fmtDate = (d) => (d ? new Date(d).toLocaleString() : t('never'));
  const chLabel = (c) => t('upd_ch_' + c);
  const applying = () => ['downloading', 'verifying', 'installing', 'restarting'].includes(st.apply?.state);

  async function load() { st = await api('GET', '/update'); if (!alive.stop) draw(); }

  function draw() {
    if (alive.stop || !st) return;
    const cur = st.current, chk = st.check, ap = st.apply || {};
    const latest = chk?.latest;
    const installedDiffers = st.channel !== cur.installed_channel;
    let status = '';
    if (applying() || ap.state === 'restart_manual') {
      const labels = { downloading: t('upd_state_downloading', { percent: ap.percent || 0 }), verifying: t('upd_state_verifying'), installing: t('upd_state_installing'), restarting: t('upd_state_restarting'), restart_manual: t('upd_manual_restart') };
      status = `<div class="upd-card"><div class="upd-title">${esc(labels[ap.state])}</div>
        ${ap.state === 'downloading' ? `<div class="progress"><i style="width:${ap.percent || 0}%"></i></div>` : ap.state === 'restart_manual' ? '' : '<div class="progress indeterminate"><i></i></div>'}</div>`;
    } else if (!chk) {
      status = `<div class="muted">${esc(t('upd_not_checked'))}</div>`;
    } else if (chk.error) {
      status = `<div class="upd-card bad">${esc(t('upd_check_failed'))}: ${esc(chk.error)}</div>`;
    } else if (chk.available) {
      status = `<div class="upd-card avail"><div class="upd-title">⬆ ${esc(t('upd_available', { version: latest.tag }))}</div>
        <div class="muted small">${latest.published && !String(latest.published).startsWith('0001') ? esc(t('upd_published')) + ': ' + esc(fmtDate(latest.published)) + ' · ' : ''}<a href="${esc(latest.url)}" target="_blank" rel="noopener noreferrer">${esc(t('upd_release_page'))}</a></div>
        ${latest.notes ? `<details class="notes"><summary>${esc(t('upd_notes'))}</summary><pre>${esc(latest.notes)}</pre></details>` : ''}
        ${ap.state === 'error' ? `<div class="err">${esc(t('upd_error'))}: ${esc(ap.error)}</div>` : ''}
        ${st.can_update ? `<div class="row"><button class="btn primary" id="u-apply">${esc(t('upd_apply'))}</button></div>`
          : `<div class="warn-box"><b>${esc(t('upd_cannot_title'))}</b> ${esc(t('upd_reason_' + st.reason))}<div class="muted small">${esc(t('upd_run_command'))}</div>
             <div class="cmd"><code id="u-cmd">${esc(st.command)}</code><button class="btn sm" id="u-copy">${esc(t('upd_copy'))}</button></div></div>`}
      </div>`;
    } else {
      status = `<div class="upd-card ok">✓ ${esc(t('upd_up_to_date'))}</div>`;
    }
    body.innerHTML = `<fieldset class="card"><legend>${esc(t('set_tab_updates'))}</legend>
      <dl class="kv">
        <dt>${esc(t('upd_current'))}</dt><dd>${esc(cur.version)}</dd>
        ${cur.commit ? `<dt>${esc(t('upd_commit'))}</dt><dd><code>${esc(cur.commit.slice(0, 7))}</code></dd>` : ''}
        <dt>${esc(t('upd_installed_channel'))}</dt><dd>${esc(chLabel(cur.installed_channel))}</dd>
        <dt>${esc(t('upd_last_checked'))}</dt><dd>${esc(chk ? fmtDate(chk.checked_at) : t('never'))}</dd>
      </dl>
      <div class="field"><label>${esc(t('upd_channel'))}</label>
        <select id="u-ch">${['stable', 'beta', 'nightly'].map((c) => `<option value="${c}"${st.channel === c ? ' selected' : ''}>${esc(chLabel(c))}${c === cur.installed_channel ? ' ★' : ''}</option>`).join('')}</select>
        <span class="muted small">${esc(t('upd_channel_hint'))}${installedDiffers ? ' ' + esc(t('upd_channel_differs', { channel: chLabel(cur.installed_channel) })) : ''}</span></div>
      <label class="check"><input type="checkbox" id="u-auto" ${settings.update_auto ? 'checked' : ''}> ${esc(t('upd_auto'))}</label>
      <div class="row"><button class="btn" id="u-check" ${applying() ? 'disabled' : ''}>${esc(t('upd_check'))}</button></div>
    </fieldset>${status}`;
    $('#u-check').onclick = guard(async () => {
      const b = $('#u-check'); b.disabled = true; b.textContent = t('upd_checking');
      st = await api('POST', '/update/check'); draw();
    });
    $('#u-ch').onchange = guard(async (e) => {
      settings = await api('PUT', '/settings', { update_channel: e.target.value });
      st = await api('POST', '/update/check'); draw(); refresh();
    });
    $('#u-auto').onchange = guard(async (e) => { settings = await api('PUT', '/settings', { update_auto: e.target.checked }); toast(t('saved')); });
    const ap_ = $('#u-apply');
    if (ap_) ap_.onclick = guard(async () => {
      const n = state.active?.length || 0;
      if (!confirm(t('upd_apply_confirm', { version: latest.tag }) + (n ? '\n\n' + t('upd_apply_recordings', { count: n }) : ''))) return;
      st = await api('POST', '/update/apply'); draw(); watch();
    });
    const cp = $('#u-copy');
    if (cp) cp.onclick = async () => {
      try { await navigator.clipboard.writeText(st.command); toast(t('upd_copied')); }
      catch { const r = document.createRange(); r.selectNodeContents($('#u-cmd')); getSelection().removeAllRanges(); getSelection().addRange(r); }
    };
  }

  // follow the progress; after the restart wait for the new version and reload
  function watch() {
    clearTimeout(pollTimer);
    const tick = async () => {
      if (alive.stop) return;
      try {
        const prevVersion = st.current.version, prevCommit = st.current.commit;
        if (st.apply?.state === 'restarting' || st._down) {
          const v = await fetch('api/version', { cache: 'no-store' });
          if (v.ok) {
            const j = await v.json();
            if (j.version !== prevVersion || (j.commit || '') !== (prevCommit || '')) { location.reload(); return; }
          }
        } else {
          const next = await api('GET', '/update');
          next._down = false; st = next; draw();
        }
      } catch {
        // the server is restarting: keep waiting for it to come back
        st._down = true;
        if (st.apply) st.apply.state = 'restarting';
        draw();
      }
      if (['downloading', 'verifying', 'installing', 'restarting'].includes(st.apply?.state) || st._down) pollTimer = later(tick, 1200);
    };
    pollTimer = later(tick, 800);
  }

  load().then(() => { if (st && applying()) watch(); }).catch((e) => toast(e.message, true));
}

/* ------------------------------------------------- notifications page */
const NOTIF_ICON = { stream_live: '🔴', stream_ended: '⏹', rec_failed: '⚠️', auth_error: '🔑', job_started: '⚙️', job_done: '✅', job_failed: '❌', disk_low: '💾', cleanup_done: '🧹', update_available: '⬆️' };
const NOTIF_GROUP = { stream_live: 'streams', stream_ended: 'streams', job_started: 'jobs', job_done: 'jobs', job_failed: 'jobs', rec_failed: 'system', auth_error: 'system', disk_low: 'system', cleanup_done: 'system', update_available: 'system' };
const notifIcon = (n) => NOTIF_ICON[n.type] || '🔔';

function notifText(n) {
  const p = n.params || {};
  return t('ntf_' + n.type, {
    channel: p.channel || '', title: p.title || '', error: p.error || '', input: p.input || '', output: p.output || '',
    kind: p.kind ? t('job_' + p.kind) : '', count: p.count || '', size: p.size || '', free: p.free || '', limit: p.limit || '', version: p.version || '', channel_type: p.channel ? t('upd_ch_' + p.channel) : '',
  }) + (n.type === 'stream_live' && p.recording ? ' · ' + t('ntf_recording_started') : '');
}

function notifLink(n) {
  switch (n.type) {
    case 'job_started': case 'job_failed': return '#/recordings/jobs';
    case 'job_done': return '#/recordings';
    case 'update_available': return '#/settings/updates';
    case 'disk_low': case 'cleanup_done': return '#/settings/storage';
    default: return '#/channels';
  }
}

function notificationsView() {
  let items = [], lastRead = 0, firstUnread = null, sig = '', markTimer = null;
  const f = { group: 'all' };
  const view = { destroy() { clearTimeout(markTimer); } };
  $('#view').innerHTML = `<div class="notif-page">
    <div class="row between"><h2 style="margin:0">${esc(t('ntf_title'))}</h2>
      <div class="row"><button class="btn sm" id="n-read">✓ ${esc(t('ntf_mark_read'))}</button><button class="btn sm danger" id="n-clear">🗑 ${esc(t('ntf_clear'))}</button></div></div>
    <div class="chips" id="n-filter"></div>
    <div id="n-list"></div>
    <details class="card" id="n-prefs"><summary>⚙ ${esc(t('ntf_prefs'))}</summary><div class="muted small" style="margin:6px 0">${esc(t('ntf_prefs_hint'))}</div><div id="n-prefs-body"></div></details></div>`;

  const renderFilter = () => {
    $('#n-filter').innerHTML = ['all', 'streams', 'jobs', 'system'].map((g) =>
      `<button class="chipbtn${f.group === g ? ' on' : ''}" data-g="${g}">${esc(t('ntf_group_' + g))}</button>`).join('');
  };
  const render = () => {
    const rows = items.filter((n) => f.group === 'all' || NOTIF_GROUP[n.type] === f.group);
    if (!rows.length) { $('#n-list').innerHTML = `<div class="card"><div class="empty">${esc(t('ntf_none'))}</div></div>`; return; }
    const groups = new Map();
    for (const n of rows) {
      const k = ymd(new Date(n.time));
      if (!groups.has(k)) groups.set(k, []);
      groups.get(k).push(n);
    }
    $('#n-list').innerHTML = [...groups].map(([k, list]) => `<section class="grp"><div class="grp-head"><b>${esc(dayLabel(k))}</b><span class="muted small">${list.length}</span></div>
      <div class="card ntf-card">${list.map((n) => `<a class="ntf l-${n.level}${n.id > firstUnread ? ' unread' : ''}" href="${notifLink(n)}">
        <span class="ntf-ico">${n.platform ? platformBadge(n.platform, true) : `<span class="ntf-emoji">${notifIcon(n)}</span>`}</span>
        <span class="ntf-main"><span class="ntf-text">${esc(notifText(n))}</span>
          <span class="muted small">${n.platform ? esc(n.platform) + ' · ' : ''}${esc(new Date(n.time).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }))}</span></span>
        ${n.id > firstUnread ? '<i class="udot"></i>' : ''}</a>`).join('')}</div></section>`).join('');
  };
  const renderPrefs = () => {
    const off = new Set(settings.notify_off || []);
    $('#n-prefs-body').innerHTML = ['stream_live', 'stream_ended', 'rec_failed', 'auth_error', 'job_started', 'job_done', 'job_failed', 'disk_low', 'cleanup_done', 'update_available']
      .map((k) => `<label class="check"><input type="checkbox" data-type="${k}" ${off.has(k) ? '' : 'checked'}> ${notifIcon({ type: k })} ${esc(t('ntf_type_' + k))}</label>`).join('');
  };
  const scheduleRead = () => {
    clearTimeout(markTimer);
    if (!items.some((n) => n.id > lastRead)) return;
    markTimer = setTimeout(async () => {
      try { await api('POST', '/notifications/read'); lastRead = items.length ? items[0].id : lastRead; refresh(); } catch { /* ignore */ }
    }, 1500);
  };

  $('#n-filter').addEventListener('click', (e) => { const b = e.target.closest('[data-g]'); if (b) { f.group = b.dataset.g; renderFilter(); render(); } });
  $('#n-read').onclick = guard(async () => { await api('POST', '/notifications/read'); firstUnread = Infinity; render(); refresh(); });
  $('#n-clear').onclick = guard(async () => {
    if (!confirm(t('ntf_clear_confirm'))) return;
    await api('DELETE', '/notifications'); items = []; render(); refresh();
  });
  $('#n-prefs-body').addEventListener('change', guard(async () => {
    const off = $$('#n-prefs-body [data-type]').filter((c) => !c.checked).map((c) => c.dataset.type);
    settings = await api('PUT', '/settings', { notify_off: off }); toast(t('saved'));
  }));

  const update = async () => {
    const d = await api('GET', '/notifications');
    const s = JSON.stringify(d.items) + d.last_read;
    if (firstUnread === null) firstUnread = d.last_read; // items newer than this are shown as "new"
    lastRead = d.last_read;
    if (s !== sig) { sig = s; items = d.items; render(); }
    scheduleRead();
  };
  renderFilter();
  api('GET', '/settings').then((st) => { settings = st; renderPrefs(); }).catch(() => {});
  update().catch((e) => toast(e.message, true));
  view.update = update;
  return view;
}

/* -------------------------------------------------------------- router */
const views = { channels: channelsView, recordings: (a) => recordingsView(a), saved: filesView, settings: settingsView, notifications: notificationsView };
let shownHash = location.hash;
function route() {
  shownHash = location.hash;
  pageDirty = null;
  const m = location.hash.match(/^#\/(\w+)(?:\/(\w+))?/) || [];
  const name = m[1];
  const key = views[name] ? name : 'channels';
  if (current?.destroy) current.destroy();
  renderShell();
  $$('#nav a').forEach((a) => a.classList.toggle('active', a.dataset.route === key));
  closeModal();
  current = views[key](m[2]);
  if (current.update) current.update();
}
window.addEventListener('hashchange', () => {
  if (confirmDiscard(modalDirty, pageDirty)) route();
  else history.replaceState(null, '', shownHash || '#/channels'); // stay on the page with the changes
});

/* ---------------------------------------------------------------- init */
(async function init() {
  registerSW();
  onInstallChange(renderInstallBanner);
  fallback = await loadLocale(defaultLanguage);
  const sel = $('#lang');
  sel.innerHTML = languages.map((l) => `<option value="${l.code}">${esc(l.name)}</option>`).join('');
  sel.onchange = () => { if (confirmDiscard(modalDirty, pageDirty)) setLang(sel.value); else sel.value = lang; };
  $('#theme').onclick = () => {
    const cur = localStorage.getItem('theme') || 'dark';
    localStorage.setItem('theme', THEMES[(THEMES.indexOf(cur) + 1) % THEMES.length]);
    applyTheme();
  };
  try { // show the sign-out button only when the panel is password protected
    const a = await (await fetch('api/auth/status')).json();
    if (a.auth_required) {
      if (!a.authenticated) { location.href = 'login.html'; return; }
      $('#logout').hidden = false;
      $('#logout').onclick = async () => { try { await fetch('api/logout', { method: 'POST' }); await clearAppCache(); } finally { location.href = 'login.html'; } };
    }
  } catch { /* ignore */ }
  try { settings = await api('GET', '/settings'); } catch { /* ignore */ }
  try { state = await api('GET', '/state'); } catch { /* ignore */ }
  await setLang(detectLang());
  setInterval(refresh, 3000);
  document.addEventListener('visibilitychange', refresh);
})();
