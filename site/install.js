/* Puts the installation command together from the form. Everything stays in the browser. */
(() => {
  const form = document.querySelector('#build'), $ = (id) => document.getElementById(id);
  const SCRIPT = 'https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh';
  const IMAGE = 'ghcr.io/karatells/streamlink-studio';
  const sh = (s) => (/^[\w@%+=:,./-]+$/.test(s) ? s : `'${s.replace(/'/g, `'\\''`)}'`); // for the shell
  const yml = (s) => `'${s.replace(/'/g, "''").replace(/\$/g, '$$$$')}'`; // for docker-compose.yml, where $ begins a variable
  const isV4 = (s) => /^(\d{1,3}\.){3}\d{1,3}$/.test(s) && s.split('.').every((n) => +n < 256);
  const isV6 = (s) => /^[\da-f:]+(:(\d{1,3}\.){3}\d{1,3})?$/i.test(s) && (s.match(/:/g) || []).length > 1;
  const isIP = (s) => isV4(s) || isV6(s);
  const host = (ip) => (isV6(ip) ? `[${ip}]` : ip);

  function newPassword() {
    const abc = 'abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789'; // without letters that look alike
    let s = '';
    while (s.length < 18) for (const n of crypto.getRandomValues(new Uint8Array(32))) if (n < 224 && s.length < 18) s += abc[n % 56];
    form.pass.value = s;
  }

  function problem(f) {
    if (!/^\d{1,5}$/.test(f.port) || +f.port < 1 || +f.port > 65535) return 'The port is a number from 1 to 65535.';
    if (/[\r\n]/.test(f.user + f.pass)) return 'The name and the password must be one line.';
    if (f.pass && !f.user) return 'Enter a name for signing in.';
    if (f.who === 'net') {
      if (!f.net) return f.docker ? 'Enter the IP address that the server has in that network.' : 'Enter the network device or the IP address of the server.';
      if (f.docker && !isIP(f.net)) return 'Docker needs an IP address here, not the name of a device.';
      if (!isIP(f.net) && (!/^[\w.-]{1,15}$/.test(f.net) || /^[\d.]+$/.test(f.net))) return 'This is neither a network device nor an IP address.';
    }
    if (f.docker) {
      if (!/^\d+:\d+$/.test(f.owner)) return 'The owner is two numbers, for example 1000:1000.';
      if (!/^[\w+/-]+$/.test(f.tz)) return 'The time zone looks like Europe/Kyiv.';
      if (!/^(\.{0,2}\/|~\/)/.test(f.folder) || f.folder.includes(':')) return 'The folder begins with / or ./ and has no colon.';
    }
    return '';
  }

  function command(f) {
    if (!f.docker) {
      const a = ['--install', `--channel=${f.version}`];
      if (f.who !== 'all') a.push(`--listen=${f.who === 'local' ? 'localhost' : f.net}`);
      a.push(`--port=${f.port}`);
      if (f.pass) a.push(`--user=${sh(f.user)}`, `--password=${sh(f.pass)}`);
      return `curl -fsSL ${SCRIPT} | sudo bash -s -- ${a.join(' ')}`;
    }
    const image = `${IMAGE}:${f.version === 'stable' ? 'latest' : f.version}`;
    const publish = `${f.who === 'all' ? '' : `${f.who === 'local' ? '127.0.0.1' : host(f.net)}:`}${f.port}:8080`;
    const [uid, gid] = f.owner.split(':');
    const env = [...(f.pass ? [['STUDIO_USER', f.user], ['STUDIO_PASS', f.pass]] : []), ['TZ', f.tz], ['PUID', uid], ['PGID', gid]];
    if (f.how === 'run') {
      const home = f.folder.startsWith('~/'), rel = f.folder.startsWith('.');
      const dir = home ? `~/${sh(`${f.folder.slice(2)}:/data`)}` : rel ? `"$PWD"/${sh(`${f.folder}:/data`)}` : sh(`${f.folder}:/data`);
      return ['docker run -d --name streamlink-studio', '--restart unless-stopped --stop-timeout 60', `-p ${sh(publish)}`, `-v ${dir}`, ...env.map(([k, v]) => `-e ${k}=${sh(v)}`), image].join(' \\\n  ');
    }
    return `mkdir -p streamlink-studio && cd streamlink-studio
cat > docker-compose.yml <<'END_OF_FILE'
services:
  streamlink-studio:
    image: ${image}
    container_name: streamlink-studio
    restart: unless-stopped
    stop_grace_period: 1m
    ports:
      - ${yml(publish)}
    environment:
${env.map(([k, v]) => `      ${k}: ${yml(v)}`).join('\n')}
    volumes:
      - ${yml(`${f.folder}:/data`)}
END_OF_FILE
docker compose up -d`;
  }

  function draw() {
    const d = new FormData(form), f = {};
    for (const k of ['how', 'version', 'who', 'net', 'user', 'pass', 'port', 'folder', 'tz', 'owner']) f[k] = k === 'pass' ? d.get(k) : d.get(k).trim();
    f.docker = f.how !== 'script';
    for (const el of form.querySelectorAll('.dock')) el.hidden = !f.docker;
    $('net-box').hidden = f.who !== 'net';
    $('who-hint').textContent = { all: 'Anyone who can reach the server sees the sign-in page.', net: 'The panel opens only for those who are in that network, for example connected to your WireGuard.', local: 'For a reverse proxy on the same server, or for an SSH tunnel.' }[f.who];
    $('net-label').textContent = f.docker ? 'IP address of the server in that network' : 'Network device or IP address of the server';
    form.net.placeholder = f.docker ? '10.8.0.1' : 'wg0';
    $('net-hint').textContent = `The command “ip -brief address” on the server shows ${f.docker ? 'its addresses' : 'them'}.${f.docker ? ' The network has to be on when the container starts.' : ''}`;
    const bad = problem(f), note = $('out-note');
    $('out-copy').disabled = !!bad;
    note.classList.toggle('bad', !!bad || !f.pass);
    if (bad) { note.textContent = bad; return; }
    $('out').textContent = command(f);
    const at = f.who === 'local' ? '127.0.0.1' : f.who === 'net' && isIP(f.net) ? host(f.net) : f.who === 'net' ? `<address of ${f.net}>` : '<server address>';
    note.textContent = f.pass ? `Keep the password, then open http://${at}:${f.port}` : `Without a password anyone ${f.who === 'all' ? 'who can reach the server' : 'in that network'} controls the panel. It will be at http://${at}:${f.port}`;
  }

  $('new-pass').addEventListener('click', () => { newPassword(); draw(); });
  form.addEventListener('input', draw);
  form.addEventListener('submit', (e) => e.preventDefault());
  form.reset();
  newPassword();
  try { form.tz.value = Intl.DateTimeFormat().resolvedOptions().timeZone || form.tz.value; } catch { /* stays UTC */ }
  draw();
})();
