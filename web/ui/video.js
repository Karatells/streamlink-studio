/* One page for watching: player, chat activity, chat, moments and cutting.
   #/video?ref=<name | saved/path>&tab=chat|mom|cut */
import { $, $$, esc, enc, encPath, t, te, api, toast, guard, ic, duo, solid, emptyBox, btn, link, select, field, pair, fmtSize, fmtWhen, fmtClock, fmtTime, parseTime, platformName, refresh } from './core.js';
import { titleOf, isKept, rel, pickFolder, moveTo, toggleKeep, askDelete, compressDialog, convert, showJobs, report } from './dialogs.js';
import { stateOf, fileUrl } from './library.js';

const NATIVE = ['mp4', 'm4v', 'webm', 'mov']; // containers browsers can play
const BINS = 96;
const opts = { sens: 'normal', mode: 'fast', dest: null }; // remembered between videos; dest null = not chosen yet

export function videoView(_, params) {
  let ref = params.get('ref') || '', tab = params.get('tab');
  let item = null, folders = [], dur = 0, act = null, moments = null, gone = false;
  let lines = null, chatQ = '', lastChat = '', a = 0, b = 0;
  const off = new Set(); // moments the user switched off
  const root = $('#view');
  root.innerHTML = `<div class="vpage"><button type="button" class="backlink" id="v-back">${ic('back')}${te('nav_library')}</button><div id="v-body"><p class="empty">${te('loading')}</p></div></div>`;
  $('#v-back').onclick = () => { if (history.state?.lib) history.back(); else location.hash = '#/library'; };
  const chatUrl = (fmt, dl) => (isKept(ref) ? `api/files/chat/${fmt}/${encPath(rel(ref))}` : `api/recordings/${enc(ref)}/chat/${fmt}`) + (dl ? '?dl=1' : '');
  const video = () => $('#v-player');
  const has = (f) => (item.chat || []).includes(f);

  const load = async () => {
    const l = await api('GET', '/library');
    if (gone) return false;
    folders = l.folders;
    const next = l.items.find((i) => i.ref === ref);
    if (!next && item) return false; // deleted elsewhere: keep what is on screen
    item = next;
    return true;
  };

  const draw = () => {
    if (!item || !item.media) { $('#v-body').innerHTML = `<p class="empty">${te('v_missing')}</p>`; return; }
    if (!tab) tab = (item.chat || []).length ? 'chat' : 'cut';
    const native = NATIVE.includes(item.ext) && !item.recording;
    $('#v-body').innerHTML = `<div class="vcols"><div class="vmain">
        ${item.recording ? `<div class="noplay">${duo('rec', 52)}<p>${te('v_recording')}</p></div>` : `<video id="v-player" controls playsinline preload="metadata" src="${esc(fileUrl(ref, 'stream'))}"></video>`}
        <div class="note" id="v-note" ${native || item.recording ? 'hidden' : ''}><p>${te('rec_not_native')}</p>${item.ext === 'mp4' ? '' : btn(t('to_mp4'), 'mp4', 'data-v="mp4"')}</div>
        <div id="v-line" hidden><div class="tl"><div class="tl-bars"></div><div class="tl-sel" hidden></div><div class="tl-head"></div>
          <input type="range" id="t-in" min="0" max="1" step="0.1" aria-label="${te('trim_in')}" hidden><input type="range" id="t-out" min="0" max="1" step="0.1" aria-label="${te('trim_out')}" hidden></div>
          <div class="tl-cap"><span id="t-now">0:00:00</span><span id="t-cap"></span><span id="t-dur"></span></div></div>
        <div class="vinfo" id="v-info"></div></div>
      <section class="card vside" aria-label="${te('v_tools')}"><div class="seg" role="tablist">${[['chat', 'v_chat', 'chat'], ['mom', 'v_moments', 'star'], ['cut', 'rec_trim', 'cut']].map(([k, l, i]) => `<button type="button" role="tab" id="tab-${k}" aria-controls="v-tab" data-tab="${k}">${duo(i, 20)}<span>${te(l)}</span></button>`).join('')}</div><div id="v-tab" role="tabpanel"></div></section></div>`;
    info(); wirePlayer(); drawTab();
    if (has('jsonl')) api('GET', `/activity?ref=${enc(ref)}&bins=${BINS}`).then((r) => { if (gone) return; act = r; if (!dur) setDur(r.duration); drawLine(); }).catch(() => {});
  };

  const info = () => {
    const [st, cls] = stateOf(item);
    $('#v-info').innerHTML = `<div><h1>${esc(titleOf(item))}</h1><p class="muted">${esc([item.streamer, platformName(item.platform), fmtWhen(item.started), fmtSize(item.size)].filter(Boolean).join(' · '))}</p><p class="vx ${cls}">${esc(st)}</p></div>
      ${item.recording ? '' : `<div class="row">${btn(t(item.kept ? 'unkeep' : 'keep'), 'pin', 'data-v="keep"', item.kept ? 'kept' : '')}${btn(t('to_folder'), 'folder', 'data-v="mv"')}${link(t('download'), 'down', fileUrl(ref, 'download'), 'download')}${btn(t('rec_compress'), 'zip', 'data-v="zip"')}${btn(t('delete'), 'bin', 'data-v="del"', 'danger')}</div>`}`;
  };

  /* ---- player and the timeline below it */
  const setDur = (d) => {
    if (!isFinite(d) || d <= 0) return;
    dur = d;
    if (!b || b > d) b = d;
    $('#t-dur').textContent = fmtClock(d);
    for (const id of ['#t-in', '#t-out']) $(id).max = d;
    $('#v-line').hidden = false;
    drawLine(); paintCut();
  };
  const seek = (s, playIt) => { const v = video(); if (!v) return; v.currentTime = Math.max(0, Math.min(dur || s, s)); if (playIt) v.play().catch(() => {}); };
  const wirePlayer = () => {
    const v = video();
    if (!v) return;
    v.onloadedmetadata = () => { if (!gone) setDur(v.duration); };
    v.onerror = () => { if (v.getAttribute('src')) $('#v-note').hidden = false; };
    v.ontimeupdate = v.onseeked = () => {
      if (gone) return;
      if (dur) $('.tl-head').style.left = (v.currentTime / dur) * 100 + '%';
      $('#t-now').textContent = fmtClock(v.currentTime);
      followChat();
    };
  };
  const drawLine = () => {
    const bins = act?.messages ? act.bins : null, max = bins && Math.max(...bins, 1);
    const hot = bins && [...bins].sort((x, y) => y - x)[Math.floor(BINS / 12)];
    $('.tl').classList.toggle('flat', !bins);
    $('.tl-bars').innerHTML = bins ? bins.map((n) => `<i class="${n >= hot && n > 1 ? 'hot' : ''}" style="height:${Math.max(6, (n / max) * 100)}%"></i>`).join('') : '';
    $('#t-cap').textContent = bins ? t('v_activity') : '';
  };

  /* ---- chat: replayed along with the video, or searched */
  const parse = (txt, fmt) => {
    const out = [];
    for (const l of txt.split('\n')) {
      if (!l) continue;
      if (fmt === 'jsonl') {
        try { const m = JSON.parse(l); if (m.text !== undefined) out.push({ s: m.offset, n: m.kind === 'event' ? '' : m.name || m.user || '', x: m.text }); } catch { /* cut line */ }
      } else {
        const m = l.match(/^\[(\d+):(\d\d):(\d\d)\] (?:([^:*]{1,60}): )?(.*)$/);
        if (m) out.push({ s: +m[1] * 3600 + +m[2] * 60 + +m[3], n: m[4] || '', x: m[5] });
      }
    }
    return out;
  };
  const hue = (s) => { let h = 0; for (const c of s) h = (h * 31 + c.charCodeAt(0)) % 360; return h; };
  const followChat = (force) => {
    const box = $('#c-list');
    if (tab !== 'chat' || !box || !lines) return;
    const v = video(), now = v?.currentTime || 0, q = chatQ.toLowerCase();
    let show;
    if (q) show = lines.filter((l) => l.x.toLowerCase().includes(q) || l.n.toLowerCase().includes(q));
    else if (now < 1) show = lines.slice(0, 200);
    else {
      let lo = 0, hi = lines.length;
      while (lo < hi) { const m = (lo + hi) >> 1; if (lines[m].s <= now) lo = m + 1; else hi = m; }
      show = lines.slice(Math.max(0, lo - 120), lo);
    }
    const key = q + '|' + show.length + '|' + (show[0]?.s ?? '') + '|' + (show.at(-1)?.s ?? '');
    if (!force && key === lastChat) return;
    lastChat = key;
    $('#c-n').textContent = q ? t('chat_found', { count: show.length }) : t(now < 1 ? 'chat_start' : 'chat_follow');
    box.innerHTML = show.slice(0, 500).map((l) => `<button type="button" data-s="${l.s}"><time>${fmtClock(l.s)}</time><span>${l.n ? `<b style="--h:${hue(l.n)}">${esc(l.n)}</b> ` : ''}${esc(l.x)}</span></button>`).join('') || `<p class="empty">${te('chat_empty')}</p>`;
    box.scrollTop = !q && now >= 1 ? box.scrollHeight : 0;
  };
  const tabChat = (el) => {
    const fmts = item.chat || [];
    if (!fmts.length) { el.innerHTML = emptyBox('chat', t(item.platform === 'twitch' ? 'v_no_chat' : 'v_no_chat_platform')); return; }
    const fmt = ['txt', 'jsonl'].find((x) => fmts.includes(x));
    el.innerHTML = `${fmt ? `<label class="search">${ic('search')}<input type="search" id="c-q" value="${esc(chatQ)}" placeholder="${te('chat_search')}" aria-label="${te('chat_search')}"></label><p class="muted" id="c-n"></p><div class="chat" id="c-list"><p class="empty">${te('loading')}</p></div>` : `<p class="muted">${te('v_srt_only')}</p>`}
      <div class="row">${fmts.map((x) => link('.' + x, 'down', chatUrl(x, true), `download aria-label="${te('v_dl_chat', { fmt: x })}"`)).join('')}</div>`;
    if (!fmt) return;
    $('#c-q').oninput = (e) => { chatQ = e.target.value.trim(); followChat(); };
    $('#c-list').onclick = (e) => { const x = e.target.closest('[data-s]'); if (x) seek(+x.dataset.s, true); };
    if (lines) { followChat(true); return; }
    fetch(chatUrl(fmt), { headers: { Range: 'bytes=0-16777215' } }).then((r) => (r.ok ? r.text() : Promise.reject(new Error(r.statusText))))
      .then((x) => { lines = parse(x, fmt); followChat(true); }).catch((e) => { if ($('#c-list')) $('#c-list').innerHTML = `<p class="empty">${esc(e.message)}</p>`; });
  };

  /* ---- where clips go: folders, next to the original, or a new folder */
  const clips = () => folders.find((x) => x.path === 'clips' || x.path === t('v_clips'))?.path || t('v_clips');
  const destSelect = () => {
    const def = clips(), cur = opts.dest === null || (opts.dest !== '=' && !folders.some((x) => x.path === opts.dest)) ? def : opts.dest;
    const list = folders.map((x) => [x.path, t('v_folder', { name: x.path.split('/').join(' / ') })]);
    if (!list.some(([p]) => p === def)) list.unshift([def, t('v_folder', { name: def })]);
    return select(t('f_trim_dest'), 'x-dest', [...list, ['=', t('f_trim_same')], ['+', t('v_other_folder')]], cur, '', 'data-free');
  };
  const wireDest = () => {
    const s = $('#x-dest');
    if (!s) return;
    let prev = s.value;
    s.onchange = async () => {
      if (s.value !== '+') { prev = opts.dest = s.value; return; }
      s.value = prev;
      const d = await pickFolder({ title: t('f_trim_dest'), ok: t('v_choose') });
      if (d === null) return;
      folders = (await api('GET', '/files/tree')).folders;
      if (d && !folders.some((x) => x.path === d)) folders.push({ path: d });
      opts.dest = d || '=';
      drawTab();
    };
  };
  const withDest = (body) => { const d = $('#x-dest').value; if (d !== '=') body.dest = d; return body; };
  const modeSelect = () => select(t('trim_mode'), 'x-mode', [['fast', t('trim_fast')], ['accurate', t('trim_accurate')]], opts.mode, '', 'data-free');
  const wireMode = () => { $('#x-mode').onchange = (e) => { opts.mode = e.target.value; }; };

  /* ---- moments */
  const tabMom = (el) => {
    if (!has('jsonl')) { el.innerHTML = emptyBox('star', t('v_no_moments'), link(t('v_no_moments_go'), 'gear', '#/settings/recording')); return; }
    el.innerHTML = `<p class="muted">${te('mom_hint')}</p>${select(t('mom_sens'), 'm-s', ['normal', 'low', 'high'].map((k) => [k, t('mom_sens_' + k)]), opts.sens, '', 'data-free')}<div id="m-list"><p class="empty">${te('loading')}</p></div>
      ${modeSelect()}${destSelect()}${btn('', 'cut', 'id="m-go" disabled', 'primary wide')}`;
    wireDest(); wireMode();
    const go = $('#m-go');
    const paintGo = () => { const n = moments ? moments.length - off.size : 0; go.disabled = !n; $('span', go).textContent = t('mom_create', { count: n }); };
    const paintList = () => {
      if (!$('#m-list')) return;
      $('#m-list').innerHTML = moments.length ? moments.map((m, k) => `<div class="mom"><label><input type="checkbox" role="switch" data-m="${k}" ${off.has(k) ? '' : 'checked'} aria-label="${te('v_take', { time: fmtClock(m.start) })}"></label>
        <div><strong>${fmtClock(m.start)} – ${fmtClock(m.end)}</strong><small>${te('mom_msgs', { count: m.count })}${m.top?.length ? ' · ' + esc(m.top.join(', ')) : ''}</small></div><button type="button" class="ibtn fill" data-p="${k}" aria-label="${te('watch_x', { name: fmtClock(m.start) })}">${solid('play', 18)}</button></div>`).join('') : `<p class="empty">${te('mom_none')}</p>`;
      paintGo();
    };
    const get = async () => {
      moments = null; off.clear(); paintGo();
      $('#m-list').innerHTML = `<p class="empty">${te('loading')}</p>`;
      try { moments = (await api('GET', `/moments?ref=${enc(ref)}&sens=${opts.sens}`)).moments; paintList(); } catch (e) { if ($('#m-list')) $('#m-list').innerHTML = `<p class="empty">${esc(e.message)}</p>`; }
    };
    $('#m-s').onchange = (e) => { opts.sens = e.target.value; get(); };
    $('#m-list').onchange = (e) => { const k = +e.target.dataset.m; if (e.target.checked) off.delete(k); else off.add(k); paintGo(); };
    $('#m-list').onclick = (e) => { const p = e.target.closest('[data-p]'); if (p) seek(moments[+p.dataset.p].start, true); };
    go.onclick = guard(async () => {
      const list = moments.filter((m, k) => !off.has(k)).map((m) => ({ start: m.start, end: m.end }));
      go.disabled = true;
      try { await api('POST', '/moments/clip', withDest({ ref, clips: list, mode: opts.mode })); } finally { paintGo(); }
      toast(t('mom_started', { count: list.length }), false, showJobs()); refresh();
    });
    if (moments) paintList(); else get();
  };

  /* ---- cutting */
  const paintCut = () => {
    const on = tab === 'cut' && dur > 0;
    for (const id of ['#t-in', '#t-out']) $(id).hidden = !on;
    $('.tl-sel').hidden = !on;
    if (!on) return;
    $('#t-in').value = a; $('#t-out').value = b;
    Object.assign($('.tl-sel').style, { left: (a / dur) * 100 + '%', width: ((b - a) / dur) * 100 + '%' });
    if (!$('#x-in')) return;
    $('#x-in').value = fmtTime(a); $('#x-out').value = fmtTime(b);
    $('#x-len').textContent = t('v_length', { time: fmtClock(b - a) });
    $('#x-go').disabled = false;
  };
  const setIn = (s) => { a = Math.max(0, Math.min(s, b - 0.1)); paintCut(); };
  const setOut = (s) => { b = Math.min(dur, Math.max(s, a + 0.1)); paintCut(); };
  const tabCut = (el) => {
    el.innerHTML = `${pair(field(t('trim_in'), 'x-in', fmtTime(a), { attrs: 'inputmode="decimal" data-free' }), field(t('trim_out'), 'x-out', fmtTime(b), { attrs: 'inputmode="decimal" data-free' }))}
      ${pair(btn(t('trim_set_in'), 'cutIn', 'id="x-si"'), btn(t('trim_set_out'), 'cutOut', 'id="x-so"'))}<p class="muted" id="x-len">${te('v_cut_wait')}</p>${modeSelect()}${destSelect()}${btn(t('v_cut_go'), 'cut', 'id="x-go" disabled', 'primary wide')}`;
    wireDest(); wireMode();
    const typed = (e, set) => { const s = parseTime(e.target.value); if (Number.isNaN(s) || !dur) paintCut(); else set(s); };
    $('#x-in').onchange = (e) => typed(e, setIn);
    $('#x-out').onchange = (e) => typed(e, setOut);
    $('#x-si').onclick = () => { if (dur) setIn(video().currentTime); };
    $('#x-so').onclick = () => { if (dur) setOut(video().currentTime); };
    $('#x-go').onclick = guard(async () => {
      const body = withDest({ start: a, end: b, mode: opts.mode });
      if (isKept(ref)) await api('POST', '/files/trim', { ...body, path: rel(ref) });
      else await api('POST', `/recordings/${enc(ref)}/trim`, body);
      toast(t('trim_started'), false, showJobs()); refresh();
    });
    paintCut();
  };

  const drawTab = () => {
    $$('[data-tab]').forEach((x) => { x.setAttribute('aria-selected', String(x.dataset.tab === tab)); x.tabIndex = x.dataset.tab === tab ? 0 : -1; });
    const el = $('#v-tab');
    el.setAttribute('aria-labelledby', 'tab-' + tab);
    if (item.recording && tab !== 'chat') el.innerHTML = `<p class="empty">${te('v_after')}</p>`;
    else ({ chat: tabChat, mom: tabMom, cut: tabCut })[tab](el);
    paintCut();
  };
  const address = () => history.replaceState(history.state, '', `#/video?ref=${enc(ref)}&tab=${tab}`);
  const moved = (r) => { // the file has a new address: go on from the same second
    if (!r || r === ref) return;
    ref = r; address();
    const v = video(), at = v.currentTime, playing = !v.paused;
    v.src = fileUrl(ref, 'stream');
    v.addEventListener('loadedmetadata', () => { v.currentTime = at; if (playing) v.play().catch(() => {}); }, { once: true });
  };

  $('#v-body').addEventListener('input', (e) => {
    if (e.target.id === 't-in') { setIn(+e.target.value); seek(a); }
    if (e.target.id === 't-out') { setOut(+e.target.value); seek(b); }
  });
  $('#v-body').addEventListener('click', guard(async (e) => {
    const tb = e.target.closest('[data-tab]'), tl = e.target.closest('.tl'), x = e.target.closest('[data-v]');
    if (tb) { tab = tb.dataset.tab; address(); drawTab(); return; }
    if (tl && dur && e.target.tagName !== 'INPUT') { const r = tl.getBoundingClientRect(); seek(((e.clientX - r.left) / r.width) * dur); return; }
    if (!x) return;
    switch (x.dataset.v) {
      case 'keep': { const r = await toggleKeep(item); moved(r); break; }
      case 'mv': {
        const dest = await pickFolder({ title: t('f_move_to'), ok: t('f_move_here'), start: item.folder || '' });
        if (dest === null) return;
        const r = await moveTo([ref], dest);
        report(r, t('f_moved', { count: r.done.length })); moved(r.map.get(ref)); break;
      }
      case 'zip': await compressDialog([item]); break;
      case 'mp4': await convert(ref); break;
      case 'del': if ((await askDelete([{ ref, name: titleOf(item), size: item.size }])).length) location.replace('#/library'); return;
    }
    if (await load()) info();
  }));
  $('#v-body').addEventListener('keydown', (e) => {
    if (!e.target.dataset?.tab || !['ArrowLeft', 'ArrowRight'].includes(e.key)) return;
    const all = $$('[data-tab]'), n = all[(all.indexOf(e.target) + (e.key === 'ArrowRight' ? 1 : all.length - 1)) % all.length];
    n.focus(); n.click();
  });
  load().then(() => { if (!gone) draw(); }).catch((e) => { $('#v-body').innerHTML = `<p class="empty">${esc(e.message)}</p>`; });
  let was = '';
  return {
    async update() { // someone else may move or finish the file; the player itself is left alone
      if (!item) return;
      const before = item.recording;
      if (!await load()) return;
      const s = JSON.stringify(item);
      if (before && item && !item.recording) draw(); else if (item && s !== was) info();
      was = s;
    },
    destroy() { gone = true; const v = video(); if (v) { v.pause(); v.removeAttribute('src'); v.load(); } },
  };
}
