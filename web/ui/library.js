/* Library: every video in one place. The address holds the place that is open:
   #/library?p=tmp | keep | trash | f:<folder> */
import { $, $$, esc, enc, encPath, t, te, api, toast, guard, ic, duo, solid, emptyBox, btn, link, iconBtn, thumb, hydrateThumbs, fmtSize, fmtWhen, fmtHM, dayLabel, daysLeft, ymd, platformName, fmtClock, state, settings, askName, refresh } from './core.js';
import { titleOf, isKept, rel, report, pickFolder, moveTo, release, toggleKeep, askDelete, mergeDialog, compressDialog, convert, renameDialog, upload, deleteForever } from './dialogs.js';

const PAGE = 60;
const f = { q: '', who: '', sort: 'date_desc', from: '', to: '' }; // kept while the panel is open
let filtersOpen = false;
export const videoUrl = (ref, tab) => `#/video?ref=${enc(ref)}${tab ? `&tab=${tab}` : ''}`;
export const fileUrl = (ref, kind) => (isKept(ref) ? `api/files/${kind}/${encPath(rel(ref))}` : `api/recordings/${enc(ref)}/${kind}`);
const place = (p) => `#/library${p === 'all' ? '' : `?p=${enc(p)}`}`;

/* The watched part of a video, drawn along the lower edge of its picture. */
export const seenBar = (i) => { const w = settings.watch_history && i.watched; return w ? `<span class="seen" role="img" aria-label="${te(w.done ? 'seen_all' : 'seen_to', { time: fmtClock(w.pos) })}"><i style="width:${w.done ? 100 : Math.max(2, Math.min(100, (w.pos / w.dur) * 100)).toFixed(1)}%"></i></span>` : ''; };

export function stateOf(i) { // text + colour of the state line
  if (i.recording) return [t('state_rec'), 'live'];
  if (i.busy) return [t('state_busy'), 'accent'];
  if (i.kept) return [i.folder ? t('state_kept_in', { folder: i.folder.split('/').pop() }) : t('state_kept'), 'accent'];
  if (!i.expires) return [t('state_tmp'), ''];
  const n = daysLeft(i.expires);
  return n <= 1 ? [t('state_soon'), 'warn'] : [t('state_days', { days: n }), n <= 3 ? 'warn' : ''];
}

export function libraryView(_, params) {
  const at = params.get('p') || 'all';
  const folder = at.startsWith('f:') ? at.slice(2) : null;
  let lib = { items: [], folders: [], trash: { count: 0, size: 0 } }, trash = [];
  let open = params.get('open'), picking = false, limit = PAGE, sig = '', loaded = false, drag = null, held = false; // held: a press in progress would be lost if the list were drawn again
  const pick = new Set();
  const root = $('#view');
  root.innerHTML = `<h1 class="ph-only">${te('nav_library')}</h1><div class="lib">
    <aside class="rail" aria-label="${te('lib_places')}"></aside>
    <div class="lib-main"><div class="tools"><label class="search">${ic('search')}<input type="search" id="q" value="${esc(f.q)}" placeholder="${te('lib_search')}" aria-label="${te('lib_search')}"></label>
      <button type="button" class="btn" id="fbtn" aria-expanded="false">${ic('filt')}<span></span></button><button type="button" class="btn" id="pbtn">${ic('check')}<span></span></button></div>
      <div class="filters card" id="filters" hidden></div><div id="fhead"></div><div id="bulk" class="bulk" hidden></div>
      <div id="list"><p class="empty">${te('loading')}</p></div></div>
    <button class="shade" id="shade" aria-label="${te('close')}" hidden></button><section class="detail" id="detail" aria-label="${te('lib_selected')}" hidden></section>
    <input type="file" id="file" multiple hidden></div>`;

  const inPlace = (i, p) => p === 'all' || (p === 'tmp' ? !i.kept : p === 'keep' ? i.kept : i.kept && (i.folder === p.slice(2) || i.folder.startsWith(p.slice(2) + '/')));
  const source = () => (at === 'trash' ? trash : lib.items.filter((i) => inPlace(i, at)));
  const rows = () => {
    const q = f.q.trim().toLowerCase();
    const out = source().filter((i) => (!q || [i.name, i.title, i.streamer, i.folder].some((s) => (s || '').toLowerCase().includes(q))) && (!f.who || i.streamer === f.who)
      && (!f.from || ymd(new Date(i.started)) >= f.from) && (!f.to || ymd(new Date(i.started)) <= f.to));
    const when = (i) => +new Date(at === 'trash' ? i.deleted : i.started);
    const cmp = { date_desc: (a, b) => when(b) - when(a), date_asc: (a, b) => when(a) - when(b), size: (a, b) => b.size - a.size,
      name: (a, b) => titleOf(a).localeCompare(titleOf(b), undefined, { numeric: true, sensitivity: 'base' }) }[f.sort];
    return out.sort((a, b) => (b.recording ? 1 : 0) - (a.recording ? 1 : 0) || cmp(a, b));
  };
  const find = (ref) => source().find((i) => i.ref === ref);
  const picked = () => [...pick].map(find).filter(Boolean);
  const count = (p) => lib.items.filter((i) => inPlace(i, p)).length;

  /* ---- left side */
  const paintRail = () => {
    const navi = (p, label, n, icon = '', depth = 0) => `<a class="navi" href="${place(p)}" ${p === at ? 'aria-current="page"' : ''} data-drop="${esc(p)}" style="--d:${depth}">${icon ? duo(icon, 21) : ''}<span>${esc(label)}</span><small>${n}</small></a>`;
    $('.rail', root).innerHTML = `<nav aria-label="${te('lib_places')}">${navi('all', t('lib_all'), lib.items.length, 'film')}${navi('tmp', t('lib_tmp'), count('tmp'), 'clock')}${navi('keep', t('lib_keep'), count('keep'), 'pin')}${navi('trash', t('lib_trash'), lib.trash.count, 'bin')}
      <h2>${te('lib_folders')}</h2>${lib.folders.map((d) => navi('f:' + d.path, d.name, count('f:' + d.path), 'folder', d.depth)).join('')}
      <button type="button" class="navi act" data-do="mkdir">${ic('folderPlus')}<span>${te('f_new_folder')}</span></button><button type="button" class="navi act" data-do="upload">${ic('up')}<span>${te('f_upload')}</span></button></nav>`;
    const cur = $('[aria-current]', $('.rail', root));
    if (cur && !loaded) cur.scrollIntoView({ inline: 'center', block: 'nearest' });
  };

  const paintHead = () => {
    const h = $('#fhead');
    if (folder !== null) {
      const segs = folder.split('/');
      h.innerHTML = `<div class="fhead"><h2>${segs.map((s, k) => (k < segs.length - 1 ? `<a href="${place('f:' + segs.slice(0, k + 1).join('/'))}">${esc(s)}</a> / ` : esc(s))).join('')}</h2><div class="row">
        ${iconBtn(t('f_rename'), 'edit', 'data-do="ren"')}${iconBtn(t('f_move'), 'folder', 'data-do="mv"')}<a class="ibtn" href="api/files/zip?path=${enc(folder)}" download aria-label="${te('f_zip')}" title="${te('f_zip')}">${ic('down', 20)}</a>${iconBtn(t('del_folder_btn'), 'bin', 'data-do="rmdir"', 'danger')}</div></div>`;
    } else if (at === 'trash') {
      h.innerHTML = `<div class="fhead"><p>${lib.trash.count ? te('trash_info', { days: trashKeep, size: fmtSize(lib.trash.size) }) : te('trash_about', { days: trashKeep })}</p>${lib.trash.count ? btn(t('trash_empty'), 'bin', 'data-do="empty"', 'danger') : ''}</div>`;
    } else h.innerHTML = '';
  };
  let trashKeep = 3;

  const paintFilters = () => {
    const names = [...new Set(source().map((i) => i.streamer).filter(Boolean))].sort((a, b) => a.localeCompare(b));
    if (loaded && f.who && !names.includes(f.who)) f.who = '';
    const box = $('#filters');
    const html = `<div class="chips" role="group" aria-label="${te('col_streamer')}">${['', ...names].map((n) => `<button type="button" class="chip" data-who="${esc(n)}" aria-pressed="${f.who === n}">${esc(n || t('rec_all_streamers'))}</button>`).join('')}</div>
      <div class="pair three"><label class="field"><b>${te('lib_sort')}</b><select id="so" data-free>${['date_desc', 'date_asc', 'name', 'size'].map((k) => `<option value="${k}" ${f.sort === k ? 'selected' : ''}>${te('sort_' + k)}</option>`).join('')}</select></label>
      <label class="field"><b>${te('rec_from')}</b><input type="date" id="df" value="${f.from}" data-free></label><label class="field"><b>${te('rec_to')}</b><input type="date" id="dt" value="${f.to}" data-free></label></div>`;
    if (!box.contains(document.activeElement) || document.activeElement.dataset.who !== undefined) box.innerHTML = html;
    box.hidden = !filtersOpen;
    const n = (f.who ? 1 : 0) + (f.from || f.to ? 1 : 0) + (f.sort !== 'date_desc' ? 1 : 0);
    $('#fbtn').setAttribute('aria-expanded', String(filtersOpen));
    $('#fbtn').classList.toggle('on', n > 0);
    $('#fbtn span').textContent = f.who || (n ? t('lib_filter_n', { n }) : t('lib_filter'));
    $('#pbtn').hidden = at === 'trash';
    $('#pbtn span').textContent = t(picking ? 'lib_done' : 'lib_pick');
  };

  /* ---- the list: cards on wide screens, rows on phones (CSS only) */
  const cardHtml = (i) => {
    const tr = at === 'trash';
    const [st, cls] = tr ? [t('trash_gone', { days: daysLeft(new Date(+new Date(i.deleted) + trashKeep * 864e5)) }), ''] : stateOf(i);
    const can = !picking && !tr && i.media;
    const sel = pick.has(i.ref), name = titleOf(i);
    return `<article class="vid${sel ? ' pk' : ''}${open === i.ref && !picking ? ' on' : ''}" data-ref="${esc(i.ref)}" ${tr || i.recording ? '' : 'draggable="true"'}>
      <div class="vid-m scrub"><button type="button" class="vid-th" data-go tabindex="-1" aria-hidden="true">${i.media && !i.recording ? thumb(i.ref) : `<span class="thumb">${duo(i.recording ? 'rec' : i.dir ? 'folder' : 'file', 38)}</span>`}</button>
        ${picking && !i.recording ? `<span class="tick">${sel ? ic('check', 18) : ''}</span>` : ''}${i.recording ? `<span class="livetag">${te('live_tag')}</span>` : ''}
        ${can ? `<a class="playbtn" href="${videoUrl(i.ref)}" aria-label="${te('watch_x', { name })}">${solid('play', 22)}</a>` : ''}${tr ? '' : seenBar(i)}</div>
      <div class="vid-b"><button type="button" class="vid-t" data-go ${picking ? `aria-pressed="${sel}"` : `aria-expanded="${open === i.ref}"`} title="${esc(i.name)}"><span class="vt">${esc(name)}</span><span class="vs">${esc([i.streamer, i.media && !tr ? fmtHM(i.started) : '', fmtSize(i.size)].filter(Boolean).join(' · '))}</span><span class="vx ${cls}">${esc(st)}</span></button>
        ${i.media && !tr && !picking && !i.recording ? `<button type="button" class="ibtn keep" data-keep aria-pressed="${i.kept}" aria-label="${te(i.kept ? 'unkeep' : 'keep')}" title="${te(i.kept ? 'unkeep' : 'keep')}">${(i.kept ? solid : ic)('pin', 21)}</button>` : ''}</div></article>`;
  };
  const paintList = () => {
    const all = rows();
    const vis = all.slice(0, limit);
    let html = '', key = null;
    const byDay = f.sort.startsWith('date');
    for (const i of vis) {
      const k = byDay ? (i.recording ? t('lib_now') : dayLabel(at === 'trash' ? i.deleted : i.started)) : '';
      if (k !== key) { html += `${key === null ? '' : '</div></section>'}<section>${k ? `<h2 class="day">${esc(k)}</h2>` : ''}<div class="grid">`; key = k; }
      html += cardHtml(i);
    }
    if (vis.length) html += '</div></section>';
    const filtered = f.q || f.who || f.from || f.to;
    const empty = filtered ? t('lib_none') : at === 'trash' ? t('trash_none') : folder !== null ? t('f_empty') : at === 'keep' ? t('lib_keep_none') : t('lib_empty');
    const focus = document.activeElement?.closest?.('.vid')?.dataset.ref, what = document.activeElement?.className;
    $('#list').innerHTML = html || emptyBox(filtered ? 'search' : at === 'trash' ? 'bin' : folder !== null ? 'folder' : at === 'keep' ? 'pin' : 'film', empty, filtered ? btn(t('lib_reset'), 'x', 'data-do="reset"') : '');
    if (vis.length) $('#list').insertAdjacentHTML('beforeend', `<p class="total">${te('rec_total', { count: all.length, size: fmtSize(all.reduce((a, i) => a + i.size, 0)) })}</p>${all.length > vis.length ? btn(t('lib_more'), 'plus', 'data-do="more"', 'wide') : ''}`);
    hydrateThumbs($('#list'));
    if (focus) $$('.vid').find((v) => v.dataset.ref === focus)?.querySelector('.' + (what || 'vid-t').split(' ').pop())?.focus({ preventScroll: true });
  };

  const paintBulk = () => {
    const el = $('#bulk'), items = picked();
    el.hidden = !picking;
    if (!picking) return;
    const media = items.length && items.every((i) => i.media);
    el.innerHTML = `<strong>${items.length ? te('sel_n', { count: items.length, size: fmtSize(items.reduce((a, i) => a + i.size, 0)) }) : te('sel_none')}</strong>
      ${btn(t('rec_select_all'), 'check', 'data-b="all"')}${items.length ? `${items.some((i) => !i.kept) ? btn(t('keep'), 'pin', 'data-b="keep"') : ''}${btn(t('to_folder'), 'folder', 'data-b="mv"')}
      ${media && items.length > 1 ? btn(t('rec_merge'), 'merge', 'data-b="merge"') : ''}${media ? btn(t('rec_compress'), 'zip', 'data-b="zip"') : ''}
      ${items.every((i) => i.kept) ? btn(t('f_zip'), 'down', 'data-b="dl"') + (media ? btn(t('unkeep'), 'undo', 'data-b="rel"') : '') : ''}${btn(t('delete'), 'bin', 'data-b="del"', 'danger')}` : ''}`;
  };

  const paintDetail = () => {
    const el = $('#detail'), i = !picking && open && find(open);
    const was = el.hidden;
    el.hidden = $('#shade').hidden = !i;
    document.documentElement.classList.toggle('sheet', !!i);
    if (!i) { el.innerHTML = ''; return; }
    const tr = at === 'trash', name = titleOf(i);
    const [st, cls] = tr ? [t('trash_gone', { days: daysLeft(new Date(+new Date(i.deleted) + trashKeep * 864e5)) }), ''] : stateOf(i);
    const ch = i.recording && state.channels.find((c) => c.recording_file === i.name);
    const chat = (i.chat || []).length > 0;
    const top = el.scrollTop, act = el.contains(document.activeElement) ? document.activeElement.dataset.d : null;
    el.innerHTML = `<div class="d-x">${iconBtn(t('close'), 'x', 'data-d="close"')}</div>
      <div class="d-m scrub">${i.media && !i.recording ? thumb(i.ref) : `<span class="thumb">${duo(i.recording ? 'rec' : i.dir ? 'folder' : 'file', 52)}</span>`}${tr ? '' : seenBar(i)}${i.media && !tr ? `<a class="playbtn big" href="${videoUrl(i.ref)}" aria-label="${te('rec_play')}">${solid('play', 28)}</a>` : ''}</div>
      <div><h2>${esc(name)}</h2><p class="muted">${esc([i.streamer, platformName(i.platform), fmtWhen(i.started), fmtSize(i.size)].filter(Boolean).join(' · '))}</p>${settings.watch_history && i.watched && !tr ? `<p class="vx accent">${te(i.watched.done ? 'seen_all' : 'seen_to', { time: fmtClock(i.watched.pos) })}</p>` : ''}${name === i.name ? '' : `<p class="fname">${esc(i.name)}</p>`}</div>
      ${tr ? `<p class="vx">${esc(st)}</p><div class="stack">${btn(t('trash_back'), 'undo', 'data-d="back"', 'primary')}${btn(t('del_forever'), 'bin', 'data-d="purge"', 'danger')}</div>`
    : i.recording ? `<p class="vx live">${esc(st)}</p>${ch ? btn(t('rec_stop'), 'stop', `data-d="stop" data-id="${ch.id}"`, 'danger') : ''}`
      : `${i.media ? `<div class="keepbox"><span class="vx ${cls}">${esc(st)}</span>${btn(t(i.kept ? 'unkeep' : 'keep'), 'pin', 'data-d="keep"', i.kept ? '' : 'primary')}</div>
        <div class="acts">${link(t('rec_trim'), 'cut', videoUrl(i.ref, 'cut'))}${(i.chat || []).includes('jsonl') ? link(t('v_moments'), 'star', videoUrl(i.ref, 'mom')) : ''}${chat ? link(t('v_chat'), 'chat', videoUrl(i.ref, 'chat')) : ''}${btn(t('rec_compress'), 'zip', 'data-d="zip"')}${i.ext === 'mp4' ? '' : btn(t('to_mp4'), 'mp4', 'data-d="mp4"')}</div><hr>` : `<p class="vx ${cls}">${esc(st)}</p>`}
        <div class="acts">${link(t('download'), 'down', fileUrl(i.ref, 'download'), 'download')}${btn(t('to_folder'), 'folder', 'data-d="mv"')}${btn(t('f_rename'), 'edit', 'data-d="ren"')}${i.kept ? btn(t('f_copy'), 'copy', 'data-d="cp"') : ''}${btn(t('delete'), 'bin', 'data-d="del"', 'danger')}</div>`}`;
    hydrateThumbs(el);
    el.scrollTop = was ? 0 : top;
    if (act) $(`[data-d="${act}"]`, el)?.focus({ preventScroll: true });
    else if (was && matchMedia('(max-width: 1100px)').matches) $('[data-d=close]', el).focus({ preventScroll: true });
  };
  const paint = () => { paintRail(); paintHead(); paintFilters(); paintList(); paintBulk(); paintDetail(); };

  const load = async () => {
    const [l, tr] = await Promise.all([api('GET', '/library'), at === 'trash' ? api('GET', '/trash') : null]);
    if (!root.contains($('#list'))) return;
    lib = l;
    if (tr) { trash = tr.items.map((i) => ({ ...i, ref: 'trash/' + i.id, ext: '' })); trashKeep = tr.days; }
    if (folder !== null && !l.folders.some((d) => d.path === folder)) { location.replace(place('all')); return; }
    for (const r of [...pick]) if (!find(r)) pick.delete(r);
    const s = JSON.stringify([l.items, l.folders, l.trash, trash, state.active.map((c) => c.id)]);
    if (s !== sig && !drag && !held) { sig = s; loaded = true; paint(); }
  };
  const reload = async () => { sig = ''; await load(); refresh(); };
  const endPick = () => { picking = false; pick.clear(); };
  const setOpen = (ref) => { open = ref; $$('.vid').forEach((v) => { const on = v.dataset.ref === ref; v.classList.toggle('on', on); $('.vid-t', v).setAttribute('aria-expanded', String(on)); }); paintDetail(); };

  /* ---- events */
  $('#q').oninput = (e) => { f.q = e.target.value; limit = PAGE; paintList(); };
  $('#fbtn').onclick = () => { filtersOpen = !filtersOpen; paintFilters(); };
  $('#pbtn').onclick = () => { if (picking) endPick(); else { picking = true; open = null; } paintFilters(); paintList(); paintBulk(); paintDetail(); };
  $('#filters').addEventListener('click', (e) => { const b = e.target.closest('[data-who]'); if (b) { f.who = b.dataset.who; b.focus(); paintFilters(); paintList(); $$('[data-who]').find((x) => x.dataset.who === f.who)?.focus(); } });
  $('#filters').addEventListener('change', (e) => { const k = { so: 'sort', df: 'from', dt: 'to' }[e.target.id]; f[k] = e.target.value; e.target.blur(); paintFilters(); paintList(); });
  $('#shade').onclick = () => setOpen(null);
  const onKey = (e) => { if (e.key === 'Escape' && !$('dialog[open]')) { if (open) setOpen(null); else if (picking) $('#pbtn').click(); } };
  document.addEventListener('keydown', onKey);
  const press = (e) => { held = e.type === 'pointerdown'; };
  const PRESS = ['pointerdown', 'pointerup', 'pointercancel', 'dragend'];
  PRESS.forEach((n) => document.addEventListener(n, press, true));

  $('#list').addEventListener('click', guard(async (e) => {
    const v = e.target.closest('.vid');
    if (!v) return;
    const i = find(v.dataset.ref);
    if (!i) return;
    if (e.target.closest('[data-keep]')) { const ref = await toggleKeep(i); if (open === i.ref) open = ref; await reload(); return; }
    if (!e.target.closest('[data-go]')) return;
    if (!picking) { setOpen(open === i.ref ? null : i.ref); return; }
    if (i.recording) return;
    if (pick.has(i.ref)) pick.delete(i.ref); else pick.add(i.ref);
    paintList(); paintBulk();
  }));

  root.firstElementChild.nextElementSibling.addEventListener('click', guard(async (e) => {
    const b = e.target.closest('[data-do]');
    if (!b) return;
    const base = folder || '';
    switch (b.dataset.do) {
      case 'more': limit += PAGE; paintList(); break;
      case 'reset': Object.assign(f, { q: '', who: '', from: '', to: '' }); $('#q').value = ''; paintFilters(); paintList(); break;
      case 'mkdir': askName(base ? t('f_new_in', { name: base.split('/').pop() }) : t('f_new_folder'), '', t('f_create'), async (name) => { const r = await api('POST', '/files/mkdir', { path: base, name }); location.hash = place('f:' + r.path); }); break;
      case 'upload': $('#file').click(); break;
      case 'ren': askName(t('f_rename'), folder.split('/').pop(), t('save'), async (name) => { const r = await api('POST', '/files/rename', { path: folder, name }); location.replace(place('f:' + r.path)); }); break;
      case 'mv': {
        const dest = await pickFolder({ title: t('f_move_to'), ok: t('f_move_here'), exclude: [folder] });
        if (dest === null) return;
        const r = await api('POST', '/files/move', { paths: [folder], dest });
        if (r.failed.length) throw new Error(r.failed[0].error);
        location.replace(place('f:' + r.done[0].to)); break;
      }
      case 'rmdir': {
        const inside = lib.items.filter((i) => inPlace(i, at));
        const done = await askDelete([{ ref: 'saved/' + folder, name: folder, size: inside.reduce((a, i) => a + i.size, 0) }], folder.split('/').pop());
        if (done.length) location.replace(place('all'));
        break;
      }
      case 'empty': await deleteForever([], lib.trash.size, true); open = null; await reload(); break;
    }
  }));
  $('#file').onchange = (e) => { upload(e.target.files, folder || ''); e.target.value = ''; };

  $('#detail').addEventListener('click', guard(async (e) => {
    const b = e.target.closest('[data-d]'), i = find(open);
    if (!b || !i) return;
    switch (b.dataset.d) {
      case 'close': setOpen(null); return;
      case 'keep': open = await toggleKeep(i); break;
      case 'zip': await compressDialog([i]); break;
      case 'mp4': await convert(i.ref); break;
      case 'ren': renameDialog(i).then((r) => { open = r; reload(); }); return;
      case 'mv': case 'cp': {
        const cp = b.dataset.d === 'cp';
        const dest = await pickFolder({ title: t(cp ? 'f_copy_to' : 'f_move_to'), ok: t(cp ? 'f_copy_here' : 'f_move_here'), start: i.folder || '' });
        if (dest === null) return;
        if (cp) report(await api('POST', '/files/copy', { paths: [rel(i.ref)], dest }), t('f_copied', { count: 1 }));
        else { const r = await moveTo([i.ref], dest); report(r, t('f_moved', { count: r.done.length })); open = r.map.get(i.ref) || open; }
        break;
      }
      case 'del': { const done = await askDelete([{ ref: i.ref, name: titleOf(i), size: i.size }]); if (done.length) open = null; break; }
      case 'stop': await api('POST', `/channels/${b.dataset.id}/stop`); toast(t('rec_stopping')); break;
      case 'back': report(await api('POST', '/trash/restore', { ids: [i.id] }), t('trash_restored')); open = null; break;
      case 'purge': await deleteForever([i.id], i.size); break;
    }
    await reload();
  }));

  $('#bulk').addEventListener('click', guard(async (e) => {
    const b = e.target.closest('[data-b]'), items = picked();
    if (!b) return;
    const refs = items.map((i) => i.ref);
    switch (b.dataset.b) {
      case 'all': rows().filter((i) => !i.recording).forEach((i) => pick.add(i.ref)); paintList(); paintBulk(); return;
      case 'keep': { const r = await moveTo(refs.filter((x) => !isKept(x)), ''); report(r, t('keep_n', { count: r.done.length })); break; }
      case 'rel': { const r = await release(refs); report(r, t('unkeep_n', { count: r.done.length })); break; }
      case 'mv': { const dest = await pickFolder({ title: t('f_move_to'), ok: t('f_move_here'), start: folder || '' }); if (dest === null) return; const r = await moveTo(refs, dest); report(r, t('f_moved', { count: r.done.length })); break; }
      case 'merge': if (!await mergeDialog(items)) return; break;
      case 'zip': if (!await compressDialog(items)) return; break;
      case 'dl': { const a = document.createElement('a'); a.href = 'api/files/zip?' + refs.map((r) => 'path=' + enc(rel(r))).join('&'); a.download = ''; a.hidden = true; document.body.append(a); a.click(); a.remove(); break; }
      case 'del': if (!(await askDelete(items.map((i) => ({ ref: i.ref, name: titleOf(i), size: i.size })))).length) return; break;
    }
    endPick(); await reload();
  }));

  /* ---- drag & drop: videos onto a place on the left, files from the computer anywhere */
  const hasFiles = (e) => [...(e.dataTransfer?.types || [])].includes('Files');
  const target = (e) => { const d = e.target.closest?.('[data-drop]'); return d && !['all', 'trash'].includes(d.dataset.drop) ? d : null; };
  const unmark = () => $$('.dropping').forEach((x) => x.classList.remove('dropping'));
  const box = $('.lib', root);
  box.addEventListener('dragstart', (e) => {
    const v = e.target.closest?.('.vid');
    if (!v) return;
    drag = pick.has(v.dataset.ref) ? [...pick] : [v.dataset.ref];
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData('text/plain', drag.join('\n'));
  });
  box.addEventListener('dragend', () => { drag = null; unmark(); });
  box.addEventListener('dragover', (e) => {
    unmark();
    const tg = target(e);
    if (!(drag ? tg : hasFiles(e) && tg?.dataset.drop !== 'tmp')) return;
    e.preventDefault();
    (tg || $('.lib-main')).classList.add('dropping');
  });
  box.addEventListener('dragleave', (e) => { if (!box.contains(e.relatedTarget)) unmark(); });
  box.addEventListener('drop', guard(async (e) => {
    const tg = target(e), p = tg?.dataset.drop, refs = drag;
    unmark(); drag = null;
    if (!refs && !hasFiles(e)) return;
    e.preventDefault();
    const dest = p?.startsWith('f:') ? p.slice(2) : '';
    if (!refs) { if (p !== 'tmp') upload(e.dataTransfer.files, tg ? dest : folder || ''); return; }
    if (!tg) return;
    const r = p === 'tmp' ? await release(refs) : await moveTo(refs, dest);
    report(r, t(p === 'tmp' ? 'unkeep_n' : 'f_moved', { count: r.done.length }));
    endPick(); await reload();
  }));

  paintFilters();
  load().catch((e) => { $('#list').innerHTML = `<p class="empty">${esc(e.message)}</p>`; });
  return { update: load, destroy() { document.removeEventListener('keydown', onKey); PRESS.forEach((n) => document.removeEventListener(n, press, true)); document.documentElement.classList.remove('sheet'); } };
}
