#!/usr/bin/env bash
# Streamlink Studio - installer / updater
# https://github.com/Karatells/streamlink-studio
#
#   curl -fsSL https://raw.githubusercontent.com/Karatells/streamlink-studio/main/install.sh | sudo bash
#   ... | sudo bash -s -- --update --channel=stable
#   ... | sudo bash -s -- --install --channel=beta
#
# Options:
#   --install | --update | --configure | --uninstall   action (omit for a menu with questions)
#   --channel=stable|beta|nightly   release channel (default: stable)
#   --listen=all                    who can open the panel: all, localhost, a network device (wg0),
#                                   an IP address, or several: --listen=wg0,localhost
#   --port=8080                     port of the panel
#   --user=NAME --password=SECRET   name and password of the panel
#   --purge                         with --uninstall: also delete data and recordings
#   -h, --help
# --configure changes the address, the port or the password of an installed panel and downloads nothing.
set -euo pipefail

REPO="Karatells/streamlink-studio"
APP="streamlink-studio"
INSTALL_DIR="/opt/${APP}"
DATA_DIR="/var/lib/${APP}"
ENV_FILE="/etc/${APP}.env"
SERVICE="${APP}.service"
SERVICE_FILE="/etc/systemd/system/${SERVICE}"
VENV="${INSTALL_DIR}/venv"
SVC_USER="${APP}"

ACTION=""; CHANNEL=""; LISTEN=""; PORT=""; AUTH_USER=""; AUTH_PASS=""; PURGE=0; QUESTIONS=0

c_red=$'\e[31m'; c_grn=$'\e[32m'; c_ylw=$'\e[33m'; c_off=$'\e[0m'
info() { echo "${c_grn}==>${c_off} $*"; }
warn() { echo "${c_ylw}!!${c_off} $*" >&2; }
die()  { echo "${c_red}ERROR:${c_off} $*" >&2; exit 1; }

usage() { sed -n '2,19p' "$0" 2>/dev/null | sed 's/^# \{0,1\}//' || true; exit 0; }

for arg in "$@"; do
  case "$arg" in
    --install) ACTION=install ;;
    --update) ACTION=update ;;
    --configure) ACTION=configure ;;
    --uninstall) ACTION=uninstall ;;
    --channel=*) CHANNEL="${arg#*=}" ;;
    --listen=*) LISTEN="${arg#*=}"; [ -n "$LISTEN" ] || LISTEN=all ;;
    --port=*) PORT="${arg#*=}" ;;
    --user=*) AUTH_USER="${arg#*=}" ;;
    --password=*) AUTH_PASS="${arg#*=}" ;;
    --purge) PURGE=1 ;;
    -h|--help) usage ;;
    *) die "unknown option: $arg (see --help)" ;;
  esac
done

[ "$(id -u)" -eq 0 ] || die "run as root (use sudo)"
command -v systemctl >/dev/null 2>&1 || die "systemd is required"

# Prompts must work when the script is piped from curl: read from the terminal.
ask() { # ask "question" "default" -> echoes the answer
  local ans=""
  if [ -r /dev/tty ] && [ -w /dev/tty ]; then
    printf '%s ' "$1" >/dev/tty
    read -r ans </dev/tty || true
  fi
  echo "${ans:-$2}"
}
ask_secret() { # the same for a password, which is not shown
  local ans=""
  if [ -r /dev/tty ] && [ -w /dev/tty ]; then
    printf '%s ' "$1" >/dev/tty
    read -rs ans </dev/tty || true
    printf '\n' >/dev/tty
  fi
  echo "$ans"
}

# ------------------------------------------------- address, port, password
get_env() { # the value of a variable in the file of settings
  [ -r "$ENV_FILE" ] || return 0
  grep -E "^$1=" "$ENV_FILE" | tail -1 | cut -d= -f2- | sed 's/^"\(.*\)"$/\1/' || true
}
set_env() { # systemd reads the file: a value with special characters needs quotes
  local v="$2" tmp
  if [[ ! "$v" =~ ^[A-Za-z0-9._:/@%+,=-]*$ ]]; then
    v="${v//\\/\\\\}"; v="${v//\"/\\\"}"; v="${v//\$/\\\$}"; v="${v//\`/\\\`}"; v="\"$v\""
  fi
  tmp="$(mktemp)"
  grep -v "^$1=" "$ENV_FILE" >"$tmp" || true
  printf '%s=%s\n' "$1" "$v" >>"$tmp"
  cat "$tmp" >"$ENV_FILE"; rm -f "$tmp"
}

ipv4_of() { ip -o -4 addr show dev "$1" 2>/dev/null | awk '{sub("/.*","",$4); print $4; exit}' || true; }
is_ip() { [[ "$1" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ || "$1" == *:* ]]; }

check_listen() { # -> "" for every network, otherwise hosts separated by commas
  local h out="" list
  IFS=, read -ra list <<<"$1"
  for h in "${list[@]}"; do
    h="${h// /}"; h="${h#[}"; h="${h%]}"
    case "$h" in
      '') continue ;;
      all|'*'|0.0.0.0|::) return 0 ;;
      localhost) h=127.0.0.1 ;;
    esac
    [[ "$h" =~ ^[A-Za-z0-9._:-]+$ ]] || die "--listen: '$h' is not a network device or an IP address"
    is_ip "$h" || [ -e "/sys/class/net/$h" ] || warn "there is no network device '$h' now - the panel will wait for it"
    [[ "$h" == *:* ]] && h="[$h]"
    out="${out:+$out,}$h"
  done
  [ -n "$out" ] || die "--listen is empty"
  echo "$out"
}
check_port() { [[ "$1" =~ ^[0-9]{1,5}$ ]] && [ "$1" -ge 1 ] && [ "$1" -le 65535 ] || die "the port must be a number from 1 to 65535"; }

# What is in force now: the choice made in the panel counts until STUDIO_ADDR changes.
current_addr() {
  python3 - "${DATA_DIR}/listen.json" "$(get_env STUDIO_ADDR)" <<'PY' 2>/dev/null || get_env STUDIO_ADDR
import json, sys
s = json.load(open(sys.argv[1]))
if s["env"] != sys.argv[2]: sys.exit(1)
print(",".join("[%s]" % h if ":" in h else h for h in s["hosts"] or []) + ":%d" % s["port"])
PY
}

ask_listen() { # the menu of networks; $1 = text of what is set now, if anything
  local names=(all 127.0.0.1) n ip label i pick out="" x list
  {
    echo
    echo "Who can open the panel?"
    [ -n "$1" ] && echo "  0) Leave it as it is: $1"
    echo "  1) Everybody who can reach this server (every network)"
    echo "  2) Only this server itself (for a reverse proxy or an SSH tunnel)"
    if command -v ip >/dev/null 2>&1; then
      while read -r n ip; do
        case "$n" in lo|docker*|br-*|veth*) continue ;; esac
        label=""
        if grep -q 'DEVTYPE=wireguard' "/sys/class/net/$n/uevent" 2>/dev/null; then label=" - WireGuard"
        elif [ -e "/sys/class/net/$n/tun_flags" ]; then label=" - VPN"; fi
        names+=("$n")
        echo "  ${#names[@]}) Only through ${n} (${ip})${label}"
      done < <(ip -o -4 addr show up | awk '{sub("/.*","",$4); if (!s[$2]++) print $2, $4}')
    fi
    echo "  Or type a device or an IP address, for example wg0. Several: 2,3"
  } >/dev/tty
  pick="$(ask "Choose [$([ -n "$1" ] && echo 0 || echo 1)]:" "")"
  [ -n "$1" ] && [ "${pick:-0}" = 0 ] && return 0
  IFS=, read -ra list <<<"${pick:-1}"
  for x in "${list[@]}"; do
    x="${x// /}"
    if [[ "$x" =~ ^[0-9]{1,3}$ ]]; then
      i=$((10#$x - 1))
      [ "$i" -ge 0 ] && [ "$i" -lt "${#names[@]}" ] || die "there is no answer $x"
      x="${names[$i]}"
    fi
    out="${out:+$out,}$x"
  done
  echo "$out"
}

ask_settings() {
  local now="" port name
  if [ -f "$ENV_FILE" ]; then now="$(current_addr)"; [ "${now%:*}" ] || now="every network:${now##*:}"; fi
  [ -n "$LISTEN" ] || LISTEN="$(ask_listen "${now%:*}")"
  port="${now##*:}"; port="${port:-8080}"
  [ -n "$PORT" ] || { PORT="$(ask "Port [${port}]:" "$port")"; check_port "$PORT"; }
  [ -z "$AUTH_USER$AUTH_PASS" ] || return 0
  if [ -n "$(get_env STUDIO_PASS)" ]; then
    AUTH_PASS="$(ask_secret 'New password (empty: keep the old one):')"
  else
    AUTH_PASS="$(ask_secret 'Password for the panel (empty: no sign-in):')"
  fi
  if [ -n "$AUTH_PASS" ]; then
    [ "$AUTH_PASS" = "$(ask_secret 'The same password again:')" ] || die "the passwords differ"
    name="$(get_env STUDIO_USER)"; name="${name:-admin}"
    AUTH_USER="$(ask "Name for signing in [${name}]:" "$name")"
  fi
}

# Versions before v1.4.0 understand only one IP address in STUDIO_ADDR.
addr_for_program() { # hosts, port, program
  local hosts="$1" first ip
  if [ -n "$hosts" ] && ! "$3" -h 2>&1 | grep -q -- '-health'; then
    first="${hosts%%,*}"; ip="$first"
    is_ip "$first" || ip="$(ipv4_of "$first")"
    [ -n "$ip" ] || die "this version of the panel needs an IP address, and '$first' has none now. Turn it on or use --channel=nightly"
    [ "$ip" = "$hosts" ] || warn "this version of the panel listens on one address only: ${ip}"
    hosts="$ip"
  fi
  echo "${hosts}:$2"
}

# Writes what was given by options or answers; the rest of the file stays.
apply_settings() {
  local now hosts port
  case "$AUTH_USER$AUTH_PASS" in *$'\n'*) die "the name and the password must be one line" ;; esac
  if [ -n "$LISTEN$PORT" ]; then
    now="$(current_addr)"; now="${now:-:8080}"
    hosts="${now%:*}"; port="${PORT:-${now##*:}}"
    [ -z "$LISTEN" ] || hosts="$(check_listen "$LISTEN")"
    now="$(addr_for_program "$hosts" "$port" "${INSTALL_DIR}/${APP}")"
    set_env STUDIO_ADDR "$now"
    rm -f "${DATA_DIR}/listen.json" # an address chosen in the panel gives way to this one
  fi
  if [ -n "$AUTH_PASS" ] && [ -z "$AUTH_USER" ] && [ -z "$(get_env STUDIO_USER)" ]; then AUTH_USER=admin; fi
  [ -z "$AUTH_USER" ] || set_env STUDIO_USER "$AUTH_USER"
  [ -z "$AUTH_PASS" ] || set_env STUDIO_PASS "$AUTH_PASS"
  [ -n "$(get_env STUDIO_USER)$(get_env STUDIO_PASS)" ] || warn "The panel has NO password. Set one: install.sh --configure --user=admin --password=..."
}

show_urls() {
  local now hosts port h ip
  now="$(current_addr)"; hosts="${now%:*}"; port="${now##*:}"
  [ -n "$hosts" ] || { ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"; info "The panel: http://${ip:-localhost}:${port}"; return 0; }
  for h in ${hosts//,/ }; do
    case "$h" in
      127.0.0.1|localhost|lo) info "The panel: http://127.0.0.1:${port} (only on this server; from another computer: ssh -L ${port}:127.0.0.1:${port} user@server)" ;;
      *) if is_ip "$h"; then ip="$h"; else ip="$(ipv4_of "$h")"; fi
         if [ -n "$ip" ]; then info "The panel: http://${ip}:${port} (only through this network)"; else info "The panel opens on ${h} as soon as it is on, port ${port}"; fi ;;
    esac
  done
}

write_service() {
  local port cap=""
  port="$(current_addr)"; port="${port##*:}"
  [ "${port:-8080}" -ge 1024 ] || cap="AmbientCapabilities=CAP_NET_BIND_SERVICE"
cat > "$SERVICE_FILE" <<EOF
[Unit]
Description=Streamlink Studio
After=network-online.target
Wants=network-online.target

[Service]
User=${SVC_USER}
Group=${SVC_USER}
EnvironmentFile=${ENV_FILE}
Environment=PATH=${VENV}/bin:/usr/local/bin:/usr/bin:/bin
WorkingDirectory=${DATA_DIR}
ExecStart=${INSTALL_DIR}/${APP}
Restart=always
RestartSec=5
${cap}
# give running recordings time to finish and be remuxed on stop
TimeoutStopSec=60
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=${DATA_DIR} ${INSTALL_DIR}

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
}

[ -z "$PORT" ] || check_port "$PORT"
[ -z "$LISTEN" ] || ( warn() { :; }; check_listen "$LISTEN" >/dev/null )

# ------------------------------------------------------------------ action
if [ -z "$ACTION" ]; then
  if [ ! -r /dev/tty ]; then
    [ -x "${INSTALL_DIR}/${APP}" ] && ACTION=update || ACTION=install
    warn "no terminal available - assuming '${ACTION}'"
  else
    echo "Streamlink Studio"
    echo "  1) Fresh Install"
    echo "  2) Update (keeps database, settings and recordings)"
    echo "  3) Uninstall"
    echo "  4) Change who can open the panel, its port or password"
    QUESTIONS=1
    case "$(ask 'Choose [1-4]:' '')" in
      1) ACTION=install ;; 2) ACTION=update ;; 3) ACTION=uninstall ;; 4) ACTION=configure ;;
      *) die "nothing selected" ;;
    esac
  fi
fi

# --------------------------------------------------------------- uninstall
if [ "$ACTION" = uninstall ]; then
  info "Stopping and removing the service"
  systemctl disable --now "$SERVICE" 2>/dev/null || true
  rm -f "$SERVICE_FILE"; systemctl daemon-reload
  rm -rf "$INSTALL_DIR"
  if [ "$PURGE" -eq 1 ]; then
    rm -rf "$DATA_DIR" "$ENV_FILE"; userdel "$SVC_USER" 2>/dev/null || true
    info "Removed data and recordings"
  else
    info "Kept ${DATA_DIR} and ${ENV_FILE} (use --purge to delete them)"
  fi
  exit 0
fi

if [ "$ACTION" = update ] && [ ! -x "${INSTALL_DIR}/${APP}" ]; then
  warn "Streamlink Studio is not installed yet - doing a fresh install"
  ACTION=install
fi

# --------------------------------------------------------------- configure
if [ "$ACTION" = configure ]; then
  [ -x "${INSTALL_DIR}/${APP}" ] && [ -f "$ENV_FILE" ] || die "Streamlink Studio is not installed yet"
  [ -n "$LISTEN$PORT$AUTH_USER$AUTH_PASS" ] || QUESTIONS=1
  [ "$QUESTIONS" -eq 0 ] || ask_settings
  apply_settings
  write_service
  info "Restarting ${SERVICE} (running recordings go on)"
  systemctl restart "$SERVICE"
  sleep 2
  systemctl is-active --quiet "$SERVICE" || die "the service failed to start. Check: journalctl -u ${SERVICE} -e"
  show_urls
  exit 0
fi

[ "$ACTION" = install ] && [ "$QUESTIONS" -eq 1 ] && [ ! -f "$ENV_FILE" ] && ask_settings

# ----------------------------------------------------------------- channel
# on update, keep the channel the program was installed from (recorded in the env file)
if [ -z "$CHANNEL" ] && [ "$ACTION" = update ] && [ -r "$ENV_FILE" ]; then
  CHANNEL="$(grep -E '^STUDIO_CHANNEL=' "$ENV_FILE" | tail -1 | cut -d= -f2- | tr -d '"' || true)"
  case "$CHANNEL" in stable|beta|nightly) info "Using the installed channel: ${CHANNEL}" ;; *) CHANNEL="" ;; esac
fi
if [ -z "$CHANNEL" ]; then
  if [ -r /dev/tty ]; then
    echo "Release channel:  1) stable   2) beta   3) nightly (main branch)"
    case "$(ask 'Choose [1-3, default 1]:' 1)" in 2) CHANNEL=beta ;; 3) CHANNEL=nightly ;; *) CHANNEL=stable ;; esac
  else
    CHANNEL=stable
  fi
fi
case "$CHANNEL" in stable|beta|nightly) ;; *) die "invalid channel '$CHANNEL' (stable, beta, nightly)" ;; esac

# ------------------------------------------------------------ architecture
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) die "unsupported architecture: $(uname -m) (x86_64 and aarch64 are supported)" ;;
esac
[ "$(uname -s)" = Linux ] || die "Linux only"
info "Action: ${ACTION}, channel: ${CHANNEL}, architecture: ${ARCH}"

# ------------------------------------------------------------ dependencies
pm=""
for p in apt-get dnf yum pacman zypper; do command -v "$p" >/dev/null 2>&1 && { pm="$p"; break; }; done

install_pkgs() {
  case "$pm" in
    apt-get) DEBIAN_FRONTEND=noninteractive apt-get update -qq
             DEBIAN_FRONTEND=noninteractive apt-get install -y -qq curl ca-certificates python3 python3-venv python3-pip ffmpeg ;;
    dnf)     dnf install -y -q curl ca-certificates python3 python3-pip ffmpeg-free || dnf install -y -q curl ca-certificates python3 python3-pip ffmpeg ;;
    yum)     yum install -y -q curl ca-certificates python3 python3-pip ffmpeg ;;
    pacman)  pacman -Sy --noconfirm --needed curl ca-certificates python python-pip ffmpeg ;;
    zypper)  zypper -n install curl ca-certificates python3 python3-pip ffmpeg ;;
    *)       warn "unknown package manager - make sure curl, python3 (with venv/pip) and ffmpeg are installed" ;;
  esac
}
need_deps=0
for b in curl python3 ffmpeg ffprobe; do command -v "$b" >/dev/null 2>&1 || need_deps=1; done
if [ "$need_deps" -eq 1 ]; then info "Installing dependencies (curl, python3, ffmpeg)"; install_pkgs; fi
for b in curl python3 ffmpeg; do command -v "$b" >/dev/null 2>&1 || die "'$b' is missing and could not be installed"; done

info "Installing / updating streamlink in ${VENV}"
mkdir -p "$INSTALL_DIR"
[ -x "${VENV}/bin/pip" ] || python3 -m venv "$VENV" || die "python3 venv failed (install python3-venv)"
"${VENV}/bin/pip" install -q --upgrade pip
"${VENV}/bin/pip" install -q --upgrade streamlink

# --------------------------------------------------------- resolve release
API="https://api.github.com/repos/${REPO}"
ASSET="${APP}_linux_${ARCH}.tar.gz"
case "$CHANNEL" in
  stable)  TAG="$(curl -fsSL "${API}/releases/latest" | python3 -c 'import json,sys; print(json.load(sys.stdin)["tag_name"])')" \
             || die "no stable release found" ;;
  beta)    TAG="$(curl -fsSL "${API}/releases?per_page=30" | python3 -c '
import json,re,sys
best=None
for r in json.load(sys.stdin):
    m=re.match(r"^v?(\d+)\.(\d+)\.(\d+)(?:-(.+))?$", r["tag_name"])
    if r.get("draft") or not m: continue
    # a release sorts above its own pre-releases
    k=(int(m[1]),int(m[2]),int(m[3]),m[4] is None,m[4] or "")
    if best is None or k>best[0]: best=(k,r["tag_name"])
if not best: sys.exit(1)
print(best[1])')" || die "no beta (pre-release) found" ;;
  nightly) TAG="nightly" ;;
esac
URL="https://github.com/${REPO}/releases/download/${TAG}/${ASSET}"
info "Downloading ${TAG}"

TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
curl -fSL --retry 3 -o "${TMP}/${ASSET}" "$URL" || die "download failed: $URL"
if curl -fsSL -o "${TMP}/checksums.txt" "https://github.com/${REPO}/releases/download/${TAG}/checksums.txt" 2>/dev/null; then
  ( cd "$TMP" && grep " ${ASSET}\$" checksums.txt | sha256sum -c - >/dev/null ) || die "checksum mismatch for ${ASSET}"
  info "Checksum OK"
else
  warn "no checksums.txt published for ${TAG} - skipping verification"
fi
tar -xzf "${TMP}/${ASSET}" -C "$TMP"
[ -f "${TMP}/${APP}" ] || die "archive does not contain '${APP}'"
chmod 0755 "${TMP}/${APP}"

# ------------------------------------------------------------ service user
if ! id "$SVC_USER" >/dev/null 2>&1; then
  useradd --system --home-dir "$DATA_DIR" --shell /usr/sbin/nologin "$SVC_USER" 2>/dev/null \
    || useradd -r -d "$DATA_DIR" -s /bin/false "$SVC_USER"
fi
mkdir -p "$DATA_DIR/recordings"
chown -R "${SVC_USER}:${SVC_USER}" "$DATA_DIR"
chmod 0750 "$DATA_DIR"

if [ -n "$LISTEN" ]; then # say it now, while the old version still runs
  ( warn() { :; }; hosts="$(check_listen "$LISTEN")"; addr_for_program "$hosts" 1 "${TMP}/${APP}" >/dev/null )
fi

# ------------------------------------------------------ stop, swap, restart
if systemctl is-active --quiet "$SERVICE" 2>/dev/null; then
  info "Stopping ${SERVICE} (active recordings are finished gracefully)"
  systemctl stop "$SERVICE"
fi
# atomic replacement of the binary; keep the previous one for rollback
[ -f "${INSTALL_DIR}/${APP}" ] && cp -f "${INSTALL_DIR}/${APP}" "${INSTALL_DIR}/${APP}.prev"
install -m 0755 "${TMP}/${APP}" "${INSTALL_DIR}/${APP}.new"
mv -f "${INSTALL_DIR}/${APP}.new" "${INSTALL_DIR}/${APP}"
# the service user owns the install dir (not the venv) so the in-app "Update" button can swap the binary
chown "${SVC_USER}:${SVC_USER}" "$INSTALL_DIR" "${INSTALL_DIR}/${APP}"
[ -f "${INSTALL_DIR}/${APP}.prev" ] && chown "${SVC_USER}:${SVC_USER}" "${INSTALL_DIR}/${APP}.prev"

if [ ! -f "$ENV_FILE" ]; then
  ( umask 077; printf '%s\n' "STUDIO_ADDR=:8080" "STUDIO_DATA=${DATA_DIR}" "STUDIO_RECORDINGS=${DATA_DIR}/recordings" >"$ENV_FILE" )
  chmod 0640 "$ENV_FILE"; chown "root:${SVC_USER}" "$ENV_FILE"
  info "Wrote ${ENV_FILE}"
fi
apply_settings
set_env STUDIO_CHANNEL "$CHANNEL" # used by the update check of the panel

write_service
systemctl enable "$SERVICE" >/dev/null 2>&1
systemctl restart "$SERVICE"

sleep 2
if systemctl is-active --quiet "$SERVICE"; then
  info "Done - Streamlink Studio ${TAG} is running"
  show_urls
  info "Logs: journalctl -u ${SERVICE} -f"
else
  warn "The service failed to start. Check: journalctl -u ${SERVICE} -e"
  journalctl -u "$SERVICE" -n 5 --no-pager -o cat >&2 || true
  if [ -f "${INSTALL_DIR}/${APP}.prev" ] && [ "$ACTION" = update ]; then
    warn "Rolling back to the previous binary"
    mv -f "${INSTALL_DIR}/${APP}.prev" "${INSTALL_DIR}/${APP}"; systemctl restart "$SERVICE" || true
  fi
  exit 1
fi
