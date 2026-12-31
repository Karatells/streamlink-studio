/* The panel inside Telegram (a Mini App). Telegram describes the person and its look in
   the address of tg.html; that is kept for this tab, because the panel is another page.
   Telegram's own script is not used: the panel loads nothing from other sites.
   Protocol: https://docs.telegram-mini-apps.com/platform/methods
   Runs in <head> before theme.js, which takes the brightness from here. */
window.Tg = (() => {
  const KEY = 'tg-app', w = window;
  const read = () => { try { return JSON.parse(sessionStorage.getItem(KEY)); } catch { return null; } };
  const p = new URLSearchParams(location.hash.slice(1));
  let s = read();
  const save = () => { try { sessionStorage.setItem(KEY, JSON.stringify(s)); } catch { /* this page still works */ } };
  const parse = (v) => { try { return JSON.parse(v) || {}; } catch { return {}; } };
  if (p.has('tgWebAppVersion')) {
    s = { data: p.get('tgWebAppData') || '', theme: parse(p.get('tgWebAppThemeParams')) };
    save();
  }
  if (!s) return null;

  const post = (type, data = {}) => {
    try {
      if (w.TelegramWebviewProxy) w.TelegramWebviewProxy.postEvent(type, JSON.stringify(data));
      else if (w.external && 'notify' in w.external) w.external.notify(JSON.stringify({ eventType: type, eventData: data }));
      else if (w.parent !== w) w.parent.postMessage(JSON.stringify({ eventType: type, eventData: data }), 'https://web.telegram.org');
    } catch { /* an old Telegram */ }
  };
  const on = {};
  const receive = (type, data) => (on[type] || []).forEach((f) => f(data || {}));
  const listen = (type, f) => (on[type] ||= []).push(f);
  w.Telegram = { WebView: { receiveEvent: receive } }; // the names under which the apps look for it
  w.TelegramGameProxy = { receiveEvent: receive };
  w.TelegramGameProxy_receiveEvent = receive;
  w.addEventListener('message', (e) => {
    if (e.source !== w.parent || e.origin !== 'https://web.telegram.org') return;
    const m = typeof e.data === 'string' ? parse(e.data) : {};
    if (m.eventType) receive(m.eventType, m.eventData);
  });

  const root = document.documentElement;
  root.classList.add('in-tg');
  listen('theme_changed', (d) => { if (!d.theme_params) return; s.theme = d.theme_params; save(); w.Theme?.refresh(); });
  listen('safe_area_changed', (d) => root.style.setProperty('--tg-bottom', `${Number(d.bottom) || 0}px`));

  return {
    data: s.data,
    post,
    listen,
    dark() {
      const m = /^#(..)(..)(..)$/.exec(s.theme.bg_color || '');
      if (!m) return null;
      const [r, g, b] = m.slice(1).map((x) => parseInt(x, 16));
      return r * 0.299 + g * 0.587 + b * 0.114 < 128;
    },
    start() {
      post('web_app_ready');
      post('web_app_expand');
      post('web_app_setup_swipe_behavior', { allow_vertical_swipe: false }); // scrolling must not close the panel
      post('web_app_request_safe_area');
    },
    // the bars of Telegram get the colours of the page
    paint(top, bottom) {
      post('web_app_set_header_color', { color: top });
      post('web_app_set_background_color', { color: top });
      post('web_app_set_bottom_bar_color', { color: bottom });
    },
    back(visible) { post('web_app_setup_back_button', { is_visible: visible }); },
    open(url) { post('web_app_open_link', { url }); },
  };
})();
