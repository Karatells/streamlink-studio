/* Signs in with what Telegram says about the person, then opens the panel. */
import { languages, defaultLanguage } from './languages.config.js';

const $ = (s) => document.querySelector(s);
const Tg = window.Tg;
const to = new URLSearchParams(location.search).get('to') || '';
const open = () => location.replace('./' + (to.startsWith('/') ? '#' + to : ''));

async function say(code) {
  const saved = (() => { try { return localStorage.getItem('lang'); } catch { return null; } })();
  const nav = (navigator.language || '').toLowerCase().split('-')[0];
  const lang = [saved, nav].find((l) => languages.some((x) => x.code === l)) || defaultLanguage;
  const load = async (l) => { try { return await (await fetch(`locales/${l}.json`)).json(); } catch { return {}; } };
  const d = { ...await load(defaultLanguage), ...await load(lang) };
  document.documentElement.lang = lang;
  $('#title').textContent = d.tga_no || 'Streamlink Studio';
  $('#text').textContent = d['tga_' + code] || d.tga_app_data || code;
  $('#pass').textContent = d.tga_password || 'Sign in';
  $('#box').hidden = false;
}

(async () => {
  if (!Tg) { say('outside'); return; }
  Tg.start();
  let code = 'network';
  try {
    const r = await fetch('api/telegram/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ data: Tg.data }) });
    if (r.ok) {
      const a = await (await fetch('api/auth/status', { cache: 'no-store' })).json();
      if (a.authenticated) { open(); return; }
      code = 'cookies';
    } else {
      code = (await r.json().catch(() => ({}))).error || 'network';
      // the page was reloaded after a while: the session may still be good
      if (code === 'app_expired' && (await (await fetch('api/auth/status', { cache: 'no-store' })).json()).authenticated) { open(); return; }
    }
  } catch { /* no connection */ }
  say(code);
})();
