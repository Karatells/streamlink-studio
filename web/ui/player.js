/* The player of the video page: picture, controls, chat beside or over the picture.
   The timeline is the line of chat activity itself. */
import { $, $$, esc, t, te, ic, solid, fmtClock } from './core.js';
import { openStream } from './stream.js';

const NATIVE = ['mp4', 'm4v', 'webm', 'mov']; // containers browsers can play
const RATES = [1, 1.25, 1.5, 2, 0.5];
const EDGE = 12; // seconds behind the end of a running recording that still count as "live"
const stored = (k, def) => { try { return localStorage.getItem(k) ?? def; } catch { return def; } };
const store = (k, v) => { try { localStorage.setItem(k, v); } catch { /* private window */ } };
const b = (act, label, icon, cls = '', attrs = '') => `<button type="button" class="pl-b ${cls}" data-p="${act}" aria-label="${te(label)}" title="${te(label)}" ${attrs}>${icon}</button>`;

/* opts: item, src (address of the file), chat (HTML, '' = none), start (seconds),
   onTime(), onLength(), onPause(), onCut() */
export function createPlayer(root, opts) {
  let dur = 0, live = !!opts.item.recording, bins = null, line = [], stream = null, gone = false, idle = 0, rate = 0, dragging = false;
  let place = opts.chat ? stored('chatPlace', 'side') : 'off';
  root.innerHTML = `<div class="pl" data-chat="${place}">
    <div class="pl-stage"><video id="v-player" playsinline preload="metadata"></video>
      <span class="pl-live" hidden></span><div class="pl-spin" hidden></div>
      <button type="button" class="pl-big" data-p="play" aria-label="${te('p_play')}">${solid('play', 34)}</button>
      <div class="pl-note" role="status" hidden></div>
      <div class="pl-ctl"><div class="tl">${['rest', 'seen'].map((k) => `<svg class="tl-${k}" viewBox="0 0 1000 100" preserveAspectRatio="none" aria-hidden="true"><path class="tl-a"/><path class="tl-l"/></svg>`).join('')}
          <div class="tl-sel" hidden></div><i class="tl-stem"></i><i class="tl-dot"></i><i class="tl-hov" hidden><span></span></i>
          <input type="range" class="tl-seek" id="t-seek" min="0" max="1" step="0.1" value="0" aria-label="${te('p_seek')}">
          <input type="range" class="tl-cut" id="t-in" min="0" max="1" step="0.1" aria-label="${te('trim_in')}" hidden><input type="range" class="tl-cut" id="t-out" min="0" max="1" step="0.1" aria-label="${te('trim_out')}" hidden></div>
        <div class="pl-row">${b('play', 'p_play', solid('play', 22))}${b('back', 'p_back', ic('back10', 22), 'pl-ten')}${b('fwd', 'p_fwd', ic('fwd10', 22), 'pl-ten')}
          ${b('mute', 'p_mute', ic('vol', 22), 'pl-wide')}<input type="range" class="pl-vol pl-wide" min="0" max="1" step="0.02" aria-label="${te('p_volume')}">
          <span class="pl-time"><span id="t-now">0:00:00</span> / <span id="t-dur">0:00:00</span></span>
          <button type="button" class="pl-b pl-edge" data-p="edge" hidden><i></i><span></span></button><span class="grow"></span>
          ${b('cut', 'rec_trim', ic('cut', 22), 'pl-wide pl-cutb')}${b('rate', 'p_rate', '1×', 'pl-rate')}
          ${opts.chat ? `<span class="pl-menu">${b('menu', 'p_chat', ic('chat', 22), '', 'aria-expanded="false" aria-haspopup="true"')}<span class="pl-pop" hidden>${[['side', 'p_chat_side'], ['over', 'p_chat_over'], ['off', 'p_chat_off']].map(([k, l]) => `<button type="button" data-place="${k}">${te(l)}</button>`).join('')}</span></span>` : ''}
          ${b('wide', 'p_theater', ic('wideView', 22), 'pl-wide')}${b('full', 'p_full', ic('full', 22))}</div></div></div>
    ${opts.chat ? `<aside class="pl-chat" aria-label="${te('v_chat')}"><div class="pl-in"><header><b>${te('v_chat')}</b><button type="button" class="ibtn" data-p="swap"></button><button type="button" class="ibtn" data-place="off" aria-label="${te('p_chat_hide')}" title="${te('p_chat_hide')}">${ic('x', 20)}</button></header>${opts.chat}</div></aside>` : ''}</div>`;
  const pl = $('.pl', root), v = $('video', root), tl = $('.tl', root), seekIn = $('#t-seek', root), vol = $('.pl-vol', root), pop = $('.pl-pop', root);
  const length = () => dur;

  /* ---- timeline */
  const smooth = (src) => { // a bell-shaped average turns the bars into a line
    const w = [0.04, 0.12, 0.21, 0.26, 0.21, 0.12, 0.04], out = src.map((_, i) => w.reduce((a, k, j) => a + k * (src[Math.min(src.length - 1, Math.max(0, i + j - 3))]), 0));
    const max = Math.max(...out, 0.001);
    return out.map((x) => x / max);
  };
  const drawLine = () => {
    const flat = !bins || !bins.some(Boolean);
    tl.classList.toggle('flat', flat);
    line = flat ? [0, 0] : smooth(bins);
    const pts = line.map((y, i) => `${((i / (line.length - 1)) * 1000).toFixed(1)} ${(94 - y * 88).toFixed(1)}`).join(' L');
    $$('.tl-l', tl).forEach((p) => p.setAttribute('d', 'M' + pts));
    $$('.tl-a', tl).forEach((p) => p.setAttribute('d', `M${pts} L1000 100 L0 100 Z`));
    paint();
  };
  const paint = () => {
    const p = dur ? Math.min(1, v.currentTime / dur) : 0, x = p * (line.length - 1), i = Math.min(line.length - 2, Math.floor(x));
    tl.style.setProperty('--p', p * 100 + '%');
    tl.style.setProperty('--y', 94 - (line[i] + (line[i + 1] - line[i]) * (x - i)) * 88 + '%');
    if (!dragging) seekIn.value = v.currentTime;
    seekIn.setAttribute('aria-valuetext', fmtClock(v.currentTime));
    $('#t-now', root).textContent = fmtClock(v.currentTime);
    if (live) {
      const at = dur - v.currentTime < EDGE, e = $('.pl-edge', root);
      e.classList.toggle('on', at);
      $('span', e).textContent = t(at ? 'p_live' : 'p_to_live');
    }
  };
  const setLength = (d, isLive = false) => {
    if (!isFinite(d) || d <= 0) return;
    dur = d; live = isLive;
    $('#t-dur', root).textContent = fmtClock(d);
    for (const el of $$('.tl input', root)) el.max = d;
    $('.pl-edge', root).hidden = $('.pl-live', root).hidden = !live;
    $('.pl-cutb', root).hidden = live;
    if (live) $('.pl-live', root).textContent = `${t('state_rec')} · ${fmtClock(d)}`;
    paint();
    opts.onLength();
  };

  /* ---- source */
  const fail = () => { if (gone) return; $('.pl-spin', root).hidden = true; $('.pl-big', root).hidden = true; $('#v-note').hidden = false; };
  const load = (start, play) => {
    stream?.destroy(); stream = null;
    if (NATIVE.includes(opts.item.ext)) {
      v.src = opts.src;
      if (start) v.addEventListener('loadedmetadata', () => { v.currentTime = Math.min(start, v.duration - 1); }, { once: true });
    } else {
      stream = openStream(v, opts.item.ref, start, { onInfo: (i) => { if (!gone) setLength(i.duration, i.live); }, onFail: fail });
    }
    if (play) v.play().catch(() => {});
  };
  v.addEventListener('loadedmetadata', () => { if (!gone && !stream) setLength(v.duration); v.playbackRate = RATES[rate]; });
  v.addEventListener('error', () => { if (v.getAttribute('src')) fail(); });
  for (const n of ['timeupdate', 'seeked']) v.addEventListener(n, () => { if (gone) return; paint(); opts.onTime(); });
  const spin = (on) => () => { $('.pl-spin', root).hidden = !on; };
  for (const n of ['waiting', 'seeking']) v.addEventListener(n, spin(true));
  for (const n of ['playing', 'seeked', 'canplay']) v.addEventListener(n, spin(false));
  const state = () => {
    const on = !v.paused, x = $('.pl-row [data-p=play]', root);
    x.innerHTML = solid(on ? 'pause' : 'play', 22);
    x.title = t(on ? 'p_pause' : 'p_play'); x.setAttribute('aria-label', x.title);
    $('.pl-big', root).hidden = on || v.currentTime > (opts.start || 0) + 1;
    wake();
  };
  v.addEventListener('play', state);
  v.addEventListener('pause', () => { if (gone) return; state(); opts.onPause(); });

  /* ---- controls */
  const seek = (s, play) => { v.currentTime = Math.max(0, Math.min(dur ? dur - (live ? 4 : 0.05) : s, s)); if (play) v.play().catch(() => {}); };
  const toggle = () => { if (v.paused) v.play().catch(() => {}); else v.pause(); };
  const setPlace = (p) => {
    place = p; pl.dataset.chat = p; store('chatPlace', p);
    const s = $('[data-p=swap]', root), over = p === 'over';
    s.innerHTML = ic(over ? 'side' : 'over', 20); s.title = t(over ? 'p_chat_side' : 'p_chat_over'); s.setAttribute('aria-label', s.title);
    $$('.pl-pop [data-place]', root).forEach((x) => x.setAttribute('aria-pressed', String(x.dataset.place === p)));
    menu(false); opts.onTime(true);
  };
  const menu = (on) => { if (pop) { pop.hidden = !on; $('[data-p=menu]', root).setAttribute('aria-expanded', String(on)); } };
  const sound = () => { $('[data-p=mute]', root).innerHTML = ic(v.muted || !v.volume ? 'mute' : 'vol', 22); vol.value = v.muted ? 0 : v.volume; };
  v.addEventListener('volumechange', () => { sound(); store('volume', v.volume); });
  vol.oninput = () => { v.muted = false; v.volume = +vol.value; };
  const theater = (on) => { document.body.classList.toggle('theater', on); store('theater', on ? '1' : ''); };
  const isFull = () => (document.fullscreenElement || document.webkitFullscreenElement) === pl;
  const full = () => {
    if (isFull()) (document.exitFullscreen || document.webkitExitFullscreen).call(document);
    else if (pl.requestFullscreen) pl.requestFullscreen().catch(() => {});
    else if (pl.webkitRequestFullscreen) pl.webkitRequestFullscreen();
    else v.webkitEnterFullscreen?.(); // iPhone: only the system player
  };
  const onFull = () => { const x = $('[data-p=full]', root); x.innerHTML = ic(isFull() ? 'unfull' : 'full', 22); x.title = t(isFull() ? 'p_unfull' : 'p_full'); x.setAttribute('aria-label', x.title); };
  const leave = () => { if (isFull()) full(); };
  const DO = { play: toggle, back: () => seek(v.currentTime - 10), fwd: () => seek(v.currentTime + 10), mute: () => { v.muted = !v.muted; }, edge: () => seek(dur, true),
    rate: () => { rate = (rate + 1) % RATES.length; v.playbackRate = RATES[rate]; $('.pl-rate', root).textContent = RATES[rate] + '×'; },
    menu: () => menu(pop.hidden), swap: () => setPlace(place === 'over' ? 'side' : 'over'), wide: () => theater(!document.body.classList.contains('theater')), full, cut: () => { leave(); opts.onCut(); } };
  let touch = false;
  pl.addEventListener('pointerdown', (e) => { touch = e.pointerType === 'touch'; });
  pl.addEventListener('click', (e) => {
    const x = e.target.closest('[data-p]'), p = e.target.closest('[data-place]');
    if (x) DO[x.dataset.p](); else if (p) setPlace(p.dataset.place);
    else if (e.target === v) { if (pop && !pop.hidden) menu(false); else if (!touch || v.paused) toggle(); else if (pl.classList.contains('idle')) wake(); else if (!v.paused) pl.classList.add('idle'); }
  });
  v.addEventListener('dblclick', () => { if (!touch) full(); });

  /* the controls hide while the video plays */
  const wake = () => {
    pl.classList.remove('idle');
    clearTimeout(idle);
    idle = setTimeout(() => { if (!v.paused && (!pop || pop.hidden) && !dragging && !tl.matches(':focus-within:has(:focus-visible)')) pl.classList.add('idle'); }, 2800);
  };
  for (const n of ['pointermove', 'focusin']) pl.addEventListener(n, (e) => { if (e.pointerType !== 'touch') wake(); });
  $('.pl-ctl', root).addEventListener('pointerdown', wake);

  seekIn.addEventListener('pointerdown', () => { dragging = true; });
  for (const n of ['pointerup', 'pointercancel', 'change']) seekIn.addEventListener(n, () => { dragging = false; });
  seekIn.oninput = () => { seek(+seekIn.value); wake(); };
  tl.addEventListener('pointermove', (e) => {
    if (e.pointerType === 'touch' && !dragging || !dur) return;
    const r = tl.getBoundingClientRect(), p = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)), h = $('.tl-hov', root);
    h.hidden = false; h.style.left = p * 100 + '%'; $('span', h).textContent = fmtClock(p * dur);
  });
  for (const n of ['pointerleave', 'pointerup']) tl.addEventListener(n, () => { $('.tl-hov', root).hidden = true; });

  const KEYS = { ' ': 'play', k: 'play', ArrowLeft: 'back', ArrowRight: 'fwd', j: 'back', l: 'fwd', m: 'mute', f: 'full', t: 'wide' };
  const onKey = (e) => {
    const el = e.target, field = el.closest?.('input:not(.tl-seek), textarea, select, dialog, [role=tab]');
    if (field || e.ctrlKey || e.metaKey || e.altKey || $('dialog[open]')) return;
    if (e.key === 'Escape') { menu(false); return; }
    if (e.key === ' ' && el.closest?.('button, a')) return;
    const act = KEYS[e.key] || KEYS[e.key.toLowerCase()];
    if (!act) return;
    e.preventDefault(); DO[act](); wake();
  };
  document.addEventListener('keydown', onKey);
  for (const n of ['fullscreenchange', 'webkitfullscreenchange']) document.addEventListener(n, onFull);

  const note = (html, ms = 8000) => {
    const el = $('.pl-note', root);
    el.innerHTML = html; el.hidden = false;
    setTimeout(() => { el.hidden = true; }, ms);
    return el;
  };
  v.volume = Math.min(1, Math.max(0, +stored('volume', 1) || 0));
  if (!v.volume) v.volume = 1;
  theater(stored('theater', '') === '1');
  sound(); drawLine();
  if (opts.chat) setPlace(place);
  $('.pl-edge', root).hidden = $('.pl-live', root).hidden = !live;
  $('.pl-live', root).textContent = t('state_rec');
  $('.pl-cutb', root).hidden = live;
  load(opts.start || 0, false);
  if (opts.start) note(`<span>${esc(t('p_resumed', { time: fmtClock(opts.start) }))}</span><button type="button">${te('p_from_start')}</button>`).querySelector('button').onclick = (e) => { e.target.closest('.pl-note').hidden = true; seek(0, true); };

  return {
    get time() { return v.currentTime; }, get length() { return length(); }, get paused() { return v.paused; }, get live() { return live; },
    watched: () => v.played.length > 0,
    seek, setBins(x) { bins = x; drawLine(); }, setLength: (d) => { if (!dur) setLength(d, live); },
    showChat() { if (opts.chat && place === 'off') setPlace('side'); },
    /* the file has a new address, or the recording became a finished video: go on from the same second */
    move(item, src) { const at = v.currentTime, play = !v.paused; Object.assign(opts, { item, src, start: 0 }); $('#v-note').hidden = true; load(at, play); },
    destroy() {
      gone = true; clearTimeout(idle);
      document.removeEventListener('keydown', onKey);
      for (const n of ['fullscreenchange', 'webkitfullscreenchange']) document.removeEventListener(n, onFull);
      document.body.classList.remove('theater');
      stream?.destroy(); v.pause(); v.removeAttribute('src'); v.load();
    },
  };
}
