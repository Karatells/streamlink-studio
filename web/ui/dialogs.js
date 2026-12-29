/* Dialogs used by the library and the video page, and the file operations behind them. */
import { $, $$, esc, enc, t, te, api, toast, guard, duo, btn, select, toggle, pair, openDialog, ask, askName, fmtSize, fmtWhen, settings, refresh } from './core.js';

export const isKept = (ref) => ref.startsWith('saved/');
export const rel = (ref) => ref.slice(6);
export const showJobs = () => ({ label: t('nav_activity'), href: '#/activity' });
export const report = (res, text) => {
  const f = res.failed || [];
  if (f.length) toast((res.done.length ? text + '. ' : '') + t('f_failed', { count: f.length }) + ': ' + f[0].error, true);
  else toast(text);
};

/* What a video is called: the stream title, or the file name once there is none
   (or the user renamed it). Clips and other results say what they are. */
export function titleOf(i) {
  const stem = i.name.replace(/\.[^.]+$/, '');
  if (!i.title) return i.media ? stem : i.name;
  const m = stem.match(/_(?:moment_(\d\d)-(\d\d)-(\d\d)|(trim|merged|compressed))(?:_\d+)?$/);
  if (!m) return i.title;
  return `${i.title} · ${m[1] ? `${t('kind_trim')} ${+m[1]}:${m[2]}:${m[3]}` : t('kind_' + m[4])}`;
}

/* ------------------------------------------------------ folder picker */
export function pickFolder({ title, ok, start = '', exclude = [] }) {
  return new Promise((resolve) => {
    let cur = start, folders = [], res = null;
    const d = openDialog({ title, body: `<div class="picker"></div>${btn(t('f_new_folder'), 'folderPlus', 'data-new')}`, foot: btn(ok, '', 'data-ok', 'primary wide'), onClose: () => resolve(res) });
    const blocked = (p) => exclude.some((x) => p === x || p.startsWith(x + '/'));
    const paint = () => {
      $('.picker', d).innerHTML = [{ path: '', name: t('f_no_folder'), depth: -1 }, ...folders].map((f) =>
        `<button type="button" class="navi" aria-pressed="${f.path === cur}" style="padding-left:${14 + (f.depth + 1) * 20}px" data-p="${esc(f.path)}" ${blocked(f.path) ? 'disabled' : ''}>${duo(f.path ? 'folder' : 'film', 21)}<span>${esc(f.name)}</span></button>`).join('');
    };
    const load = async () => { folders = (await api('GET', '/files/tree')).folders; if (!folders.some((f) => f.path === cur)) cur = ''; paint(); };
    $('.picker', d).onclick = (e) => { const b = e.target.closest('[data-p]'); if (b) { cur = b.dataset.p; paint(); $(`[data-p="${window.CSS.escape(cur)}"]`, d)?.focus(); } };
    $('[data-new]', d).onclick = () => askName(t('f_new_folder'), '', t('f_create'), async (name) => {
      cur = (await api('POST', '/files/mkdir', { path: cur, name })).path; await load();
    });
    $('[data-ok]', d).onclick = () => { res = cur; d.close(); };
    load().catch((e) => { toast(e.message, true); d.close(); });
  });
}

/* ------------------------------------------------------------- moving */
/* Puts any mix of temporary and kept files into a folder of the kept ones. */
export async function moveTo(refs, dest) {
  const temp = refs.filter((r) => !isKept(r)), kept = refs.filter(isKept).map(rel);
  const out = { done: [], failed: [], map: new Map() };
  for (const [list, url, key] of [[temp, '/recordings/save', 'names'], [kept, '/files/move', 'paths']]) {
    if (!list.length) continue;
    const r = await api('POST', url, { [key]: list, dest });
    r.done.forEach((x) => out.map.set(key === 'paths' ? 'saved/' + x.from : x.from, 'saved/' + x.to));
    out.done.push(...r.done); out.failed.push(...r.failed);
  }
  return out;
}
export async function release(refs) { // kept -> temporary
  const r = await api('POST', '/files/restore', { paths: refs.filter(isKept).map(rel) });
  r.map = new Map(r.done.map((x) => ['saved/' + x.from, x.to]));
  return r;
}

/* The "keep" switch of one video, with undo. Returns its new ref. */
export async function toggleKeep(i) {
  const res = i.kept ? await release([i.ref]) : await moveTo([i.ref], '');
  if (res.failed.length) throw new Error(res.failed[0].error);
  const ref = res.map.get(i.ref);
  const undo = async () => { await (i.kept ? moveTo([ref], i.folder) : release([ref])); refresh(); };
  toast(t(!i.kept ? 'keep_on' : settings.retain_auto && settings.retain_days ? 'keep_off_days' : 'keep_off', { days: settings.retain_days }), false, { label: t('undo'), act: undo });
  return ref;
}

/* ----------------------------------------------------------- deleting */
async function deleteRefs(refs, permanent) {
  const out = { done: [], trash: [], failed: [] };
  for (let k = 0; k < refs.length; k += 200) {
    const r = await api('POST', '/library/delete', { refs: refs.slice(k, k + 200), permanent });
    for (const n of ['done', 'trash', 'failed']) out[n].push(...r[n]);
  }
  if (out.failed.length) report(out, t('f_deleted', { count: out.done.length }));
  else if (permanent) toast(t('del_done'));
  else toast(t('del_trashed'), false, { label: t('undo'), act: async () => { report(await api('POST', '/trash/restore', { ids: out.trash }), t('trash_restored')); refresh(); } });
  return out.done;
}
/* items: [{ref, size, name}]. Asks "trash or forever" unless Settings decide it. Resolves to the deleted refs. */
export function askDelete(items, folder) {
  const refs = items.map((i) => i.ref), size = items.reduce((a, i) => a + i.size, 0);
  const mode = settings.delete_mode || 'ask';
  if (mode === 'trash') return deleteRefs(refs, false);
  return new Promise((resolve) => {
    let run = null;
    const title = folder ? t('del_folder', { name: folder }) : items.length > 1 ? t('del_many', { count: items.length }) : t('del_one');
    const hard = size ? t('del_forever_size', { size: fmtSize(size) }) : t('del_forever');
    const d = openDialog({
      title, cls: 'narrow',
      body: `${items.length === 1 && !folder ? `<p class="strong">${esc(items[0].name)}</p>` : ''}${folder ? `<p>${te('del_folder_text')}</p>` : ''}
        <p>${mode === 'purge' ? te('del_forever_text') : te('del_text', { days: settings.trash_days || 3 })}</p>
        <div class="stack">${mode === 'purge' ? '' : btn(t('del_trash'), 'bin', 'data-go="0"', 'primary')}${btn(hard, 'x', 'data-go="1"', 'danger')}${btn(t('cancel'), '', 'data-x', 'ghost')}</div>`,
      onClose: () => resolve(run || []),
    });
    $$('[data-go]', d).forEach((b) => { b.onclick = () => { run = deleteRefs(refs, b.dataset.go === '1').catch((e) => { toast(e.message, true); return []; }); d.close(); }; });
  });
}

/* ------------------------------------------------------------- merging */
export function mergeDialog(items) {
  const list = [...items].sort((a, b) => new Date(a.started) - new Date(b.started));
  const mixed = new Set(list.map((r) => r.ext)).size > 1;
  return new Promise((resolve) => {
    let ok = false;
    const d = openDialog({
      title: t('merge_title', { count: list.length }), onClose: () => resolve(ok),
      body: `<ol class="mlist">${list.map((r) => `<li><span class="strong">${esc(titleOf(r))}</span><small>${esc(fmtWhen(r.started))} · ${fmtSize(r.size)}</small></li>`).join('')}</ol>
        <p>${te('merge_text')}</p>${mixed ? `<p class="note bad">${te('rec_merge_mixed')}</p>` : ''}${new Set(list.map((r) => r.streamer)).size > 1 ? `<p class="note">${te('rec_merge_streamers')}</p>` : ''}
        ${toggle(t('merge_delete'), 'id="mdel"', false, t('merge_delete_hint'))}`,
      foot: btn(t('rec_merge'), 'merge', `data-ok ${mixed ? 'disabled' : ''}`, 'primary wide'),
    });
    $('[data-ok]', d).onclick = guard(async () => {
      await api('POST', '/recordings/merge', { names: list.map((r) => r.ref), delete_sources: $('#mdel', d).checked });
      ok = true; d.close(); toast(t('merge_started'), false, showJobs()); refresh();
    });
  });
}

/* --------------------------------------------------------- compressing */
export const codecs = () => [['h264', t('cmp_h264')], ['h265', t('cmp_h265')]];
export const levels = () => ['balanced', 'light', 'strong'].map((k) => [k, t('cmp_level_' + k)]);
export const heights = () => [[0, t('cmp_height_keep')], ...[1080, 720, 540, 480].map((h) => [h, h + 'p'])];
export function compressDialog(items) {
  return new Promise((resolve) => {
    let ok = false;
    const d = openDialog({
      title: items.length > 1 ? t('cmp_title_n', { count: items.length }) : t('cmp_title'), onClose: () => resolve(ok),
      body: `${pair(select(t('cmp_level'), 'c-l', levels(), settings.compress_level), select(t('cmp_height'), 'c-h', heights(), settings.compress_height))}
        ${select(t('cmp_codec'), 'c-c', codecs(), settings.compress_codec)}${toggle(t('cmp_replace'), 'id="c-r"', true, t('cmp_replace_hint'))}
        <p>${te('cmp_text', { size: fmtSize(items.reduce((a, i) => a + i.size, 0)) })}</p>`,
      foot: btn(t('rec_compress'), 'zip', 'data-ok', 'primary wide'),
    });
    $('[data-ok]', d).onclick = guard(async () => {
      await api('POST', '/recordings/compress', { names: items.map((i) => i.ref), codec: $('#c-c', d).value, level: $('#c-l', d).value, max_height: +$('#c-h', d).value, replace: $('#c-r', d).checked });
      ok = true; d.close(); toast(t('cmp_started', { count: items.length }), false, showJobs()); refresh();
    });
  });
}

export const convert = guard(async (ref) => {
  await (isKept(ref) ? api('POST', '/files/convert', { path: rel(ref) }) : api('POST', `/recordings/${enc(ref)}/convert`));
  toast(t('mp4_started'), false, showJobs()); refresh();
});

/* The extension stays: only the name is edited. */
export const renameDialog = (i) => new Promise((resolve) => {
  const ext = (i.name.match(/\.[^.]+$/) || [''])[0];
  askName(t('f_rename'), i.name.slice(0, i.name.length - ext.length), t('save'), async (n) => { resolve((await api('POST', '/library/rename', { ref: i.ref, name: n + ext })).ref); });
});

/* ------------------------------------------------------------- uploads */
let uploading = false;
export async function upload(files, dest) {
  files = [...files].filter((f) => f.size > 0);
  if (!files.length) return;
  if (uploading) { toast(t('f_upload_busy'), true); return; }
  uploading = true;
  const el = document.createElement('div');
  el.className = 'toast uploadbox';
  $('#toasts').append(el);
  let ok = 0;
  const leave = (e) => { e.preventDefault(); e.returnValue = ''; };
  window.addEventListener('beforeunload', leave);
  for (const [k, f] of files.entries()) {
    el.innerHTML = `<span>${te('f_uploading', { name: f.name, n: k + 1, total: files.length })}</span><div class="bar"><i style="width:0"></i></div>`;
    try {
      await new Promise((resolve, reject) => {
        const x = new window.XMLHttpRequest();
        x.open('POST', `api/files/upload?path=${enc(dest)}&name=${enc(f.name)}`);
        x.upload.onprogress = (e) => { if (e.lengthComputable) $('i', el).style.width = (e.loaded / e.total) * 100 + '%'; };
        x.onload = () => {
          if (x.status === 401) { location.href = 'login.html'; return; }
          if (x.status < 300) { resolve(); return; }
          let m = x.statusText; try { m = JSON.parse(x.responseText).error || m; } catch { /* not JSON */ }
          reject(new Error(f.name + ': ' + m));
        };
        x.onerror = () => reject(new Error(f.name + ': ' + t('net_error')));
        x.send(f);
      });
      ok++;
    } catch (e) { toast(e.message, true); }
  }
  uploading = false;
  window.removeEventListener('beforeunload', leave);
  el.remove();
  if (ok) toast(t('f_uploaded', { count: ok }));
  refresh();
}

export async function deleteForever(ids, size, all) {
  if (!await ask(all ? t('trash_empty_q') : t('del_one'), t('del_forever_text'), size ? t('del_forever_size', { size: fmtSize(size) }) : t('del_forever'))) return;
  const r = await api('POST', '/trash/delete', all ? { all } : { ids });
  report(r, t('trash_freed', { size: fmtSize(r.freed) }));
}
