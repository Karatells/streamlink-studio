/* Themes. Runs in <head> before the first paint (no flash) on the panel and on the
   login page; the colours are in style.css. The choice belongs to this browser:
   theme = a name from the lists or 'auto', theme-dark / theme-light = what 'auto' uses. */
window.Theme = (() => {
  const dark = ['night', 'graphite', 'forest', 'black'], light = ['day', 'paper', 'mint', 'sky'];
  const system = matchMedia('(prefers-color-scheme: dark)');
  const get = (k) => { try { return localStorage.getItem(k); } catch { return null; } };
  const known = (list, v) => (list.includes(v) ? v : list[0]);
  const kind = (name) => (light.includes(name) ? 'light' : 'dark');
  const pick = (k) => known(k === 'light' ? light : dark, get('theme-' + k));
  const auto = () => get('theme') === 'auto';
  const current = () => {
    const v = get('theme');
    if (v === 'auto') return pick(system.matches ? 'dark' : 'light');
    return v === 'light' ? light[0] : known([...dark, ...light], v); // 'dark' and 'light' come from version 1.0
  };
  const apply = () => {
    const root = document.documentElement;
    root.dataset.theme = current();
    const mt = document.querySelector('meta[name=theme-color]');
    if (mt) mt.content = getComputedStyle(root).getPropertyValue(mt.dataset.from || '--panel').trim();
  };
  const choose = (name) => {
    localStorage.setItem('theme-' + kind(name), name);
    if (!auto()) localStorage.setItem('theme', name);
    apply();
  };
  const setAuto = (on) => {
    const now = current();
    localStorage.setItem('theme-' + kind(now), now);
    localStorage.setItem('theme', on ? 'auto' : now);
    apply();
  };
  system.addEventListener('change', apply);
  addEventListener('storage', (e) => { if (!e.key || e.key.startsWith('theme')) apply(); }); // changed in another tab
  apply();
  return { dark, light, kind, pick, auto, current, choose, setAuto };
})();
