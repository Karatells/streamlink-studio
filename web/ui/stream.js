/* Feeds the <video> with files browsers cannot open: .ts (also while it is being
   recorded), .mkv, .flv. The server repacks them, see internal/studio/play.go. */
import { api, enc } from './core.js';

const MS = window.MediaSource || window.ManagedMediaSource; // the second one: iPhone
const AHEAD = 40, BEHIND = 40; // seconds kept in memory around the current moment
const sleep = (ms) => new Promise((r) => { setTimeout(r, ms); });

/* onInfo({duration, live}) comes at the start and while the file grows, onFail() when it cannot be played. */
export function openStream(v, ref, start, { onInfo, onFail }) {
  let ms, sb, info, url = '', run = 0, ctrl = null, dead = false, queue = Promise.resolve(), seekTimer = 0;
  const has = (s) => { const b = v.buffered; for (let i = 0; i < b.length; i++) if (s >= b.start(i) - 0.1 && s < b.end(i)) return true; return false; };
  const end = () => { const b = v.buffered; return b.length ? b.end(b.length - 1) : 0; };
  const ahead = () => (has(v.currentTime) ? end() - v.currentTime : 0);

  /* A SourceBuffer does one thing at a time. */
  const act = (fn) => {
    const next = queue.then(() => new Promise((ok, no) => {
      if (dead || ms.readyState === 'closed') { no(new Error('closed')); return; }
      sb.onupdateend = () => ok();
      sb.onerror = () => no(new Error('media'));
      fn();
      if (!sb.updating) ok();
    }));
    queue = next.catch(() => {});
    return next;
  };
  const drop = (from, to) => (to > from ? act(() => sb.remove(from, to)) : null);
  const append = async (chunk, mine) => {
    while (mine() && !dead) {
      try { await act(() => sb.appendBuffer(chunk)); return; } catch (e) {
        if (e.name !== 'QuotaExceededError') throw e;
        await drop(0, v.currentTime - 5); // the memory is full: wait until more has been watched
        await sleep(1000);
      }
    }
  };

  const pump = async (at, clear) => {
    const my = ++run, mine = () => my === run && !dead;
    ctrl?.abort();
    let stuck = 0;
    try {
      if (clear) { await act(() => { if (ms.readyState === 'open') sb.abort(); }); await drop(0, Infinity); }
      while (mine()) {
        const before = end();
        let idle = false;
        ctrl = new window.AbortController();
        try {
          const r = await fetch(`api/play?ref=${enc(ref)}&from=${Math.max(0, at).toFixed(2)}`, { signal: ctrl.signal });
          if (!r.ok) throw new Error(r.statusText);
          if (!mine()) return;
          await act(() => { if (ms.readyState === 'open') sb.abort(); });
          const body = r.body.getReader();
          for (;;) {
            const { done, value } = await body.read();
            if (!mine()) return;
            if (done) break;
            await append(value, mine);
            if (v.buffered.length && v.currentTime - v.buffered.start(0) > BEHIND * 1.5) await drop(0, v.currentTime - BEHIND);
            for (let n = 0; mine() && ahead() > AHEAD; n++) {
              if (n > 60) { idle = true; break; } // paused for long: let the server stop its ffmpeg
              await sleep(500);
            }
            if (idle) { ctrl.abort(); break; }
          }
        } catch (e) { if (!mine()) return; if (e.message === 'media') throw e; }
        while (idle && mine() && ahead() > AHEAD / 3) await sleep(500);
        if (!mine()) return;
        const e = end();
        if (!idle && !info.live && e >= info.duration - 1.5) { await act(() => { if (ms.readyState === 'open') ms.endOfStream(); }); return; }
        stuck = idle || e > before + 0.2 ? 0 : stuck + 1;
        if (stuck > 8 && !info.live) { if (!v.buffered.length) onFail(); return; }
        if (stuck) await sleep(Math.min(stuck, 5) * 500);
        at = Math.max(e, clear ? at : 0) + stuck * 0.5; // a step on: the next part of the recording begins there
        clear = false;
      }
    } catch { if (mine()) onFail(); }
  };

  /* The picture begins at a key frame and parts have tiny gaps: step over them. */
  const nudge = () => {
    if (dead || !sb || v.seeking && has(v.currentTime) || has(v.currentTime)) return;
    const b = v.buffered;
    for (let i = 0; i < b.length; i++) if (b.start(i) > v.currentTime && b.start(i) - v.currentTime < 12) { v.currentTime = b.start(i) + 0.05; return; }
  };
  const onSeek = () => {
    clearTimeout(seekTimer);
    if (!sb || has(v.currentTime)) return;
    seekTimer = setTimeout(() => { if (!dead && !has(v.currentTime)) pump(v.currentTime, true); }, 150);
  };
  v.addEventListener('seeking', onSeek);
  const tick = setInterval(nudge, 500);

  const look = async () => {
    info = await api('GET', `/play/info?ref=${enc(ref)}`);
    if (dead) return;
    onInfo(info);
    if (sb && info.duration > ms.duration) act(() => { if (ms.readyState === 'open') ms.duration = info.duration; }).catch(() => {});
  };
  const poll = setInterval(() => { if (info?.live && !document.hidden) look().catch(() => {}); }, 4000);

  (async () => {
    await look();
    for (let n = 0; !dead && info.live && !info.mime && n < 10; n++) { await sleep(2000); await look(); } // the recording has only just begun
    if (dead) return;
    if (!MS || !info.mime || !MS.isTypeSupported(info.mime)) { onFail(); return; }
    ms = new MS();
    if (!window.MediaSource) v.disableRemotePlayback = true;
    url = URL.createObjectURL(ms);
    const open = new Promise((r) => { ms.addEventListener('sourceopen', r, { once: true }); });
    v.src = url;
    await open;
    if (dead) return;
    sb = ms.addSourceBuffer(info.mime);
    ms.duration = Math.max(info.duration, 1);
    const at = Math.min(typeof start === 'function' ? start(info) : start, Math.max(0, info.duration - 1));
    if (at > 0) v.currentTime = at;
    pump(at, false);
  })().catch(() => { if (!dead) onFail(); });

  return { destroy() {
    dead = true; run++; ctrl?.abort();
    clearInterval(tick); clearInterval(poll); clearTimeout(seekTimer);
    v.removeEventListener('seeking', onSeek);
    if (url) URL.revokeObjectURL(url);
  } };
}
