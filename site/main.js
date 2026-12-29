/* Copy buttons */
for (const b of document.querySelectorAll('[data-copy]')) {
  b.addEventListener('click', async () => {
    const code = b.parentElement.querySelector('code');
    let text = 'Copied';
    try { await navigator.clipboard.writeText(code.textContent); } catch {
      getSelection().selectAllChildren(code);
      text = 'Selected';
    }
    b.textContent = text;
    setTimeout(() => { b.textContent = 'Copy'; }, 1800);
  });
}

/* Themes */
for (const r of document.querySelectorAll('[name=theme]')) {
  r.checked = r.value === document.documentElement.dataset.theme;
  r.addEventListener('change', () => setTheme(r.value));
}

/* The evening: the bars are the chat, the time follows the step in view */
const START = 1200, END = 1410, COUNT = 70;
const strip = document.querySelector('.strip'), box = strip.querySelector('.bars');
const clock = strip.querySelector('.clock'), state = strip.querySelector('.state');
for (let i = 0; i < COUNT; i++) {
  const at = START + (END - START) * i / (COUNT - 1);
  const h = 16 + 9 * Math.sin(i * 1.7) + 7 * Math.sin(i * 0.6) + 76 * Math.exp(-(((at - 1360) / 5) ** 2));
  const bar = document.createElement('i');
  bar.style.height = Math.max(8, Math.min(100, h)) + '%';
  box.append(bar);
}
const bars = [...box.children], steps = [...document.querySelectorAll('.step[data-at]')];
function draw() {
  const line = strip.getBoundingClientRect().bottom + 140; // the heading being read
  const tops = steps.map((s) => s.getBoundingClientRect().top), at = steps.map((s) => +s.dataset.at);
  let now = START;
  for (let i = 0; i < steps.length; i++) {
    if (tops[i] > line) break;
    const next = tops[i + 1];
    now = next === undefined ? END : at[i] + (at[i + 1] - at[i]) * Math.max(0, 1 - (next - line) / 160);
  }
  now = Math.round(now);
  clock.textContent = String(Math.floor(now / 60)).padStart(2, '0') + ':' + String(now % 60).padStart(2, '0');
  state.textContent = now >= END ? 'In the library' : 'Recording bob';
  strip.classList.toggle('over', now >= END);
  bars.forEach((b, i) => b.classList.toggle('on', START + (END - START) * i / (COUNT - 1) <= now));
}
let queued = false;
const ask = () => { if (!queued) { queued = true; requestAnimationFrame(() => { queued = false; draw(); }); } };
addEventListener('scroll', ask, { passive: true });
addEventListener('resize', ask);
draw();
