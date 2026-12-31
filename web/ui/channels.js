/* Channels: what is being recorded, what needs attention, the rest; and the form of one channel. */
import { $, $$, esc, enc, t, te, api, toast, guard, ic, emptyBox, btn, link, avatar, field, select, toggle, pair, card, secret, saveBar, clearDirty, ask, fmtSize, fmtClock, platformName, state, settings, refresh } from './core.js';

export const qualities = () => [['best', t('q_best')], ...['1080p60', '1080p', '720p60', '720p', '480p'].map((q) => [q, q]), ['audio_only', t('q_audio')]];
/* A list of usual qualities that also keeps an unusual value typed earlier. */
export function qualityField(label, id, cur, hint, empty) {
  const list = [...(empty ? [['', empty]] : []), ...qualities()];
  if (!list.some(([v]) => v === cur)) list.push([cur, cur]);
  return select(label, id, [...list, ['~', t('q_other')]], cur, hint, 'data-quality');
}
export const wireQuality = (root) => $$('[data-quality]', root).forEach((s) => {
  s.onchange = () => {
    if (s.value !== '~') return;
    const i = document.createElement('input');
    i.type = 'text'; i.id = s.id; i.placeholder = '1080p,720p,best';
    s.replaceWith(i); i.focus();
  };
});

const ago = (d) => { const m = Math.round((Date.now() - new Date(d)) / 60000); return m < 1 ? t('ago_now') : m < 60 ? t('ago_min', { n: m }) : t('ago_h', { n: Math.round(m / 60) }); };
const meta = (...a) => esc(a.filter(Boolean).join(' · '));

/* A failed channel in plain words, with the button that helps. */
function problem(c) {
  const p = c.plugin;
  if (c.status === 'auth_error') {
    if (p === 'patreon') return [t(c.has_patreon_session || settings.has_patreon_session ? 'pr_patreon_old' : 'pr_patreon'), link(t('pr_patreon_go'), 'key', c.has_patreon_session ? `#/channel/${c.id}` : '#/settings/accounts', '', 'primary')];
    if (p === 'twitch') return [t('pr_twitch'), link(t('pr_twitch_go'), 'key', c.auth_mode === 'custom' ? `#/channel/${c.id}` : '#/settings/accounts', '', 'primary')];
    return [t('pr_auth'), link(t('pr_auth_go'), 'key', `#/channel/${c.id}`, '', 'primary')];
  }
  return [t('pr_other'), btn(t('ch_check'), 'upd', `data-act="check" data-id="${c.id}"`)];
}

export function channelsView() {
  const root = $('#view');
  root.innerHTML = '<div class="narrow-page"><div class="pagehead"><h1></h1></div><div id="ch-list"></div></div>';
  $('.pagehead').insertAdjacentHTML('beforeend', link(t('ch_add'), 'plus', '#/channel/new', '', 'primary'));
  let sig = '';
  const list = $('#ch-list');
  list.addEventListener('click', guard(async (e) => {
    const b = e.target.closest('[data-act]');
    if (!b) return;
    b.disabled = true;
    try { await api('POST', `/channels/${b.dataset.id}/${b.dataset.act}`); } finally { b.disabled = false; }
    toast(t({ stop: 'rec_stopping', record: 'rec_starting', check: 'ch_checking' }[b.dataset.act]));
    sig = ''; await refresh();
  }));
  list.addEventListener('change', guard(async (e) => {
    const id = e.target.dataset.auto;
    if (!id) return;
    try { await api('PUT', `/channels/${id}`, { auto_record: e.target.checked }); } catch (err) { e.target.checked = !e.target.checked; throw err; }
    toast(t(e.target.checked ? 'ch_auto_on' : 'ch_auto_off')); sig = ''; await refresh();
  }));
  const rowHtml = (c, sub, cls, action) => `<div class="chrow">${avatar(c.display_name, c.plugin)}<div class="grow"><strong>${esc(c.display_name)}</strong><span class="vx ${cls}">${sub}</span></div>
    <label class="auto"><span>${te('ch_auto_short')}</span><input type="checkbox" role="switch" data-auto="${c.id}" ${c.auto_record ? 'checked' : ''} aria-label="${te('ch_auto_x', { name: c.display_name })}"></label>
    ${action}<a class="ibtn" href="${esc(c.url)}" target="_blank" rel="noopener noreferrer" aria-label="${te('ch_open_x', { name: c.display_name })}" title="${te('watch_stream')}">${ic('ext', 20)}</a>${link(t('ch_setup'), 'gear', `#/channel/${c.id}`, `aria-label="${te('ch_setup_x', { name: c.display_name })}"`)}</div>`;
  const update = () => {
    const chs = state.channels;
    const rec = chs.filter((c) => c.status === 'recording'), bad = chs.filter((c) => ['auth_error', 'error'].includes(c.status));
    const rest = chs.filter((c) => !rec.includes(c) && !bad.includes(c)).sort((a, b) => (b.status === 'live') - (a.status === 'live'));
    $('.pagehead h1').textContent = !chs.length ? t('nav_channels') : rec.length ? t('ch_now', { n: rec.length }) : t('ch_now_none');
    const s = JSON.stringify(chs.map((c) => [c, c.last_check && ago(c.last_check)])) + settings.has_patreon_session;
    if (s !== sig && !list.contains(document.activeElement?.closest?.('details'))) {
      const focus = document.activeElement?.dataset?.auto || document.activeElement?.dataset?.id, kind = document.activeElement?.dataset?.auto ? 'auto' : 'id';
      sig = s;
      list.innerHTML = !chs.length ? `<div class="card">${emptyBox('tv', t('no_channels'), link(t('ch_add'), 'plus', '#/channel/new', '', 'primary'))}</div>` : `
        ${rec.length ? `<div class="lives">${rec.map((c) => `<section class="live"><div class="row nowrap">${avatar(c.display_name, c.plugin)}<div class="grow"><strong>${esc(c.display_name)}</strong><span>${esc(c.title || t('state_rec'))}</span></div><a class="ibtn" href="#/channel/${c.id}" aria-label="${te('ch_setup_x', { name: c.display_name })}" title="${te('ch_setup')}">${ic('gear', 20)}</a></div>
          <div class="live-b"><div><span class="clock">${fmtClock((Date.now() - new Date(c.recording_since)) / 1000)}</span><span>${meta(platformName(c.plugin), c.recording_quality, c.recording_size ? fmtSize(c.recording_size) : '', c.chat_messages != null ? t('ch_chat_n', { n: c.chat_messages.toLocaleString() }) : '')}</span></div><div class="row">${c.recording_file ? link(t('p_play'), 'play', `#/video?ref=${enc(c.recording_file)}`, `aria-label="${te('watch_x', { name: c.display_name })}"`) : ''}${btn(t('stop'), 'stop', `data-act="stop" data-id="${c.id}" aria-label="${te('ch_stop_x', { name: c.display_name })}"`, 'danger')}</div></div></section>`).join('')}</div>` : ''}
        ${bad.length ? card(['warn', t('ch_attention')], bad.map((c) => { const [text, act] = problem(c); return rowHtml(c, esc(text), 'warn', act) + (c.error ? `<details class="more"><summary>${te('ch_details')}</summary><p>${esc(c.error)}</p></details>` : ''); }).join('')) : ''}
        ${rest.length ? card(rec.length || bad.length ? ['tv', t('ch_rest')] : '', rest.map((c) => (c.status === 'live'
    ? rowHtml(c, meta(t('ch_live'), c.title), 'ok', btn(t('ch_record'), 'rec', `data-act="record" data-id="${c.id}"`, 'primary'))
    : rowHtml(c, c.status === 'checking' ? te('ch_checking') : meta(t('ch_offline'), c.last_check ? t('ch_checked', { ago: ago(c.last_check) }) : ''), '', btn(t('ch_check'), 'upd', `data-act="check" data-id="${c.id}"`)))).join('')) : ''}`;
      if (focus) $(`[data-${kind}="${focus}"]`, list)?.focus({ preventScroll: true });
    } else $$('.clock', list).forEach((el, k) => { if (rec[k]) el.textContent = fmtClock((Date.now() - new Date(rec[k].recording_since)) / 1000); });
  };
  return { update };
}

/* ------------------------------------------------------- one channel */
const siteOf = (u) => (/(^|[/.])twitch\.tv/i.test(u) ? 'twitch' : /(^|[/.])patreon\.com/i.test(u) ? 'patreon' : 'other');

export function channelView(id) {
  const root = $('#view');
  const isNew = id === 'new';
  root.innerHTML = `<div class="form-page"><a class="backlink" href="#/channels">${ic('back')}${te('nav_channels')}</a><div id="ch-form"></div></div>`;
  let cookies = null; // null | {text} | 'remove'
  const draw = (ch) => {
    cookies = null;
    const el = $('#ch-form');
    el.innerHTML = `<h1>${isNew ? te('ch_new') : te('ch_edit', { name: ch.display_name })}</h1>
      ${card('', field(t('ch_url'), 'f-url', ch.url, { ph: 'https://twitch.tv/…', attrs: 'inputmode="url" autocapitalize="none" required' }),
    pair(field(t('ch_name'), 'f-name', ch.name, { hint: t('ch_name_hint') }), qualityField(t('ch_quality'), 'f-q', ch.quality, t('ch_quality_hint'), t('q_default', { q: settings.default_quality === 'best' ? t('q_best') : settings.default_quality }))),
    toggle(t('ch_auto'), 'id="f-auto"', ch.auto_record, t('ch_auto_hint')))}
      <div data-site="twitch">${card(['key', t('ch_twitch')], select(t('ch_token'), 'f-mode', [['global', t('ch_token_global')], ['custom', t('ch_token_own')]], ch.auth_mode),
    `<div id="f-tokbox">${secret(t('oauth_token'), 'f-token', ch.has_token, t('ch_token_hint'))}</div>`, toggle(t('ch_ads'), 'id="f-ads"', ch.disable_ads), toggle(t('ch_ll'), 'id="f-ll"', ch.low_latency, t('ch_ll_hint')))}</div>
      <div data-site="patreon">${card(['key', t('ch_patreon')], secret('session_id', 'f-sid', ch.has_patreon_session, t('ch_sid_hint'), settings.has_patreon_session ? t('ch_sid_global') : ''))}</div>
      ${card(['cookie', t('ch_cookies')], `<p class="muted">${te('cookies_hint')}</p><div class="row">${btn(t('upload_cookies'), 'up', 'id="ck-up"')}<span class="muted" id="ck-st"></span>${btn(t('secret_clear'), 'bin', 'id="ck-rm"', 'ghost danger')}</div><input type="file" id="ck-file" accept=".txt,text/plain" hidden>`)}
      <details class="card"><summary>${te('ch_more')}</summary><div class="inner">
        ${pair(select(t('ch_chat'), 'f-chat', [['', t('chat_ch_default')], ['on', t('chat_ch_on')], ['off', t('chat_ch_off')]], ch.chat, t('ch_chat_hint')), field(t('ch_interval'), 'f-iv', ch.check_interval || '', { type: 'number', ph: String(settings.default_interval || 60), attrs: 'min="15" inputmode="numeric"', hint: t('ch_interval_hint') }))}
        ${field(t('ch_template'), 'f-tpl', ch.filename_template, { ph: settings.default_template, hint: t('ch_template_hint') })}
        ${field(t('proxy'), 'f-proxy', ch.proxy, { ph: 'http://user:pass@host:port' })}
        <label class="field"><b>${te('headers')}</b><textarea id="f-head" rows="2" placeholder="Name=Value">${esc(ch.headers)}</textarea><small>${te('headers_hint')}</small></label>
        ${pair(field(t('email'), 'f-mail', ch.email), secret(t('password'), 'f-pass', ch.has_password))}
        ${field(t('extra_args'), 'f-extra', ch.extra_args, { ph: '--stream-segment-threads 2' })}</div></details>
      ${card('', `<div class="row">${btn(t('ch_test'), 'check', 'id="f-test"')}</div><p class="muted" id="f-res" role="status">${te('ch_test_hint')}</p>`)}
      ${isNew ? '' : `<div class="row">${btn(t('ch_delete'), 'bin', 'id="f-del"', 'danger')}<span class="muted">${te('ch_delete_hint')}</span></div>`}`;
    wireQuality(el);
    const val = (x) => $(x).value.trim();
    const cleared = {};
    const sync = () => {
      const s = siteOf(val('#f-url'));
      $$('[data-site]', el).forEach((x) => { x.hidden = x.dataset.site !== s; });
      $('#f-tokbox').hidden = $('#f-mode').value !== 'custom';
      const has = cookies === 'remove' ? false : cookies ? true : ch.has_cookies;
      $('#ck-st').textContent = t(cookies?.text !== undefined ? 'cookie_pending' : has ? 'cookie_loaded' : 'cookie_none');
      $('#ck-rm').hidden = !has;
    };
    const collect = () => {
      const b = { url: val('#f-url'), name: val('#f-name'), quality: val('#f-q'), auto_record: $('#f-auto').checked, auth_mode: $('#f-mode').value, disable_ads: $('#f-ads').checked, low_latency: $('#f-ll').checked,
        check_interval: +val('#f-iv') || 0, proxy: val('#f-proxy'), chat: $('#f-chat').value, filename_template: val('#f-tpl'), headers: $('#f-head').value, email: val('#f-mail'), extra_args: val('#f-extra') };
      for (const [f, k] of [['#f-token', 'oauth_token'], ['#f-sid', 'patreon_session'], ['#f-pass', 'password']]) { if ($(f).value) b[k] = $(f).value; else if (cleared[f]) b[k] = ''; }
      return b;
    };
    const save = async () => {
      const saved = isNew ? await api('POST', '/channels', collect()) : await api('PUT', `/channels/${ch.id}`, collect());
      if (cookies === 'remove') { if (ch.has_cookies) await api('DELETE', `/channels/${saved.id}/cookies`); } else if (cookies) await api('PUT', `/channels/${saved.id}/cookies`, cookies.text, true);
      await refresh();
    };
    const barSync = saveBar(el, save, () => { if (isNew || !root.isConnected) location.hash = '#/channels'; else start(); }, () => cookies !== null || Object.keys(cleared).length > 0);
    el.addEventListener('input', sync);
    el.addEventListener('change', sync);
    $$('[data-clear]', el).forEach((b) => { b.onclick = () => { cleared['#' + b.dataset.clear] = true; const i = $('#' + b.dataset.clear); i.value = ''; i.placeholder = t('secret_gone'); b.parentElement.remove(); barSync(); }; });
    $('#ck-up').onclick = () => $('#ck-file').click();
    $('#ck-rm').onclick = () => { cookies = ch.has_cookies ? 'remove' : null; sync(); barSync(); };
    $('#ck-file').onchange = async (e) => { const f = e.target.files[0]; if (f) { cookies = { text: await f.text() }; sync(); barSync(); } };
    $('#f-test').onclick = guard(async () => {
      const box = $('#f-res'), b = $('#f-test');
      b.disabled = true; box.textContent = t('testing');
      try {
        const r = await api('POST', '/channels/test', { ...collect(), ...(isNew ? {} : { id: ch.id }) });
        box.className = r.live ? 'vx ok' : r.auth_error || r.error ? 'vx warn' : 'muted';
        box.textContent = r.live ? [t('test_live', { streams: r.streams.join(', ') || 'best' }), r.resolved ? t('test_resolved', { resolved: r.resolved }) : ''].filter(Boolean).join(' ')
          : r.auth_error ? t('test_auth_error', { error: r.error }) : r.error ? t('test_error', { error: r.error }) : t('test_offline');
      } catch (e) { box.textContent = t('ch_test_hint'); throw e; } finally { b.disabled = false; }
    });
    if (!isNew) $('#f-del').onclick = guard(async () => {
      if (!await ask(t('ch_delete_q', { name: ch.display_name }), t('ch_delete_hint'), t('ch_delete'))) return;
      await api('DELETE', `/channels/${ch.id}`);
      clearDirty(); toast(t('ch_deleted')); await refresh(); location.hash = '#/channels';
    });
    sync();
    if (isNew) $('#f-url').focus();
  };
  const start = () => {
    const ch = isNew ? { url: '', name: '', quality: '', auto_record: true, auth_mode: 'global', disable_ads: true, low_latency: false, chat: '' } : state.channels.find((c) => c.id === id);
    if (ch) draw(ch); else $('#ch-form').innerHTML = `<p class="empty">${te('ch_missing')}</p>`;
  };
  start();
  return {};
}
