/* Activity: jobs in progress on top (only when there are any), the history below. */
import { $, esc, t, te, api, guard, duo, btn, link, heading, emptyBox, bar, ask, fmtSpan, fmtHM, dayLabel, ymd, state, settings, refresh } from './core.js';
import { videoUrl } from './library.js';

const ICON = { stream_live: ['rec', 'live'], stream_ended: ['done', 'ok'], rec_failed: ['warn', 'bad'], auth_error: ['key', 'warn'], job_started: ['zip', 'accent'], job_done: ['done', 'ok'], job_failed: ['warn', 'bad'], disk_low: ['disk', 'warn'], cleanup_done: ['broom', ''], update_available: ['upd', 'accent'] };
const GROUP = { stream_live: 'streams', stream_ended: 'streams', job_started: 'jobs', job_done: 'jobs', job_failed: 'jobs' };
export const EVENTS = Object.keys(ICON);

export function notifText(n) {
  const p = n.params || {};
  if (n.type === 'auth_error') return `${p.channel}: ${t({ patreon: 'pr_patreon', twitch: 'pr_twitch' }[n.platform] || 'pr_auth')}`;
  return t('ntf_' + n.type, { ...p, channel: p.channel || '', kind: p.kind ? t('job_' + p.kind) : '', channel_type: p.channel && n.type === 'update_available' ? t('upd_ch_' + p.channel) : '' })
    + (n.type === 'stream_live' && p.recording ? ', ' + t('ntf_recording_started') : '');
}
export function notifLink(n) {
  switch (n.type) {
    case 'job_started': case 'job_failed': return '#/activity';
    case 'job_done': return '#/library';
    case 'update_available': return '#/settings/updates';
    case 'disk_low': case 'cleanup_done': return '#/settings/storage';
    case 'auth_error': return n.platform === 'patreon' && !settings.has_patreon_session ? '#/settings/accounts' : n.params?.channel_id && state.channels.some((c) => c.id === n.params.channel_id) ? `#/channel/${n.params.channel_id}` : '#/channels';
    default: return '#/channels';
  }
}
const label = (ref) => ref.split('/').pop();
export const running = () => state.jobs.filter((j) => j.status === 'running');

const left = new Map(); // job id -> {p, at} of its first progress: base of the time estimate
function jobHtml(j) {
  let sub = '', cls = '', extra = '';
  if (j.status === 'running') {
    const pct = j.progress >= 0 ? j.progress * 100 : null;
    if (pct !== null && !left.has(j.id)) left.set(j.id, { p: j.progress, at: Date.now() });
    const b = left.get(j.id), done = b && j.progress - b.p;
    const sec = done > 0.01 ? ((Date.now() - b.at) / 1000 / done) * (1 - j.progress) : 0;
    sub = pct === null ? t('job_running') : `${Math.round(pct)}%` + (sec > 0 ? ', ' + t('job_left', { time: fmtSpan(Math.max(60, sec)) }) : '');
    extra = bar(pct, pct === null ? 'run' : '');
  } else if (j.status === 'queued') sub = t('job_queued');
  else if (j.status === 'done') { sub = j.error ? t('job_kept') : t('job_done'); cls = j.error ? '' : 'ok'; } else { sub = t('job_failed', { error: j.error || '' }); cls = 'bad'; }
  return `<div class="job"><strong>${te('job_' + j.type)}: ${esc(label(j.input))}</strong>${extra}<span class="vx ${cls}">${esc(sub)}</span>${j.status === 'done' && !j.error ? `<a class="small" href="${esc(videoUrl(j.output))}">${esc(label(j.output))}</a>` : ''}</div>`;
}

const PAGE = 30; // events shown at once
const ORDER = { running: 0, queued: 1, error: 2, done: 3 };
const watched = new Set(); // jobs seen unfinished: their result stays on screen, the rest is in the history
function shownJobs() {
  state.jobs.forEach((j) => { if (ORDER[j.status] < 2) watched.add(j.id); });
  return state.jobs.filter((j) => watched.has(j.id) || (j.status === 'error' && Date.now() - new Date(j.started) < 864e5))
    .sort((a, b) => ORDER[a.status] - ORDER[b.status] || new Date(a.started) - new Date(b.started));
}

export function activityView() {
  const root = $('#view');
  root.innerHTML = `<h1>${te('nav_activity')}</h1><div class="stack-l"><section class="card" id="a-work" hidden>${heading(['cpu', t('act_jobs')])}<div id="a-jobs" class="jobs"></div></section>
    <section class="card"><div class="fhead">${heading(['bell', t('act_events')])}${btn(t('ntf_clear'), 'bin', 'id="a-clear"', 'ghost')}</div><div class="chips" id="a-f"></div><div id="a-list"></div></section></div>`;
  let items = [], first = null, last = 0, group = 'all', timer = null, sj = '', sn = '', max = PAGE;
  const paintF = () => { $('#a-f').innerHTML = ['all', 'streams', 'jobs', 'system'].map((g) => `<button type="button" class="chip" data-g="${g}" aria-pressed="${g === group}">${te('ntf_group_' + g)}</button>`).join(''); };
  const paint = () => {
    const rows = items.filter((n) => group === 'all' || (GROUP[n.type] || 'system') === group);
    let day = '';
    $('#a-list').innerHTML = rows.slice(0, max).map((n) => {
      const d = ymd(new Date(n.time)), fresh = n.id > first;
      const head = d === day ? '' : `<h3 class="day">${esc(dayLabel(n.time))}</h3>`;
      day = d;
      const [icon, cls] = ICON[n.type] || ['act', ''], to = notifLink(n);
      const act = { auth_error: 'ntf_fix', update_available: 'upd_banner_view', disk_low: 'ntf_free', job_done: 'ntf_watch' }[n.type];
      return `${head}<div class="ev${fresh ? ' new' : ''}"><span class="ev-i ${cls}">${duo(icon, 22)}</span><div class="grow"><span>${esc(notifText(n))}</span><small>${fmtHM(n.time)}${fresh ? ' · ' + te('ntf_new') : ''}</small></div>${act ? link(t(act), { auth_error: 'key', update_available: 'upd', disk_low: 'disk', job_done: 'film' }[n.type], to) : ''}</div>`;
    }).join('') + (rows.length > max ? btn(t('lib_more'), 'plus', 'id="a-more"', 'wide') : '') || emptyBox('bell', t('ntf_none'));
  };
  $('#a-f').onclick = (e) => { const b = e.target.closest('[data-g]'); if (b) { group = b.dataset.g; max = PAGE; paintF(); paint(); $(`[data-g=${group}]`).focus(); } };
  $('#a-list').onclick = (e) => { if (e.target.closest('#a-more')) { max += PAGE; paint(); } };
  $('#a-clear').onclick = guard(async () => { if (await ask(t('ntf_clear_q'), t('ntf_clear_text'), t('ntf_clear'))) { await api('DELETE', '/notifications'); sn = ''; await refresh(); } });
  const update = async () => {
    const jobs = shownJobs(), s = JSON.stringify(jobs);
    $('#a-work').hidden = !jobs.length;
    if (s !== sj) { sj = s; $('#a-jobs').innerHTML = jobs.map(jobHtml).join(''); }
    const d = await api('GET', '/notifications');
    if (!$('#a-list')) return;
    if (first === null) first = d.last_read; // newer than this: shown as new
    last = d.last_read;
    const k = JSON.stringify(d.items);
    if (k !== sn) { sn = k; items = d.items; paint(); }
    $('#a-clear').hidden = !items.length;
    if (!timer && items.some((n) => n.id > last)) timer = setTimeout(() => { timer = null; api('POST', '/notifications/read').catch(() => {}); }, 1500);
  };
  paintF();
  return { update, destroy() { clearTimeout(timer); } };
}
