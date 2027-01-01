/* Settings: sections with one "unsaved changes" bar. On phones the list of
   sections is a page of its own (#/settings). */
import { languages } from '../languages.config.js';
import { installState, promptInstall, onInstallChange, clearAppCache } from '../pwa.js';
import { signIn, $, $$, esc, t, te, api, toast, guard, ic, duo, emptyBox, btn, field, select, toggle, pair, heading, card, bar, secret, saveBar, mayLeave, clearDirty, ask, lang, setLang, fmtSize, fmtSpan, fmtHM, fmtWhen, platformName, state, settings, setSettings, saveSettings, refresh } from './core.js';
import { markdown } from './text.js';
import { qualityField, wireQuality } from './channels.js';
import { codecs, levels, heights, deleteForever } from './dialogs.js';
import { EVENTS } from './activity.js';

const SECTIONS = ['recording', 'accounts', 'storage', 'notifications', 'ftp', 'app', 'access', 'backup', 'system', 'log', 'updates'];
const ICONS = { recording: 'rec', accounts: 'user', storage: 'disk', notifications: 'bell', ftp: 'net', app: 'look', access: 'globe', backup: 'archive', system: 'cpu', log: 'log', updates: 'upd' };
const OLD = { general: 'recording', auth: 'accounts', telegram: 'notifications', tools: 'system', stats: 'system' }; // addresses of version 1.0
const v = (id) => $('#' + id).value.trim();
const on = (id) => $('#' + id).checked;
const int = (id, def = 0) => { const n = parseInt($('#' + id).value, 10); return Number.isNaN(n) ? def : Math.max(0, n); };
const langs = () => languages.map((l) => [l.code, l.name]);

export function settingsView(tab, params, opt) {
  tab = OLD[tab] || (SECTIONS.includes(tab) ? tab : '');
  const cur = tab || 'recording';
  const alive = { stop: false, timers: [], offs: [] };
  alive.later = (fn, ms) => { const id = setTimeout(() => { if (!alive.stop) fn(); }, ms); alive.timers.push(id); return id; };
  const root = $('#view');
  root.innerHTML = `<div class="set${tab ? '' : ' root'}"><nav class="rail" aria-label="${te('set_title')}"><h1 class="ph-only">${te('nav_settings')}</h1>${SECTIONS.map((k) => `<a class="navi" href="#/settings/${k}" ${k === cur ? 'aria-current="page"' : ''}>${duo(ICONS[k])}<span>${te('s_' + k)}<small>${te(`s_${k}_h`)}</small></span>${k === 'updates' && state.update?.available ? '<i class="dot"></i>' : ''}</a>`).join('')}
      ${opt.auth && !window.Tg ? `<button type="button" class="navi act" id="logout">${ic('out')}<span>${te('logout')}</span></button>` : ''}</nav>
    <div class="set-body"><a class="backlink ph-only" href="#/settings">${ic('back')}${te('s_all')}</a><h1>${te('s_' + cur)}</h1><div id="sec"><p class="empty">${te('loading')}</p></div></div></div>`;
  if (opt.auth && !window.Tg) $('#logout').onclick = async () => { if (!mayLeave() || !await ask(t('logout_q'), t('logout_text'), t('logout'))) return; clearDirty(); try { await fetch('api/logout', { method: 'POST' }); await clearAppCache(); } finally { location.href = 'login.html'; } };
  const draw = async () => {
    const st = await api('GET', '/settings');
    if (alive.stop) return;
    setSettings(st);
    const old = $('#sec'), el = document.createElement('div'); // a fresh node drops the listeners of the old form
    el.id = 'sec';
    old.replaceWith(el);
    alive.timers.splice(0).forEach(clearTimeout);
    await PAGES[cur](el, alive, draw, opt);
  };
  draw().catch((e) => { if (!alive.stop) $('#sec').innerHTML = `<p class="empty">${esc(e.message)}</p>`; });
  return { destroy() { alive.stop = true; alive.timers.forEach(clearTimeout); alive.offs.forEach((f) => f()); } };
}

/* "Remove" next to a stored secret takes effect at once. */
const wireClear = (el, draw, map) => $$('[data-clear]', el).forEach((b) => {
  b.onclick = guard(async () => {
    if (!mayLeave() || !await ask(t('secret_clear_q'), t('secret_clear_text'), t('secret_clear'))) return;
    clearDirty(); await saveSettings(map[b.dataset.clear]); toast(t('saved')); draw();
  });
});
const copyable = (text) => `<div class="cmd"><code>${esc(text)}</code>${btn(t('upd_copy'), 'copy', `data-copy="${esc(text)}"`)}</div>`;
const wireCopy = (el) => el.addEventListener('click', async (e) => {
  const b = e.target.closest('[data-copy]');
  if (!b) return;
  try { await navigator.clipboard.writeText(b.dataset.copy); toast(t('copied')); } catch { // no clipboard over plain HTTP: select the text instead
    const r = document.createRange(); r.selectNodeContents(b.previousElementSibling); window.getSelection().removeAllRanges(); window.getSelection().addRange(r);
  }
});
const kv = (rows) => `<dl class="kv">${rows.map(([k, x, cls]) => `<dt>${esc(k)}</dt><dd class="${cls || ''}">${x}</dd>`).join('')}</dl>`;

const PAGES = {
  recording(el, alive, draw) {
    const s = settings, fm = s.chat_formats || ['txt'];
    el.innerHTML = card(['tv', t('r_new')], pair(qualityField(t('ch_quality'), 'q', s.default_quality, t('ch_quality_hint')), field(t('ch_interval'), 'iv', s.default_interval, { type: 'number', attrs: 'min="15" inputmode="numeric"', hint: t('r_interval_hint') })),
      field(t('ch_template'), 'tpl', s.default_template, { hint: t('ch_template_hint') }), toggle(t('r_remux'), 'id="remux"', s.remux_after, t('r_remux_hint')), field(t('r_resume'), 'res', s.resume_minutes, { type: 'number', attrs: 'min="0" max="60" inputmode="numeric"', hint: t('r_resume_hint') }))
      + card(['chat', t('r_chat')], toggle(t('r_chat_all'), 'id="chat"', s.chat_all, t('r_chat_hint')), `<div class="pair three">${['txt', 'jsonl', 'srt'].map((x) => toggle(t('fmt_' + x), `id="f-${x}"`, fm.includes(x), t(`fmt_${x}_h`))).join('')}</div>`, toggle(t('r_emotes'), 'id="emo"', s.chat_emotes, t('r_emotes_h')))
      + card(['zip', t('r_cmp')], pair(select(t('cmp_codec'), 'cc', codecs(), s.compress_codec), select(t('cmp_level'), 'cl', levels(), s.compress_level), select(t('cmp_height'), 'ch', heights(), s.compress_height), field(t('r_cmp_auto'), 'cd', s.compress_auto_days || 0, { type: 'number', attrs: 'min="0" max="3650" inputmode="numeric"', hint: t('r_cmp_auto_hint') })));
    wireQuality(el);
    saveBar(el, () => saveSettings({ default_quality: v('q'), default_interval: int('iv', 60), default_template: v('tpl'), remux_after: on('remux'), resume_minutes: int('res', 5), chat_all: on('chat'), chat_emotes: on('emo'), chat_formats: ['txt', 'jsonl', 'srt'].filter((x) => on('f-' + x)),
      compress_codec: v('cc'), compress_level: v('cl'), compress_height: int('ch'), compress_auto_days: int('cd') }), draw);
  },

  accounts(el, alive, draw) {
    const s = settings;
    el.innerHTML = card(['key', 'Twitch'], secret(t('oauth_token'), 'tok', s.has_twitch_token, t('a_twitch_hint'))) + card(['key', 'Patreon'], secret('session_id', 'sid', s.has_patreon_session, t('set_patreon_hint')))
      + card(['globe', t('a_common')], `<div class="field"><b>cookies.txt</b><div class="row">${btn(t('upload_cookies'), 'up', 'id="ck-up"')}<span class="muted">${te(s.has_cookies ? 'cookie_loaded' : 'cookie_none')}</span>${s.has_cookies ? btn(t('secret_clear'), 'bin', 'id="ck-rm"', 'ghost danger') : ''}</div><small>${te('a_cookies_hint')}</small></div><input type="file" id="ck" accept=".txt,text/plain" hidden>`, field(t('proxy'), 'px', s.proxy, { ph: 'http://user:pass@host:port', hint: t('a_proxy_hint') }));
    wireClear(el, draw, { tok: { twitch_token: '' }, sid: { patreon_session: '' } });
    $('#ck-up').onclick = () => { if (mayLeave()) $('#ck').click(); };
    $('#ck').onchange = guard(async (e) => { const f = e.target.files[0]; if (f) { await api('PUT', '/settings/cookies', await f.text(), true); clearDirty(); toast(t('saved')); draw(); } });
    if (s.has_cookies) $('#ck-rm').onclick = guard(async () => { if (!mayLeave() || !await ask(t('secret_clear_q'), t('secret_clear_text'), t('secret_clear'))) return; clearDirty(); await api('DELETE', '/settings/cookies'); toast(t('saved')); draw(); });
    saveBar(el, () => saveSettings({ proxy: v('px'), ...(v('tok') ? { twitch_token: v('tok') } : {}), ...(v('sid') ? { patreon_session: v('sid') } : {}) }), draw);
  },

  async storage(el, alive, draw) {
    const s = settings;
    const lib = await api('GET', '/library');
    if (alive.stop) return;
    const d = lib.disk, sum = lib.items.reduce((a, i) => a + i.size, 0);
    const n = 'min="0" inputmode="numeric"';
    el.innerHTML = card(['disk', d ? t('stor_free', { free: fmtSize(d.free), total: fmtSize(d.total) }) : t('s_storage')], d ? bar((d.used / d.total) * 100, d.free / d.total < 0.1 ? 'warn' : '') : '', `<p class="muted">${te('stor_lib', { size: fmtSize(sum) })}</p>`)
      + card(['broom', t('stor_auto_title')], toggle(t('stor_auto'), 'id="auto"', s.retain_auto, t('stor_auto_hint')), `<div class="pair three">${field(t('stor_days'), 'days', s.retain_days || 0, { type: 'number', attrs: n, hint: t('zero_off') })}${field(t('stor_maxgb'), 'max', s.retain_max_gb || 0, { type: 'number', attrs: n, hint: t('zero_off') })}${field(t('stor_minfree'), 'free', s.min_free_gb || 0, { type: 'number', attrs: n, hint: t('zero_off') })}</div>`,
        select(t('stor_action'), 'act', [['warn', t('stor_act_warn')], ['clean', t('stor_act_clean')]], s.min_free_action), `<div class="row">${btn(t('stor_preview'), 'eye', 'id="prev"')}<span class="muted" id="plan-t" role="status"></span></div><div id="plan"></div>`)
      + card(['bin', t('lib_trash')], pair(field(t('stor_trash_days'), 'tr', s.trash_days, { type: 'number', attrs: 'min="1" max="365" inputmode="numeric"' }), select(t('stor_del_mode'), 'dm', ['ask', 'trash', 'purge'].map((k) => [k, t('stor_del_' + k)]), s.delete_mode)),
        `<div class="row">${lib.trash.count ? btn(t('trash_empty'), 'bin', 'id="empty"', 'danger') : ''}<span class="muted">${lib.trash.count ? te('stor_trash_now', { count: lib.trash.count, size: fmtSize(lib.trash.size) }) : te('trash_none')}</span></div>`);
    const collect = () => ({ retain_auto: on('auto'), retain_days: int('days'), retain_max_gb: int('max'), min_free_gb: int('free'), min_free_action: v('act'), trash_days: int('tr', 3), delete_mode: v('dm') });
    $('#prev').onclick = guard(async () => {
      const c = collect();
      const p = (await api('GET', `/cleanup?days=${c.retain_days}&max_gb=${c.retain_max_gb}&min_free_gb=${c.min_free_gb}&min_free_action=${c.min_free_action}`)).plan;
      $('#plan-t').textContent = p.count ? t('stor_plan', { count: p.count, size: fmtSize(p.size) }) : t('stor_nothing');
      $('#plan').innerHTML = p.count ? `<ul class="plan">${p.items.slice(0, 50).map((i) => `<li><span>${esc(i.name)}</span><small>${esc(fmtWhen(i.mod_time))} · ${fmtSize(i.size)} · ${te('stor_why_' + i.reason)}</small></li>`).join('')}</ul>${p.count > 50 ? `<p class="muted">+${p.count - 50}</p>` : ''}${btn(t('stor_run'), 'bin', 'id="run"', 'danger')}` : '';
      if (p.count) $('#run').onclick = guard(async () => {
        if (!await ask(t('stor_run_q', { count: p.count }), t('stor_run_text'), t('stor_run'))) return;
        await saveSettings(collect()); clearDirty();
        const r = await api('POST', '/cleanup/run');
        toast(t('stor_done', { count: r.deleted, size: fmtSize(r.freed) })); draw();
      });
    });
    if (lib.trash.count) $('#empty').onclick = guard(async () => { if (!mayLeave()) return; clearDirty(); await deleteForever([], lib.trash.size, true); draw(); });
    saveBar(el, () => saveSettings(collect()), draw);
  },

  notifications(el, alive, draw) {
    const s = settings, off = new Set(s.notify_off), tg = new Set(s.telegram_types), gt = new Set(s.gotify_types);
    const cell = (c, k, x) => `<td><label class="cell"><input type="checkbox" role="switch" data-n="${c}" data-k="${k}" ${x ? 'checked' : ''} aria-label="${te('ntf_type_' + k)}: ${{ p: t('n_panel'), t: 'Telegram', g: 'Gotify' }[c]}"></label></td>`;
    el.innerHTML = card(['bell', t('n_what')], `<table class="matrix"><thead><tr><th scope="col">${te('n_event')}</th><th scope="col">${te('n_panel')}</th><th scope="col">Telegram</th><th scope="col">Gotify</th></tr></thead><tbody>${EVENTS.map((k) => `<tr><th scope="row">${te('ntf_type_' + k)}</th>${cell('p', k, !off.has(k))}${cell('t', k, tg.has(k))}${cell('g', k, gt.has(k))}</tr>`).join('')}</tbody></table>`)
      + card(['send', 'Telegram'], toggle(t('tgs_enable'), 'id="t-on"', s.telegram_on, t('tgs_hint')), secret(t('tgs_token'), 't-tok', s.has_telegram_token, t('tgs_token_hint'), '123456:ABC-DEF…'),
        field(t('tgs_users'), 't-users', (s.telegram_users || []).join(', '), { ph: '123456789', attrs: 'inputmode="numeric"', hint: t('tgs_users_hint') }), toggle(t('tgs_control'), 'id="t-ctl"', s.telegram_control, t('tgs_control_hint')),
        field(t('tgs_app'), 't-app', s.telegram_app_url, { ph: 'https://studio.example.com', attrs: 'inputmode="url"', hint: t('tgs_app_hint') }), select(t('msg_lang'), 't-lang', langs(), s.telegram_lang || lang), `<div class="row">${btn(t('send_test'), 'send', 'id="t-test"')}<span class="muted" id="t-st"></span></div>`)
      + card(['bell', 'Gotify'], toggle(t('gotify_enable'), 'id="g-on"', s.gotify_on, t('gotify_hint')), pair(field(t('gotify_url'), 'g-url', s.gotify_url, { ph: 'https://gotify.example.com', attrs: 'inputmode="url"' }), secret(t('gotify_token'), 'g-tok', s.has_gotify_token)),
        select(t('msg_lang'), 'g-lang', langs(), s.gotify_lang || lang), `<div class="row">${btn(t('send_test'), 'send', 'id="g-test"')}<span class="muted" id="g-st"></span></div>`);
    const types = (c, want = true) => $$(`[data-n=${c}]`, el).filter((x) => x.checked === want).map((x) => x.dataset.k);
    const users = () => {
      const parts = v('t-users').split(/[\s,;]+/).filter(Boolean), bad = parts.find((p) => !/^[1-9]\d{0,14}$/.test(p));
      if (bad) throw new Error(t('tgs_bad_id', { id: bad }));
      return [...new Set(parts.map(Number))];
    };
    const status = async () => {
      const [a, b] = await Promise.all([api('GET', '/telegram'), api('GET', '/gotify')]).catch(() => []);
      if (!a || alive.stop || !$('#t-st')) return;
      const line = (x) => (x.last_error ? t('last_error', { when: fmtWhen(x.last_error_at), error: x.last_error }) : x.last_ok ? t('last_ok', { when: fmtWhen(x.last_ok) }) : '');
      $('#t-st').innerHTML = [a.username ? `<a href="https://t.me/${esc(a.username)}" target="_blank" rel="noopener">@${esc(a.username)}</a>` : '', esc(line(a)), a.app_refused ? te('tgs_app_bad') : ''].filter(Boolean).join(' · ');
      $('#g-st').textContent = line(b);
      alive.later(status, 10000);
    };
    status();
    wireClear(el, draw, { 't-tok': { telegram_on: false, telegram_token: '' }, 'g-tok': { gotify_on: false, gotify_token: '' } });
    $('#t-test').onclick = guard(async () => {
      const r = await api('POST', '/telegram/test', { token: v('t-tok') || undefined, lang: v('t-lang') });
      toast(t('tgs_test_ok', { bot: r.username, n: r.sent_to.length }) + (r.failed_to.length ? t('tgs_test_fail', { ids: r.failed_to.join(', ') }) : ''), r.failed_to.length > 0);
    });
    $('#g-test').onclick = guard(async () => { await api('POST', '/gotify/test', { url: v('g-url'), token: v('g-tok') || undefined, lang: v('g-lang') }); toast(t('gotify_test_ok')); });
    saveBar(el, () => saveSettings({ notify_off: types('p', false), telegram_types: types('t'), gotify_types: types('g'), telegram_on: on('t-on'), telegram_users: users(), telegram_control: on('t-ctl'), telegram_lang: v('t-lang'), telegram_app_url: v('t-app'),
      gotify_on: on('g-on'), gotify_url: v('g-url'), gotify_lang: v('g-lang'), ...(v('t-tok') ? { telegram_token: v('t-tok') } : {}), ...(v('g-tok') ? { gotify_token: v('g-tok') } : {}) }), draw);
  },

  ftp(el, alive, draw) {
    const s = settings;
    el.innerHTML = card('', toggle(t('ftp_enable'), 'id="f-on"', s.ftp_on, t('ftp_hint')), `<div class="note" id="f-st" hidden></div>`, pair(field(t('ftp_user'), 'f-u', s.ftp_user), field(t('password'), 'f-p', '', { type: 'password', ph: s.has_ftp_pass ? t('secret_set') : '', hint: t('ftp_pass_hint') }),
      field(t('ftp_port'), 'f-port', s.ftp_port || 2121, { type: 'number', attrs: 'min="1" max="65535" inputmode="numeric"' }), field(t('ftp_passive'), 'f-pas', s.ftp_passive, { ph: '50000-50100' })),
    field(t('ftp_public_ip'), 'f-ip', s.ftp_public_ip, { ph: '203.0.113.5', hint: t('ftp_ports_hint') }), toggle(t('ftp_readonly'), 'id="f-ro"', s.ftp_readonly, t('ftp_readonly_hint')), toggle(t('ftp_require_tls'), 'id="f-tls"', s.ftp_require_tls, t('ftp_require_tls_hint')));
    const status = async () => {
      const x = await api('GET', '/ftp').catch(() => null);
      const box = $('#f-st');
      if (!box || alive.stop) return;
      if (x) {
        box.hidden = !x.error && !x.running;
        box.className = 'note' + (x.error ? ' bad' : '');
        box.innerHTML = x.error ? esc(x.error) : `<p>${te('ftp_running', { n: x.sessions })}</p><code>ftp://${esc(s.ftp_user || 'user')}@${esc(location.hostname)}:${x.port}/</code>${x.fingerprint ? `<small>${te('ftp_fp')}: ${esc(x.fingerprint)}</small>` : ''}`;
      }
      alive.later(status, 4000);
    };
    status();
    saveBar(el, () => saveSettings({ ftp_on: on('f-on'), ftp_user: v('f-u'), ftp_port: int('f-port', 2121), ftp_passive: v('f-pas'), ftp_public_ip: v('f-ip'), ftp_readonly: on('f-ro'), ftp_require_tls: on('f-tls'), ...($('#f-p').value ? { ftp_pass: $('#f-p').value } : {}) }), draw);
  },

  app(el, alive) {
    el.innerHTML = card('', select(t('app_lang'), 'ui-lang', langs(), lang)) + '<section class="card" id="themes"></section>'
      + card(['history', t('hist_title')], toggle(t('hist_on'), 'id="hist"', settings.watch_history, t('hist_on_h')), `<div class="row">${btn(t('hist_clear'), 'bin', 'id="hist-x"', 'ghost danger')}</div>`) + card(['app', t('pwa_title')], `<p class="muted">${te('pwa_hint')}</p><div id="pwa"></div>`);
    $('#ui-lang').onchange = async (e) => { await setLang(e.target.value); await refresh(true); };
    $('#hist').onchange = async (e) => { // takes effect at once, like the rest of this page
      const el = e.target;
      try { await saveSettings({ watch_history: el.checked }); toast(t('saved')); } catch (x) { el.checked = !el.checked; toast(x.message, true); }
    };
    $('#hist-x').onclick = guard(async () => { if (!await ask(t('hist_clear_q'), t('hist_clear_text'), t('hist_clear'))) return; await api('DELETE', '/watched'); toast(t('hist_cleared')); });
    const { Theme } = window;
    const themes = () => {
      const auto = Theme.auto(), on = auto ? [Theme.pick('dark'), Theme.pick('light')] : [Theme.current()];
      const tile = (k) => `<label class="theme"><input type="radio" name="${auto ? Theme.kind(k) : 'theme'}" value="${k}" ${on.includes(k) ? 'checked' : ''}>
        <span class="theme-p" data-theme="${k}" aria-hidden="true"><i></i><span><b></b><em></em><u></u></span></span><span>${te('theme_' + k)}</span></label>`;
      $('#themes').innerHTML = heading(['look', t('app_theme')]) + toggle(t('theme_auto'), 'id="th-auto"', auto, t('theme_auto_h'))
        + ['dark', 'light'].map((g) => `<fieldset class="themes"><legend>${te((auto ? 'theme_when_' : 'theme_group_') + g)}</legend>${Theme[g].map(tile).join('')}</fieldset>`).join('');
    };
    themes();
    $('#themes').onchange = (e) => {
      if (e.target.id !== 'th-auto') { Theme.choose(e.target.value); return; }
      Theme.setAuto(e.target.checked); themes(); $('#th-auto').focus();
    };
    const pwa = () => {
      const st = installState(), box = $('#pwa');
      if (!box) return;
      box.innerHTML = st.canInstall && !st.standalone ? btn(t('pwa_install'), 'down', 'id="pwa-go"') : `<p>${te(st.standalone ? 'pwa_installed' : st.ios ? 'pwa_ios' : !st.secure ? 'pwa_need_https' : 'pwa_menu')}</p>`;
      if ($('#pwa-go')) $('#pwa-go').onclick = async () => { await promptInstall(); pwa(); };
    };
    pwa();
    alive.offs.push(onInstallChange(pwa));
  },

  /* Where the panel can be reached. A change that would cut off this page waits until
     the panel is opened at the new address; the server decides that. */
  async access(el, alive, draw) {
    const s = await api('GET', '/listen');
    if (alive.stop) return;
    const url = (a) => `http://${a.startsWith(':') ? location.hostname + a : a}${location.pathname}`;
    if (s.docker) {
      el.innerHTML = card(['globe', t('net_title')], `<p>${te('net_docker')}</p>`, copyable("    ports:\n      - '10.8.0.1:8080:8080'"), `<p class="muted">${te('net_docker_hint')}</p><a href="https://github.com/Karatells/streamlink-studio/wiki/Docker" target="_blank" rel="noopener noreferrer">${te('net_docs')}</a>`);
      wireCopy(el);
      return;
    }
    if (s.trial) {
      el.innerHTML = card(['globe', t('net_trial')], `<p>${te('net_trial_text', { time: fmtHM(s.trial.until) })}</p><div class="urls">${s.trial.addrs.map((a) => `<a href="${esc(url(a))}">${esc(url(a))}</a>`).join('')}</div><p class="muted">${te('net_trial_hint')}</p><div class="row">${btn(t('net_trial_no'), 'undo', 'id="n-no"')}</div>`);
      $('#n-no').onclick = guard(async () => { await api('DELETE', '/listen'); draw(); });
      const wait = async () => { const n = await api('GET', '/listen').catch(() => s); if (alive.stop) return; if (n.trial) alive.later(wait, 3000); else { toast(t(n.port === s.trial.port && String(n.hosts) === String(s.trial.hosts) ? 'saved' : 'net_trial_over')); draw(); } };
      alive.later(wait, 3000);
      return;
    }
    const all = !s.hosts, has = (x) => !all && s.hosts.includes(x), known = new Set(s.devices.map((d) => d.name));
    const off = (s.hosts || []).filter((h) => !known.has(h)); // a device that is off now, or a single IP address
    const dev = (d) => toggle(`${t('net_k_' + d.kind)} (${d.name})`, `data-dev="${esc(d.name)}"`, has(d.name) || (d.kind === 'local' && (has('localhost') || has('127.0.0.1') || all)), d.addrs.join(', '));
    const extra = off.filter((h) => h !== 'localhost' && h !== '127.0.0.1');
    el.innerHTML = card(['globe', t('net_title')], toggle(t('net_all'), 'id="n-all"', all, t('net_all_hint')), `<div id="n-list" ${all ? 'hidden' : ''}>${s.devices.map(dev).join('')}${field(t('net_other'), 'n-other', extra.join(', '), { ph: 'wg0, 10.8.0.1', hint: t('net_other_hint'), attrs: 'autocapitalize="none" spellcheck="false"' })}</div>`,
      field(t('net_port'), 'n-port', s.port, { type: 'number', attrs: 'min="1" max="65535" inputmode="numeric"', hint: t('net_port_hint') }),
      s.missing.length ? `<p class="vx warn">${te('net_missing', { names: s.missing.join(', ') })}</p>` : '', `<p class="muted">${te('net_hint')}${settings.ftp_on ? ' ' + te('net_ftp') : ''}</p>`);
    $('#n-all').onchange = () => { $('#n-list').hidden = on('n-all'); };
    saveBar(el, async () => {
      const hosts = on('n-all') ? null : [...$$('[data-dev]', el).filter((x) => x.checked).map((x) => x.dataset.dev), ...v('n-other').split(/[\s,]+/).filter(Boolean)];
      const r = await api('PUT', '/listen', { hosts, port: int('n-port') });
      return !r.trial;
    }, draw);
  },

  backup(el, alive, draw, opt) {
    const pw = (label, id, hint) => field(label, id, '', { type: 'password', hint, attrs: 'data-free' });
    el.innerHTML = (window.Tg ? `<p class="note">${te('bk_tg')}</p>` : card(['archive', t('bk_plain')], `<p class="muted">${te('bk_plain_hint')}</p><div class="row">${btn(t('bk_download'), 'down', 'id="b-plain"')}</div>`)
      + card(['key', t('bk_full')], `<p class="muted">${te('bk_full_hint')}</p>`, pair(pw(t('bk_pass'), 'b-p1', t('bk_pass_hint')), pw(t('bk_pass2'), 'b-p2')), opt.auth ? pw(t('bk_panel'), 'b-panel', t('bk_panel_hint')) : '', `<div class="row">${btn(t('bk_download'), 'down', 'id="b-full"')}</div>`))
      + card(['upd', t('bk_restore')], `<p class="muted">${te('bk_restore_hint')}</p><div class="row">${btn(t('bk_choose'), 'up', 'id="b-pick"')}<span class="muted" id="b-name"></span></div><input type="file" id="b-file" accept=".json,application/json" hidden><div id="b-plan" role="status"></div>`);
    const save = (b, body) => guard(async () => {
      b.disabled = true;
      try {
        const r = await fetch('api/backup', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body()) });
        if (r.status === 401) { location.href = signIn; return; }
        if (!r.ok) { const e = (await r.json().catch(() => ({}))).error || r.statusText; throw new Error(/^backup_/.test(e) ? t(e) : e); }
        const a = document.createElement('a'), u = URL.createObjectURL(await r.blob());
        a.href = u; a.download = /filename="([^"]+)"/.exec(r.headers.get('Content-Disposition') || '')?.[1] || 'streamlink-studio.json';
        document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(u), 60000);
        if (body().secrets) ['b-p1', 'b-p2', 'b-panel'].forEach((id) => { if ($('#' + id)) $('#' + id).value = ''; });
        toast(t('bk_saved'));
      } finally { b.disabled = false; }
    });
    const p1 = $('#b-plain'), p2 = $('#b-full');
    if (p1) p1.onclick = save(p1, () => ({ secrets: false }));
    if (p2) {
      p2.onclick = guard(async () => {
        const password = $('#b-p1').value;
        if ([...password].length < 8) throw new Error(t('backup_short'));
        if (password !== $('#b-p2').value) throw new Error(t('bk_differ'));
        await save(p2, () => ({ secrets: true, password, panel_password: $('#b-panel')?.value || '' }))();
      });
    }

    const NAMES = { twitch_token: () => 'Twitch: ' + t('oauth_token'), patreon_session: () => 'Patreon session_id', telegram_token: () => 'Telegram: ' + t('tgs_token'), gotify_token: () => 'Gotify: ' + t('gotify_token'), gotify_url: () => 'Gotify: ' + t('gotify_url'),
      ftp_pass: () => 'FTP: ' + t('password'), cookies: () => 'cookies.txt', url: () => t('bk_link') };
    const missing = (p) => (p.missing.length ? `<b>${te('bk_missing')}</b><ul class="plan">${p.missing.map((m) => `<li><span>${esc(m.channel || t('nav_settings'))}</span><small>${esc(m.what.map((k) => NAMES[k]?.() || t(k)).join(', '))}</small></li>`).join('')}</ul><p class="muted">${te('bk_missing_hint')}</p>` : '');
    const box = $('#b-plan');
    let file = '', password = '';
    const show = async () => {
      const p = await api('POST', '/backup/check', { file, password });
      if (alive.stop) return;
      const list = (k, names) => (names.length ? [[t(k), esc(names.join(', '))]] : []);
      box.innerHTML = `<div class="stack-l">${kv([[t('bk_made'), esc(`${fmtWhen(p.created)} · ${p.version}`)], [t('bk_kind'), te(p.secrets ? 'bk_kind_full' : 'bk_kind_plain')], ...list('bk_new', p.new), ...list('bk_changed', p.changed), ...list('bk_extra', p.extra)])}${missing(p)}
        ${p.extra.length ? toggle(t('bk_remove'), 'id="b-rm" data-free', false, t('bk_remove_hint')) : ''}<div class="row">${btn(t('bk_go'), 'undo', 'id="b-go"', 'primary')}</div></div>`;
      $('#b-go').onclick = guard(async () => {
        const remove = !!$('#b-rm')?.checked;
        if (!await ask(t('bk_go_q'), t(remove ? 'bk_go_text_rm' : 'bk_go_text'), t('bk_go'), remove)) return;
        const b = $('#b-go'); b.disabled = true;
        let r;
        try { r = await api('POST', '/backup/restore', { file, password, remove }); } catch (e) { b.disabled = false; throw e; }
        file = password = '';
        setSettings(await api('GET', '/settings')); refresh();
        if (alive.stop) return;
        $('#b-name').textContent = '';
        box.innerHTML = `<div class="stack-l"><p class="vx ok">${te('bk_done')}</p>${missing(r)}<div class="row"><a class="btn" href="#/channels">${ic('tv')}<span>${te('nav_channels')}</span></a></div></div>`;
      });
    };
    $('#b-pick').onclick = () => $('#b-file').click();
    $('#b-file').onchange = guard(async (e) => {
      const f = e.target.files[0];
      if (!f) return;
      box.innerHTML = ''; password = ''; $('#b-name').textContent = f.name;
      file = await f.text();
      e.target.value = ''; // the same file can be chosen again
      let head = {};
      try { head = JSON.parse(file) || {}; } catch { /* the server says what is wrong */ }
      if (!head.secrets) { await show(); return; }
      box.innerHTML = `<form class="stack-l">${pw(t('bk_pass'), 'b-open')}<div class="row"><button class="btn primary">${ic('key')}<span>${te('bk_open')}</span></button></div></form>`;
      $('#b-open').focus();
      $('form', box).onsubmit = guard(async (ev) => { ev.preventDefault(); password = $('#b-open').value; if (password) await show(); });
    });
  },

  async system(el, alive, draw) {
    const ver = await api('GET', '/version');
    if (alive.stop) return;
    const base = location.origin + location.pathname.replace(/[^/]*$/, '');
    const scrape = `scrape_configs:\n  - job_name: streamlink-studio\n    metrics_path: /metrics\n    authorization:\n      credentials: <STUDIO_METRICS_TOKEN>\n    static_configs:\n      - targets: ['${location.host}']`;
    el.innerHTML = `<section class="card" id="hc"><p class="muted">${te('loading')}</p></section><div id="st"></div>
      <details class="card"><summary>${ic('gear')}${te('sys_tools')}</summary><div class="inner">${pair(field(t('set_streamlink_path'), 'sl', settings.streamlink_bin, { ph: 'streamlink', hint: ver.streamlink.found ? ver.streamlink.version : t('tool_missing') }), field(t('set_ffmpeg_path'), 'ff', settings.ffmpeg_bin, { ph: 'ffmpeg', hint: ver.ffmpeg.found ? ver.ffmpeg.version : t('tool_missing') }))}<p class="muted">${te('set_tools_hint')}</p></div></details>
      <details class="card"><summary>${ic('chart')}${te('mon_title')}</summary><div class="inner"><p class="muted">${te('mon_hint')}</p><b>${te('mon_metrics_url')}</b>${copyable(base + 'metrics')}<b>${te('mon_scrape')}</b>${copyable(scrape)}<p class="muted">${te('mon_token_hint')}</p><div class="row"><a class="btn" href="grafana/streamlink-studio-dashboard.json" download>${ic('down')}<span>${te('mon_grafana_dl')}</span></a></div><p class="muted">${te('mon_grafana_hint')}</p></div></details>`;
    wireCopy(el);
    saveBar(el, () => saveSettings({ streamlink_bin: v('sl'), ffmpeg_bin: v('ff') }), draw);
    const load = async () => {
      const [h, s] = await Promise.all([api('GET', '/health'), api('GET', '/stats')]);
      if (alive.stop || !$('#hc')) return;
      const y = s.system, name = (c) => { const k = 'hc_' + c.id, x = t(k); return x === k ? c.id : x; };
      $('#hc').innerHTML = `<h2 class="vx ${{ ok: 'ok', warn: 'warn', error: 'bad' }[h.status]}">${te('hc_overall_' + h.status)}</h2>${kv([[t('st_uptime_app'), esc(fmtSpan(y.uptime_app))], ...h.checks.map((c) => [name(c), esc(c.detail || t('hc_fine')), { warn: 'warn', error: 'bad' }[c.status]]),
        [t('st_app_memory'), fmtSize(y.app_mem)], ...(y.mem_total ? [[t('st_memory'), t('x_of_y', { x: fmtSize(y.mem_total - y.mem_avail), y: fmtSize(y.mem_total) })]] : []), [t('st_load'), `${y.load1.toLocaleString(lang, { maximumFractionDigits: 2 })} (${te('st_cpus', { n: y.cpus })})`]])}`;
      const use = (list, nm) => list.map((g) => `<div class="use"><span>${esc(nm(g.name))}</span><small>${fmtSize(g.size)}</small>${bar((g.size / (list[0].size || 1)) * 100)}</div>`).join('');
      const top = Math.max(1, ...s.days.map((x) => x.size));
      const more = $('#st details')?.open;
      $('#st').innerHTML = s.streamers.length ? card(['chart', t('sys_space')], use(s.streamers, (n) => n), `<p class="muted">${te(s.days_left <= 0 ? 'st_days_left_unknown' : s.days_left > 3650 ? 'st_days_left_many' : 'st_days_left', { days: Math.floor(s.days_left) })}</p>
        <details ${more ? 'open' : ''}><summary>${te('sys_more')}</summary><div class="inner"><b>${te('st_activity')}</b><div class="days" role="img" aria-label="${te('st_max_day', { size: fmtSize(top) })}">${s.days.map((x) => `<i title="${esc(x.date)}: ${fmtSize(x.size)}" style="height:${x.size ? Math.max(4, (x.size / top) * 100) : 1}%"></i>`).join('')}</div><small>${te('st_max_day', { size: fmtSize(top === 1 ? 0 : top) })} · ${te('st_week', { size: fmtSize(s.week_size) })}</small>
        <b>${te('st_by_platform')}</b>${use(s.platforms, platformName)}<b>${te('st_largest')}</b><ul class="plan">${s.largest.map((r) => `<li><span>${esc(r.name)}</span><small>${esc(r.streamer)} · ${fmtSize(r.size)}</small></li>`).join('')}</ul></div></details>`) : '';
      alive.later(() => load().catch(() => {}), 15000);
    };
    load().catch((e) => { if ($('#hc')) $('#hc').innerHTML = `<p class="vx bad">${esc(e.message)}</p>`; });
  },

  log(el, alive) {
    let channel = '', level = 'info', sig = '', id = 0;
    el.innerHTML = card('', pair(select(t('log_channel'), 'l-c', [['', t('log_all_channels')]], '', '', 'data-free'), select(t('log_level'), 'l-l', ['info', 'warn', 'error'].map((k) => [k, t('log_lv_' + k)]), level, '', 'data-free')), `<div id="l-list"></div><div class="row">${btn(t('log_clear'), 'bin', 'id="l-x"', 'ghost danger')}</div><p class="muted">${te('log_hint')}</p>`);
    const load = async () => {
      const my = ++id;
      const r = await api('GET', '/events?' + new URLSearchParams({ level, limit: '300', ...(channel ? { channel } : {}) }));
      if (alive.stop || my !== id || !$('#l-list')) return;
      const c = $('#l-c'), html = `<option value="">${te('log_all_channels')}</option>` + r.channels.map((x) => `<option value="${esc(x.id)}">${esc(x.name)}</option>`).join('');
      if (c.dataset.h !== html) { c.innerHTML = html; c.dataset.h = html; c.value = channel; }
      const s = JSON.stringify(r.items);
      if (s !== sig && !$('#l-list details[open]')) {
        sig = s;
        $('#l-list').innerHTML = r.items.map((e) => `<div class="logrow"><span class="vx ${{ error: 'bad', warn: 'warn' }[e.level] || ''}"><strong>${esc(e.channel || t('log_system'))}</strong> ${esc(e.msg)}</span><small>${esc(fmtWhen(e.last || e.time))}${e.platform ? ' · ' + esc(platformName(e.platform)) : ''}${e.count > 1 ? ' · ' + te('log_times', { n: e.count }) : ''}</small>
          ${e.detail ? `<details><summary>${te('log_details')}</summary><pre>${esc(e.detail)}</pre></details>` : ''}</div>`).join('') || emptyBox('log', t('log_none'));
      }
      alive.later(() => load().catch(() => {}), 5000);
    };
    const again = guard(async () => { sig = ''; $('#l-list').innerHTML = ''; await load(); });
    $('#l-c').onchange = (e) => { channel = e.target.value; again(); };
    $('#l-l').onchange = (e) => { level = e.target.value; again(); };
    $('#l-x').onclick = guard(async () => { if (await ask(t('log_clear_q'), t('log_clear_text'), t('log_clear'))) { await api('DELETE', '/events'); again(); } });
    return load();
  },

  updates: updatesPage,
};

/* ------------------------------------------------------------ updates */
const BUSY = ['downloading', 'verifying', 'installing', 'restarting'];
async function updatesPage(el, alive) {
  let st = await api('GET', '/update'), down = false;
  if (alive.stop) return;
  const applying = () => down || BUSY.includes(st.apply?.state);
  const ch = (c) => t('upd_ch_' + c);
  const draw = () => {
    if (alive.stop) return;
    const { current: cur, check: chk, apply: ap = {} } = st, last = chk?.latest;
    const notes = (open) => (last.notes ? `<details ${open ? 'open' : ''}><summary>${te('upd_notes')}</summary><div class="notes">${markdown(last.notes)}</div></details>` : '');
    let top;
    if (applying()) top = card(t(down ? 'upd_state_restarting' : 'upd_state_' + ap.state, { percent: ap.percent || 0 }), ap.state === 'downloading' ? bar(ap.percent || 0) : bar(null, 'run'));
    else if (ap.state === 'restart_manual') top = card(t('upd_manual_restart'));
    else if (chk?.error) top = card(['warn', t('upd_check_failed')], `<p class="vx bad">${esc(chk.error)}</p>`);
    else if (chk?.available) {
      const pub = last.published && !String(last.published).startsWith('0001');
      top = card(['upd', t('upd_available', { version: last.tag })], pub ? `<p class="muted">${te('upd_published')}: ${esc(fmtWhen(last.published))}</p>` : '', ap.state === 'error' ? `<p class="note bad">${te('upd_error')}: ${esc(ap.error)}</p>` : '',
        notes(true),
        st.can_update ? `<div class="row">${btn(t('upd_apply'), 'up', 'id="u-go"', 'primary')}<a href="${esc(last.url)}" target="_blank" rel="noopener noreferrer">${te('upd_release_page')}</a></div>`
          : `<div class="note"><p>${te('upd_cannot_title')} ${te('upd_reason_' + st.reason)} ${te('upd_run_command')}</p></div>${copyable(st.command)}<a href="${esc(last.url)}" target="_blank" rel="noopener noreferrer">${te('upd_release_page')}</a>`);
    } else top = card(['done', t(chk ? 'upd_up_to_date' : 'upd_not_checked')], last && (last.tag === cur.version || (cur.commit && last.commit?.startsWith(cur.commit.slice(0, 7)))) ? notes(false) : '');
    el.innerHTML = top + card('', kv([[t('upd_current'), esc(cur.version) + (cur.commit ? ` <code>${esc(cur.commit.slice(0, 7))}</code>` : '')], [t('upd_installed_channel'), esc(ch(cur.installed_channel))]]),
      select(t('upd_channel'), 'u-ch', ['stable', 'beta', 'nightly'].map((c) => [c, ch(c)]), st.channel, st.channel !== cur.installed_channel ? t('upd_channel_differs', { channel: ch(cur.installed_channel) }) : ''), toggle(t('upd_auto'), 'id="u-auto"', settings.update_auto),
      `<div class="row">${btn(t('upd_check'), 'upd', `id="u-chk" ${applying() ? 'disabled' : ''}`)}<span class="muted">${chk ? te('upd_checked', { when: fmtWhen(chk.checked_at) }) : ''}</span></div>`);
    const check = async () => { const b = $('#u-chk'); b.disabled = true; $('span', b).textContent = t('upd_checking'); try { st = await api('POST', '/update/check'); } finally { draw(); } refresh(); };
    $('#u-chk').onclick = guard(check);
    $('#u-ch').onchange = guard(async (e) => { await saveSettings({ update_channel: e.target.value }); await check(); });
    $('#u-auto').onchange = guard(async (e) => { await saveSettings({ update_auto: e.target.checked }); toast(t('saved')); });
    if ($('#u-go')) $('#u-go').onclick = guard(async () => {
      const n = state.active?.length || 0;
      if (!await ask(t('upd_apply_q', { version: last.tag }), t('upd_apply_text') + (n ? ' ' + t(settings.resume_minutes ? 'upd_apply_resume' : 'upd_apply_recordings', { count: n }) : ''), t('upd_apply'), false)) return;
      st = await api('POST', '/update/apply'); draw(); alive.later(watch, 800);
    });
  };
  /* follow the progress; after the restart wait for the new version and reload the page */
  const watch = async () => {
    try {
      if (down || st.apply?.state === 'restarting') {
        const r = await fetch('api/version', { cache: 'no-store' });
        if (r.ok) { const j = await r.json(); if (j.version !== st.current.version || (j.commit || '') !== (st.current.commit || '')) { location.reload(); return; } }
      } else { st = await api('GET', '/update'); draw(); }
    } catch { if (!down) { down = true; draw(); } }
    if (applying()) alive.later(watch, 1200);
  };
  wireCopy(el);
  draw();
  if (applying()) alive.later(watch, 800);
}
