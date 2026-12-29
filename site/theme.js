/* Loaded before the page is drawn, so that it does not flash in another theme. */
const DARK = ['night', 'graphite', 'forest', 'black'];
function setTheme(name) {
  document.documentElement.dataset.theme = name;
  document.documentElement.dataset.tone = DARK.includes(name) ? 'dark' : 'light';
}
setTheme(matchMedia('(prefers-color-scheme: dark)').matches ? 'night' : 'day');
