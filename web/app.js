/* Starts the panel: header, navigation, periodic refresh, routes. The screens are in ui/. */
import { registerSW, installState, promptInstall, onInstallChange } from './pwa.js';
import { $, t, te, api, toast, duo, btn, link, setLang, signIn, state, setState, setSettings, setRefresh, mayLeave, clearDirty, closeDialogs } from './ui/core.js';
import { channelsView, channelView } from './ui/channels.js';
import { libraryView } from './ui/library.js';
import { videoView } from './ui/video.js';
import { activityView, notifText, notifLink, running } from './ui/activity.js';
import { settingsView } from './ui/settings.js';

const TABS = [['channels', 'tv'], ['library', 'film'], ['activity', 'act'], ['settings', 'gear']];
const VIEWS = { channels: channelsView, channel: channelView, library: libraryView, video: videoView, activity: activityView, settings: settingsView };
const PARENT = { channel: 'channels', video: 'library' };
const opt = { auth: false };
let current = null, view = '';

/* ------------------------------------------------------------- header */
function renderNav() {
  const tab = PARENT[view] || view;
  $('#nav').innerHTML = TABS.map(([k, icon]) => `<a href="#/${k}" ${k === tab ? 'aria-current="page"' : ''}>${duo(icon, 22, 'nav-i')}<span>${te('nav_' + k)}</span></a>`).join('');
  $('#nav').setAttribute('aria-label', t('nav_label'));
  renderShell();
}
function renderShell() {
  const unread = state.notifications?.unread || 0;
  const mark = (k, html) => { const a = $(`#nav a[href="#/${k}"]`); if (!a) return; $('.nav-n, .dot', a)?.remove(); if (html) a.insertAdjacentHTML('beforeend', html); };
  mark('activity', unread ? `<b class="nav-n" aria-label="${te('nav_unread', { n: unread })}">${unread > 99 ? '99+' : unread}</b>` : '');
  mark('settings', state.update?.available ? `<i class="dot" title="${te('upd_banner', { version: state.update.version })}"></i>` : '');
  const j = running()[0], pill = $('#pill');
  pill.hidden = !j;
  if (j) {
    const pct = j.progress >= 0 ? Math.round(j.progress * 100) : null;
    pill.innerHTML = `<span class="bar ${pct === null ? 'run' : ''}" aria-hidden="true"><i style="width:${pct ?? 35}%"></i></span><span>${te('job_' + j.type)}${pct === null ? '' : `, ${pct}%`}</span>`;
  }
}
function renderBanners() {
  const upd = state.update, u = $('#update-banner'), b = $('#install-banner'), st = installState();
  const seen = (k) => { try { return localStorage.getItem(k); } catch { return null; } };
  u.hidden = !upd?.available || view === 'settings' || seen('updDismissed') === upd.version;
  if (!u.hidden && u.dataset.v !== upd.version + document.documentElement.lang) {
    u.dataset.v = upd.version + document.documentElement.lang;
    u.innerHTML = `<span>${te('upd_banner', { version: upd.version })}</span>${link(t('upd_banner_view'), 'upd', '#/settings/updates')}${btn(t('pwa_dismiss'), '', '', 'ghost')}`;
    $('button', u).onclick = () => { localStorage.setItem('updDismissed', upd.version); u.hidden = true; };
  }
  b.hidden = !!window.Tg || !st.canInstall || st.standalone || seen('installDismissed') === '1' || !u.hidden;
  if (!b.hidden) {
    b.innerHTML = `<span>${te('pwa_banner')}</span>${btn(t('pwa_install'), 'down', 'data-y')}${btn(t('pwa_dismiss'), '', 'data-n', 'ghost')}`;
    $('[data-y]', b).onclick = async () => { await promptInstall(); renderBanners(); };
    $('[data-n]', b).onclick = () => { localStorage.setItem('installDismissed', '1'); b.hidden = true; };
  }
}

/* toasts for events that happened while the page was open */
let seenNote = null;
async function announceNew() {
  const last = state.notifications?.last_id ?? 0, from = seenNote;
  seenNote = last;
  if (from === null || last <= from || view === 'activity') return;
  const d = await api('GET', '/notifications');
  d.items.filter((n) => n.id > from && n.type !== 'job_started').slice(0, 2).reverse().forEach((n) => toast(notifText(n), n.level === 'error', { label: t('ntf_open'), href: notifLink(n) }));
}

let busy = false;
async function refresh(redraw) {
  if (document.hidden || (busy && !redraw)) return;
  busy = true;
  try {
    setState(await api('GET', '/state'));
    $('#offline').hidden = true;
    if (redraw === true) { route(); return; }
    renderShell(); renderBanners();
    announceNew().catch(() => {});
    await current?.update?.();
  } catch (e) {
    if (e instanceof TypeError) { $('#offline').hidden = false; $('#offline').textContent = t('offline'); } // no connection
  } finally { busy = false; }
}
setRefresh(refresh);

/* ------------------------------------------------------------- routes */
let shown = location.hash;
const OLD = [[/^#\/recordings\/jobs/, '#/activity'], [/^#\/notifications/, '#/activity'], [/^#\/recordings/, '#/library'], [/^#\/saved(\?p=(.*))?/, (m, a, p) => (p ? `#/library?p=f%3A${p}` : '#/library?p=keep')]]; // addresses of version 1.0
function route() {
  let h = location.hash;
  for (const [re, to] of OLD) if (re.test(h)) { h = h.replace(re, to); history.replaceState(null, '', h); }
  const lib = shown.startsWith('#/library'); // "back" on the video page returns to the same place of the library
  if (h.startsWith('#/video') && lib && shown !== h) history.replaceState({ lib: true }, '', h);
  shown = h;
  clearDirty(); closeDialogs();
  const [path, query] = h.slice(2).split('?');
  const [name, arg] = path.split('/');
  view = VIEWS[name] ? name : 'channels';
  current?.destroy?.();
  current = null;
  document.body.dataset.view = view;
  document.title = `${t('nav_' + (PARENT[view] || view))} · Streamlink Studio`;
  renderNav(); renderBanners();
  window.Tg?.back(!!PARENT[view]);
  current = VIEWS[view](arg, new URLSearchParams(query || ''), opt);
  window.scrollTo(0, 0);
  current.update?.()?.catch?.((e) => toast(e.message, true));
}
let moved = false; // there is a page of the panel to go back to
window.addEventListener('hashchange', () => {
  moved = true;
  if (mayLeave()) route();
  else history.replaceState(null, '', shown || '#/channels'); // stay on the page with the changes
});

/* inside Telegram: its back button, and links and files that only a browser can open */
function inTelegram(tg) {
  tg.start();
  tg.listen('back_button_pressed', () => {
    if (document.querySelector('dialog[open]')) closeDialogs();
    else if (moved) history.back();
    else location.hash = '#/' + (PARENT[view] || 'channels');
  });
  document.addEventListener('click', (e) => {
    const a = e.target.closest?.('a[target=_blank], a[download]');
    if (!a) return;
    e.preventDefault();
    tg.open(a.href);
  });
}

/* -------------------------------------------------------------- start */
(async function init() {
  if (window.Tg) inTelegram(window.Tg);
  else registerSW();
  onInstallChange(renderBanners);
  try {
    const a = await (await fetch('api/auth/status')).json();
    opt.auth = a.auth_required;
    if (a.auth_required && !a.authenticated) { location.href = signIn; return; }
  } catch { /* offline: the last good copy of the panel still opens */ }
  await setLang();
  await Promise.all([api('GET', '/settings').then(setSettings), api('GET', '/state').then(setState)]).catch((e) => toast(e.message, true));
  route();
  setInterval(refresh, 3000);
  document.addEventListener('visibilitychange', () => refresh());
})();
