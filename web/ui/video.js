/* One page for watching: the player with the chat, moments and cutting below it.
   #/video?ref=<name | saved/path>&tab=chat|mom|cut */
import { $, $$, esc, enc, encPath, t, te, api, toast, guard, ic, duo, solid, emptyBox, btn, link, select, field, pair, fmtSize, fmtWhen, fmtClock, fmtTime, parseTime, platformName, settings, refresh } from './core.js';
import { titleOf, isKept, rel, pickFolder, moveTo, toggleKeep, askDelete, compressDialog, convert, showJobs, report } from './dialogs.js';
import { stateOf, fileUrl } from './library.js';
import { createPlayer } from './player.js';
import { chatText, twitchEmotes } from './text.js';

const BINS = 240;
const opts = { sens: 'normal', mode: 'fast', dest: null }; // remembered between videos; dest null = not chosen yet

export function videoView(_, params) {
  let ref = params.get('ref') || '', tab = params.get('tab');
  let item = null, folders = [], dur = 0, moments = null, gone = false, pl = null;
  let chatEnd = 0, chatBusy = false, chatFmt = '', held = false, chatTop = 0, shown = null, names = null, pin = -1;
  const ids = { map: new Map(), n: 0 }; // message id -> its number in lines // how much of a growing chat file has been read
  let lines = null, chatQ = '', lastChat = '', a = 0, b = 0;
  const off = new Set(); // moments the user switched off
  const root = $('#view');
  root.innerHTML = `<div class="vpage"><button type="button" class="backlink" id="v-back">${ic('back')}${te('nav_library')}</button><div id="v-body"><p class="empty">${te('loading')}</p></div></div>`;
  $('#v-back').onclick = () => { if (history.state?.lib) history.back(); else location.hash = '#/library'; };
  const chatUrl = (fmt, dl) => (isKept(ref) ? `api/files/chat/${fmt}/${encPath(rel(ref))}` : `api/recordings/${enc(ref)}/chat/${fmt}`) + (dl ? '?dl=1' : '');
  const has = (f) => (item.chat || []).includes(f);

  const load = async () => {
    const l = await api('GET', '/library');
    if (gone) return false;
    folders = l.folders;
    let next = l.items.find((i) => i.ref === ref);
    if (!next && item && item.ext === 'ts') { // the recording is over and has become an .mp4
      const stem = (n) => n.replace(/\.[^.]+$/, '');
      next = l.items.find((i) => i.ext === 'mp4' && !i.busy && i.kept === item.kept && i.folder === item.folder && stem(i.name) === stem(item.name));
    }
    if (!next && item) return false; // deleted elsewhere: keep what is on screen
    item = next;
    if (item && item.ref !== ref) { ref = item.ref; address(); pl?.move(item, fileUrl(ref, 'stream')); }
    return true;
  };

  const draw = () => {
    if (!item || !item.media) { $('#v-body').innerHTML = `<div class="card">${emptyBox('film', t('v_missing'), link(t('nav_library'), 'back', '#/library'))}</div>`; return; }
    chatFmt = has('jsonl') ? 'jsonl' : has('txt') ? 'txt' : '';
    const wantChat = tab === 'chat';
    if (!['mom', 'cut'].includes(tab)) tab = has('jsonl') ? 'mom' : 'cut';
    $('#v-body').innerHTML = `<div class="vmain"><div id="v-pl"></div>
        <div class="note" id="v-note" hidden><p>${te('rec_not_native')}</p><div class="row">${item.ext === 'mp4' || item.recording ? '' : btn(t('to_mp4'), 'mp4', 'data-v="mp4"', 'primary')}${link(t('download'), 'down', fileUrl(ref, 'download'), 'download')}</div></div>
        <div class="vinfo" id="v-info"></div>
        <section class="card vtools" aria-label="${te('v_tools')}"><div class="seg" role="tablist">${[['mom', 'v_moments', 'star'], ['cut', 'rec_trim', 'cut']].map(([k, l, i]) => `<button type="button" role="tab" id="tab-${k}" aria-controls="v-tab" data-tab="${k}">${duo(i, 20)}<span>${te(l)}</span></button>`).join('')}</div><div id="v-tab" role="tabpanel"></div></section></div>`;
    info();
    const seen = settings.watch_history ? item.watched : null;
    pl = createPlayer($('#v-pl'), { item, src: fileUrl(ref, 'stream'), start: seen && !seen.done ? seen.pos : 0,
      chat: chatFmt ? `<label class="search">${ic('search')}<input type="search" id="c-q" placeholder="${te('chat_search')}" aria-label="${te('chat_search')}"></label><p class="muted" id="c-n"></p><div class="chat" id="c-list"><p class="empty">${te('loading')}</p></div>${btn(t('chat_now'), 'chat', 'id="c-now" hidden')}` : '',
      onTime: (force) => { if (!gone && pl) { followChat(force); saveSoon(); } },
      onLength: () => { if (!pl) return; dur = pl.length; if (!b || b > dur) b = dur; paintCut(); },
      onPause: () => save(), onCut: () => { tab = 'cut'; address(); drawTab(); $('.vtools').scrollIntoView({ block: 'nearest', behavior: 'smooth' }); } });
    if (wantChat) pl.showChat();
    drawTab(); activity();
    if (chatFmt) {
      $('#c-q').oninput = (e) => { chatQ = e.target.value.trim(); followChat(true); };
      $('#c-list').addEventListener('load', () => { if (!held && !chatQ && shown && pin < 0) toEnd(); }, true); // a picture made a line higher
      $('#c-list').addEventListener('error', (e) => { if (e.target.alt) e.target.replaceWith(e.target.alt); }, true);
      $('#c-list').addEventListener('scroll', (e) => { const x = e.target; if (Math.abs(x.scrollTop - chatTop) > 2) held = x.scrollHeight - x.scrollTop - x.clientHeight > 60; paintNow(); });
      $('#c-now').onclick = () => followChat(true); // reading older messages: do not pull them away
      readChat();
      if (settings.chat_emotes && item.platform === 'twitch') api('GET', `/emotes?ref=${enc(ref)}`).then((r) => { if (gone) return; names = new Map(Object.entries(r.names)); const h = held; shown = null; lastChat = ''; followChat(); held = h; }).catch(() => {});
    }
  };
  const activity = () => { if (has('jsonl')) api('GET', `/activity?ref=${enc(ref)}&bins=${BINS}`).then((r) => { if (gone) return; pl.setLength(r.duration); pl.setBins(r.messages ? r.bins : null); }).catch(() => {}); };

  /* ---- where watching stopped, unless that is switched off */
  let savedAt = Date.now(), savedPos = -1;
  const save = () => {
    if (!settings.watch_history || !pl?.watched() || !pl.length || Math.abs(pl.time - savedPos) < 1) return;
    savedAt = Date.now(); savedPos = pl.time;
    fetch('api/watched', { method: 'PUT', keepalive: true, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ref, pos: pl.time, dur: pl.length }) }).catch(() => {});
  };
  const saveSoon = () => { if (Date.now() - savedAt > 10000 && !pl.paused) save(); };
  const onHide = () => { if (document.hidden) save(); };
  document.addEventListener('visibilitychange', onHide);
  window.addEventListener('pagehide', save);

  const info = () => {
    const [st, cls] = stateOf(item);
    $('#v-info').innerHTML = `<div><h1>${esc(titleOf(item))}</h1><p class="muted">${esc([item.streamer, platformName(item.platform), fmtWhen(item.started), fmtSize(item.size)].filter(Boolean).join(' · '))}</p><p class="vx ${cls}">${esc(st)}</p></div>
      ${(item.chat || []).length ? `<p class="row muted">${te('v_chat_files')} ${item.chat.map((x) => `<a href="${esc(chatUrl(x, true))}" download aria-label="${te('v_dl_chat', { fmt: x })}">.${x}</a>`).join(' ')}</p>` : `<p class="muted">${te(item.platform === 'twitch' ? 'v_no_chat' : 'v_no_chat_platform')}</p>`}
      ${item.recording ? '' : `<div class="row">${btn(t(item.kept ? 'unkeep' : 'keep'), 'pin', 'data-v="keep"', item.kept ? 'kept' : '')}${btn(t('to_folder'), 'folder', 'data-v="mv"')}${link(t('download'), 'down', fileUrl(ref, 'download'), 'download')}${btn(t('rec_compress'), 'zip', 'data-v="zip"')}${btn(t('delete'), 'bin', 'data-v="del"', 'danger')}</div>`}`;
  };

  const seek = (s, play) => pl?.seek(s, play);

  /* ---- chat: replayed along with the video, or searched */
  const parse = (txt, fmt) => {
    const out = [];
    for (const l of txt.split('\n')) {
      if (!l) continue;
      if (fmt === 'jsonl') {
        try { const m = JSON.parse(l); if (m.text !== undefined) out.push({ s: m.offset, n: m.kind === 'event' ? '' : m.name || m.user || '', x: m.text, e: m.emotes, i: m.id, r: m.reply }); } catch { /* cut line */ }
      } else {
        const m = l.match(/^\[(\d+):(\d\d):(\d\d)\] (?:([^:*]{1,60}): )?(.*)$/);
        if (m) out.push({ s: +m[1] * 3600 + +m[2] * 60 + +m[3], n: m[4] || '', x: m[5] });
      }
    }
    return out;
  };
  const hue = (s) => { let h = 0; for (const c of s) h = (h * 31 + c.charCodeAt(0)) % 360; return h; };
  const emotesOf = (l) => (l.e && settings.chat_emotes ? twitchEmotes(l.n ? l.x : l.x.slice(l.x.indexOf(' — ') + 3), l.e) : null);
  const lineOf = (id) => {
    for (; ids.n < lines.length; ids.n++) if (lines[ids.n].i) ids.map.set(lines[ids.n].i, ids.n);
    return ids.map.get(id) ?? -1;
  };
  const paintNow = () => { const b = $('#c-now'); if (b) b.hidden = !!chatQ || (pin < 0 && !held); };
  /* Show the message that was answered; the chat stands still until the user returns to the video. */
  const showLine = (n, end) => {
    const box = $('#c-list');
    if (chatQ) { chatQ = ''; $('#c-q').value = ''; }
    pin = n; shown = null; lastChat = '';
    const from = Math.max(0, n - 60);
    box.innerHTML = lines.slice(from, Math.max(n + 1, Math.min(n + 200, end))).map(row).join('');
    paintNow();
    const el = box.children[n - from];
    el.classList.add('hit');
    box.scrollTop = el.offsetTop - box.offsetTop - box.clientHeight / 3;
    chatTop = box.scrollTop;
    $('button', el).focus({ preventScroll: true });
  };
  const row = (l) => { // an event has the words of the user, with their emotes, after a dash
    const own = emotesOf(l);
    let quote = '', text = l.x;
    if (l.r) {
      const from = lines[lineOf(l.r.id)], theirs = from && emotesOf(from), who = l.r.name || l.r.user || '';
      quote = `<button type="button" class="rep" data-r="${esc(l.r.id)}" title="${te('chat_reply')}">${ic('reply', 14)}<span>@${esc(who)}: ${chatText(l.r.text, (w) => theirs?.get(w) || names?.get(w), false)}</span></button>`;
      const at = text.match(/^@(\S+)\s+/); // the quote says already who is answered
      if (at && [l.r.user, l.r.name].some((n) => n?.toLowerCase() === at[1].toLowerCase())) text = text.slice(at[0].length);
    }
    return `<div data-s="${l.s}" ${l.i ? `data-i="${esc(l.i)}"` : ''}>${quote}<button type="button"><time>${fmtClock(l.s)}</time></button><span>${l.n ? `<b style="--h:${hue(l.n)}">${esc(l.n)}</b> ` : ''}${chatText(text, (w) => own?.get(w) || names?.get(w))}</span></div>`;
  };
  const toEnd = () => { const box = $('#c-list'); box.scrollTop = box.scrollHeight; chatTop = box.scrollTop; };
  const followChat = (force) => {
    const box = $('#c-list');
    if (!box || !lines || !pl || !box.offsetParent) return;
    if (force) pin = -1;
    if (pin >= 0) return;
    const now = pl.time, q = chatQ.toLowerCase();
    let show, from = 0, to = 0;
    if (q) show = lines.filter((l) => l.x.toLowerCase().includes(q) || l.n.toLowerCase().includes(q));
    else if (now < 1) show = lines.slice(0, 200);
    else {
      let lo = 0, hi = lines.length;
      while (lo < hi) { const m = (lo + hi) >> 1; if (lines[m].s <= now) lo = m + 1; else hi = m; }
      to = lo; from = Math.max(0, lo - 120);
      if (!force && shown && to >= shown.to && from < shown.to) { // only add what is new: redrawing would restart moving emotes
        if (to === shown.to) return;
        box.insertAdjacentHTML('beforeend', lines.slice(shown.to, to).map(row).join(''));
        if (held && to - shown.from < 600) from = shown.from; // reading older messages: do not pull them away
        for (let n = from - shown.from; n > 0; n--) box.firstElementChild.remove();
        shown = { from, to };
        if (!held) toEnd();
        return;
      }
      show = lines.slice(from, to);
    }
    const key = q + '|' + show.length + '|' + (show[0]?.s ?? '') + '|' + (show.at(-1)?.s ?? '');
    if (!force && key === lastChat) return;
    lastChat = key;
    shown = to ? { from, to } : null;
    if (force) held = false;
    paintNow();
    const top = box.scrollTop;
    $('#c-n').textContent = q ? t('chat_found', { count: show.length }) : t(now < 1 ? 'chat_start' : 'chat_follow');
    box.innerHTML = show.slice(0, 500).map(row).join('') || `<p class="empty">${te('chat_empty')}</p>`;
    box.scrollTop = held && !q ? top : !q && now >= 1 ? box.scrollHeight : 0;
    chatTop = box.scrollTop;
  };
  /* The file is read once; while the recording runs, only its new end is. */
  const readChat = async () => {
    if (chatBusy || !chatFmt) return;
    chatBusy = true;
    const from = Math.max(0, chatEnd - 1); // one known byte: asking for nothing new would be an error
    try {
      const r = await fetch(chatUrl(chatFmt), { headers: { Range: `bytes=${from}-${from + 16777215}` } });
      if (r.status === 416) { lines ||= []; followChat(); return; }
      if (!r.ok) throw new Error(r.statusText);
      const raw = new Uint8Array(await r.arrayBuffer());
      if (gone) return;
      const upTo = item.recording ? raw.lastIndexOf(10) + 1 : raw.length; // the last line may be half written
      chatEnd = (r.status === 206 ? from : 0) + upTo;
      const more = parse(new window.TextDecoder().decode(raw.subarray(0, upTo)), chatFmt);
      if (!lines || r.status !== 206) { shown = null; ids.map.clear(); ids.n = 0; }
      lines = lines && r.status === 206 ? lines.concat(more) : more;
      followChat();
    } catch (e) { if (!lines && $('#c-list')) $('#c-list').innerHTML = `<p class="empty">${esc(e.message)}</p>`; } finally { chatBusy = false; }
  };
  $('#v-body').addEventListener('click', (e) => {
    const r = e.target.closest('#c-list .rep');
    if (!r) return;
    e.stopImmediatePropagation();
    const n = lineOf(r.dataset.r), end = lines.indexOf(lines.find((x) => x.s > pl.time));
    if (n >= 0) showLine(n, end < 0 ? lines.length : end); else { r.classList.toggle('open'); r.parentElement.scrollIntoView({ block: 'nearest' }); } // written before the recording: only its text is known
  });
  $('#v-body').addEventListener('click', (e) => { const l = !e.target.closest('a') && !String(window.getSelection()) && e.target.closest('#c-list [data-s]'); if (l) { held = false; seek(+l.dataset.s, true); } });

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
    const on = tab === 'cut' && dur > 0 && !item.recording;
    $('.pl').classList.toggle('cutting', on);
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
    $('#x-si').onclick = () => { if (dur) setIn(pl.time); };
    $('#x-so').onclick = () => { if (dur) setOut(pl.time); };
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
    if (item.recording) el.innerHTML = `<p class="empty">${te('v_after')}</p>`;
    else ({ mom: tabMom, cut: tabCut })[tab](el);
    paintCut();
  };
  const address = () => history.replaceState(history.state, '', `#/video?ref=${enc(ref)}&tab=${tab}`);
  const moved = (r) => { // the file has a new address: go on from the same second
    if (!r || r === ref) return;
    save(); ref = r; address();
    pl.move({ ...item, ref }, fileUrl(ref, 'stream'));
  };

  $('#v-body').addEventListener('input', (e) => {
    if (e.target.id === 't-in') { setIn(+e.target.value); seek(a); }
    if (e.target.id === 't-out') { setOut(+e.target.value); seek(b); }
  });
  $('#v-body').addEventListener('click', guard(async (e) => {
    const tb = e.target.closest('[data-tab]'), x = e.target.closest('[data-v]');
    if (tb) { tab = tb.dataset.tab; address(); drawTab(); return; }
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
  let was = '', ticks = 0;
  return {
    async update() { // someone else may move or finish the file; the player goes on
      if (!item) return;
      const before = item.recording, at = ref;
      if (!await load()) return;
      const s = JSON.stringify({ ...item, watched: 0 });
      if (before && !item.recording) { chatEnd = 0; lines = null; info(); drawTab(); activity(); readChat(); } // its chat may have been adjusted
      else if (at !== ref) { info(); drawTab(); activity(); }
      else if (s !== was) info();
      was = s;
      if (item.recording) { readChat(); if (++ticks % 7 === 0) activity(); }
    },
    destroy() { save(); gone = true; document.removeEventListener('visibilitychange', onHide); window.removeEventListener('pagehide', save); pl?.destroy(); },
  };
}
