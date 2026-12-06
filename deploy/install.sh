#!/usr/bin/env bash
# Stranos installer. Idempotent: safe to run again to upgrade or repair.
#
# Usage:
#   sudo ./deploy/install.sh [flags]
#
# Flags:
#   --yes                  non-interactive (all required values must be flags/env)
#   --skip-dns-check       skip dashboard/wildcard DNS verification
#   --no-ufw               do not modify the firewall
#   --listen-addr ADDR     control plane bind address (default: 127.0.0.1:8080)
#   --skip-mariadb-tuning  keep an existing MariaDB configuration untouched
#   --version vX.Y.Z       release version to download (default: local binaries if present)
#   --arch amd64|arm64     target architecture (default: host)
#   --dashboard-domain FQDN
#   --apps-domain FQDN
#   --acme-email EMAIL
#   --tls-mode MODE        on_demand (default, no DNS token) or dns
#   --dns-provider NAME    caddy dns provider module suffix (default: cloudflare)
#   --dns-api-token TOKEN  only for --tls-mode dns
#   --workflow-repo OWNER/REPO
#   --admin-login LOGIN    comma separated GitHub logins
#   --setup-token TOKEN    one-time bootstrap token for /setup (default: random)
#
# GitHub App credentials are optional. When omitted, open /setup after install
# and use the one-click manifest flow. The legacy flags remain for automation.
#   --github-app-id ID
#   --github-app-slug SLUG
#   --github-client-id ID
#   --github-client-secret SECRET
#   --github-webhook-secret SECRET
#   --github-private-key PATH
set -euo pipefail

BASE_URL="${STRANOS_BASE_URL:-https://github.com/ClayzaAubert/stranos/releases/download}"
YES=0
SKIP_DNS=0
NO_UFW=0
SKIP_MARIADB_TUNING=0
LISTEN_ADDR="${LISTEN_ADDR:-127.0.0.1:8080}"
VERSION=""
ARCH=""
DASHBOARD_DOMAIN="${DASHBOARD_DOMAIN:-}"
APPS_DOMAIN="${APPS_DOMAIN:-}"
ACME_EMAIL="${ACME_EMAIL:-}"
TLS_MODE="${TLS_MODE:-}"
DNS_PROVIDER="${DNS_PROVIDER:-}"
DNS_API_TOKEN="${DNS_API_TOKEN:-}"
WORKFLOW_REPO="${WORKFLOW_REPO:-}"
ADMIN_LOGINS="${ALLOWED_GITHUB_LOGINS:-}"
SETUP_TOKEN="${SETUP_TOKEN:-}"
GITHUB_APP_ID="${GITHUB_APP_ID:-}"
GITHUB_APP_SLUG="${GITHUB_APP_SLUG:-}"
GITHUB_CLIENT_ID="${GITHUB_CLIENT_ID:-}"
GITHUB_CLIENT_SECRET="${GITHUB_CLIENT_SECRET:-}"
GITHUB_WEBHOOK_SECRET="${GITHUB_WEBHOOK_SECRET:-}"
GITHUB_PRIVATE_KEY="${GITHUB_PRIVATE_KEY_PATH:-}"

log()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m warn:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }
usage() {
  cat <<'USAGE'
Stranos installer. Idempotent: safe to run again to upgrade or repair.

Usage:
  sudo ./deploy/install.sh [flags]
  curl -fsSL https://raw.githubusercontent.com/ClayzaAubert/stranos/v1.2.3/deploy/install.sh \
    | sudo STRANOS_REF=v1.2.3 bash -s -- [flags]

Flags:
  --yes                  non-interactive (all required values must be flags/env)
  --skip-dns-check       skip dashboard/wildcard DNS verification
  --no-ufw               do not modify the firewall
  --listen-addr ADDR     control plane bind address (default: 127.0.0.1:8080)
  --skip-mariadb-tuning  keep an existing MariaDB configuration untouched
  --version vX.Y.Z       release version to download (default: local binaries if present)
  --arch amd64|arm64     target architecture (default: host)
  --dashboard-domain FQDN
  --apps-domain FQDN
  --acme-email EMAIL
  --tls-mode MODE        on_demand (default) or dns
  --dns-provider NAME    caddy dns provider module suffix (default: cloudflare)
  --dns-api-token TOKEN  only for --tls-mode dns
  --workflow-repo OWNER/REPO
  --admin-login LOGIN    comma separated GitHub logins
  --setup-token TOKEN    one-time bootstrap token for /setup (default: random)

GitHub App credentials are optional; create the app from /setup after install.
Legacy flags (--github-app-id, --github-app-slug, --github-client-id,
--github-client-secret, --github-webhook-secret, --github-private-key) still work.
USAGE
}


while [ $# -gt 0 ]; do
  case "$1" in
    --yes) YES=1 ;;
    --skip-dns-check) SKIP_DNS=1 ;;
    --no-ufw) NO_UFW=1 ;;
    --listen-addr) LISTEN_ADDR="${2:?}"; shift ;;
    --skip-mariadb-tuning) SKIP_MARIADB_TUNING=1 ;;
    --version) VERSION="${2:?}"; shift ;;
    --arch) ARCH="${2:?}"; shift ;;
    --dashboard-domain) DASHBOARD_DOMAIN="${2:?}"; shift ;;
    --apps-domain) APPS_DOMAIN="${2:?}"; shift ;;
    --acme-email) ACME_EMAIL="${2:?}"; shift ;;
    --tls-mode) TLS_MODE="${2:?}"; shift ;;
    --dns-provider) DNS_PROVIDER="${2:?}"; shift ;;
    --dns-api-token) DNS_API_TOKEN="${2:?}"; shift ;;
    --workflow-repo) WORKFLOW_REPO="${2:?}"; shift ;;
    --admin-login) ADMIN_LOGINS="${2:?}"; shift ;;
    --setup-token) SETUP_TOKEN="${2:?}"; shift ;;
    --github-app-id) GITHUB_APP_ID="${2:?}"; shift ;;
    --github-app-slug) GITHUB_APP_SLUG="${2:?}"; shift ;;
    --github-client-id) GITHUB_CLIENT_ID="${2:?}"; shift ;;
    --github-client-secret) GITHUB_CLIENT_SECRET="${2:?}"; shift ;;
    --github-webhook-secret) GITHUB_WEBHOOK_SECRET="${2:?}"; shift ;;
    --github-private-key) GITHUB_PRIVATE_KEY="${2:?}"; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "unknown flag: $1" ;;
  esac
  shift
done

[ "$(id -u)" -eq 0 ] || die "run as root"
command -v systemctl >/dev/null || die "systemd required"
[ -d /run/systemd/system ] || die "systemd is not running"

check_port() {
  command -v ss >/dev/null || return 0
  local out
  out=$(ss -ltnpH "sport = :$1" 2>/dev/null || true)
  [ -z "$out" ] && return 0
  case "$out" in *caddy*) return 0 ;; esac
  warn "port $1 is already in use: $(printf '%s' "$out" | head -n1)"
}
check_port 80
check_port 443

# When this script is piped from curl it has no local deploy/ directory. Fetch
# the files it needs from the tagged source tree, then continue.
SCRIPT_DIR=$(dirname -- "$0" 2>/dev/null || echo .)
SCRIPT_DIR=$(cd -- "$SCRIPT_DIR" 2>/dev/null && pwd || true)
if [ -f "$SCRIPT_DIR/deploy/Caddyfile.tmpl" ]; then
  SRC="$SCRIPT_DIR"
elif [ -f "$SCRIPT_DIR/Caddyfile.tmpl" ]; then
  SRC=$(dirname "$SCRIPT_DIR")
else
  SRC=$(mktemp -d)
  STRANOS_REF="${STRANOS_REF:-${VERSION:-main}}"
  RAW_BASE="${STRANOS_RAW_BASE:-https://raw.githubusercontent.com/ClayzaAubert/stranos/$STRANOS_REF}"
  log "downloading deployment files from $RAW_BASE"
  for f in deploy/Caddyfile.tmpl deploy/stranos.service deploy/stranos-agent.service \
           deploy/caddy.service deploy/build-caddy.sh deploy/99-stranos.cnf \
           deploy/stranos-backup.sh deploy/stranos-backup.service \
           deploy/stranos-backup.timer deploy/nftables.conf; do
    mkdir -p "$SRC/$(dirname "$f")"
    curl -fsSL "$RAW_BASE/$f" -o "$SRC/$f" || die "download failed: $RAW_BASE/$f"
  done
fi

if [ -r /etc/os-release ]; then
  . /etc/os-release
  case "${ID:-}" in
    ubuntu|debian) ;;
    *) warn "untested distribution: ${ID:-unknown}" ;;
  esac
fi

if [ -z "$ARCH" ]; then
  case "$(uname -m)" in
    x86_64|amd64) ARCH=amd64 ;;
    aarch64|arm64) ARCH=arm64 ;;
    *) die "unsupported architecture: $(uname -m)" ;;
  esac
fi
case "$ARCH" in amd64|arm64) ;; *) die "--arch must be amd64 or arm64" ;; esac

TOTAL_MB=$(awk '/MemTotal/ {print int($2/1024)}' /proc/meminfo)
[ "$TOTAL_MB" -ge 900 ] || warn "less than 1 GB RAM detected (${TOTAL_MB} MB)"

ENV_FILE=/etc/stranos/stranos.env
if [ -f "$ENV_FILE" ]; then
  env_get() { sed -n "s|^$1=||p" "$ENV_FILE" | head -n1; }
  DASHBOARD_DOMAIN="${DASHBOARD_DOMAIN:-$(env_get DASHBOARD_DOMAIN)}"
  APPS_DOMAIN="${APPS_DOMAIN:-$(env_get APPS_DOMAIN)}"
  ACME_EMAIL="${ACME_EMAIL:-$(env_get ACME_EMAIL)}"
  TLS_MODE="${TLS_MODE:-$(env_get TLS_MODE)}"
  DNS_PROVIDER="${DNS_PROVIDER:-$(env_get DNS_PROVIDER)}"
  DNS_API_TOKEN="${DNS_API_TOKEN:-$(env_get DNS_API_TOKEN)}"
  WORKFLOW_REPO="${WORKFLOW_REPO:-$(env_get WORKFLOW_REPO)}"
  ADMIN_LOGINS="${ADMIN_LOGINS:-$(env_get ALLOWED_GITHUB_LOGINS)}"
  SETUP_TOKEN="${SETUP_TOKEN:-$(env_get SETUP_TOKEN)}"
  GITHUB_APP_ID="${GITHUB_APP_ID:-$(env_get GITHUB_APP_ID)}"
  GITHUB_APP_SLUG="${GITHUB_APP_SLUG:-$(env_get GITHUB_APP_SLUG)}"
  GITHUB_CLIENT_ID="${GITHUB_CLIENT_ID:-$(env_get GITHUB_CLIENT_ID)}"
  GITHUB_CLIENT_SECRET="${GITHUB_CLIENT_SECRET:-$(env_get GITHUB_CLIENT_SECRET)}"
  GITHUB_WEBHOOK_SECRET="${GITHUB_WEBHOOK_SECRET:-$(env_get GITHUB_WEBHOOK_SECRET)}"
  GITHUB_PRIVATE_KEY="${GITHUB_PRIVATE_KEY:-$(env_get GITHUB_PRIVATE_KEY_PATH)}"
  DB_PASSWORD="${DB_PASSWORD:-$(sed -n 's|^DB_DSN=stranos:\([^@]*\)@.*|\1|p' "$ENV_FILE" | head -n1)}"
  SESSION_SECRET="${SESSION_SECRET:-$(env_get SESSION_SECRET)}"
  ENCRYPTION_KEY="${ENCRYPTION_KEY:-$(env_get ENCRYPTION_KEY)}"
fi
if [ -z "$GITHUB_PRIVATE_KEY" ] && [ -f /etc/stranos/github-app.pem ]; then
  GITHUB_PRIVATE_KEY=/etc/stranos/github-app.pem
fi
if [ -z "$TLS_MODE" ]; then
  if [ -n "$DNS_API_TOKEN" ]; then TLS_MODE=dns; else TLS_MODE=on_demand; fi
fi
case "$TLS_MODE" in
  dns|on_demand) ;;
  *) die "--tls-mode must be dns or on_demand" ;;
esac
if [ "$TLS_MODE" = dns ]; then
  DNS_PROVIDER="${DNS_PROVIDER:-cloudflare}"
fi
SETUP_TOKEN="${SETUP_TOKEN:-$(openssl rand -hex 24)}"
DB_PASSWORD="${DB_PASSWORD:-$(openssl rand -hex 24)}"
SESSION_SECRET="${SESSION_SECRET:-$(openssl rand -base64 32)}"
ENCRYPTION_KEY="${ENCRYPTION_KEY:-$(openssl rand -base64 32)}"

prompt() {
  local var="$1" label="$2" secret="${3:-0}"
  local current="${!var:-}"
  [ -n "$current" ] && return 0
  [ "$YES" -eq 1 ] && return 0
  [ -t 0 ] || return 0
  local value
  if [ "$secret" -eq 1 ]; then
    read -r -s -p "$label: " value; echo
  else
    read -r -p "$label: " value
  fi
  printf -v "$var" '%s' "$value"
}

prompt DASHBOARD_DOMAIN "Dashboard domain (dash.example.com)"
prompt APPS_DOMAIN "Apps domain (example.dev)"
prompt ACME_EMAIL "ACME email"
prompt ADMIN_LOGINS "Admin GitHub login(s), comma separated"
if [ "$TLS_MODE" = dns ]; then
  prompt DNS_API_TOKEN "DNS API token" 1
fi
WORKFLOW_REPO="${WORKFLOW_REPO:-ClayzaAubert/stranos-workflows}"

missing=0
for pair in \
  "DASHBOARD_DOMAIN:$DASHBOARD_DOMAIN" \
  "APPS_DOMAIN:$APPS_DOMAIN" \
  "ACME_EMAIL:$ACME_EMAIL" \
  "WORKFLOW_REPO:$WORKFLOW_REPO" \
  "ADMIN_GITHUB_LOGINS:$ADMIN_LOGINS"; do
  if [ -z "${pair#*:}" ]; then
    warn "missing ${pair%%:*}"
    missing=1
  fi
done
[ "$missing" -eq 0 ] || die "required values missing; pass flags or run interactively"
if [ "$TLS_MODE" = dns ] && [ -z "$DNS_API_TOKEN" ]; then
  die "DNS_API_TOKEN is required when --tls-mode dns"
fi

# Manual GitHub App credentials are optional; the setup wizard normally creates
# the app. Validate them only when the operator supplied them.
if [ -n "$GITHUB_PRIVATE_KEY" ]; then
  [ -f "$GITHUB_PRIVATE_KEY" ] || die "private key not found: $GITHUB_PRIVATE_KEY"
  openssl rsa -in "$GITHUB_PRIVATE_KEY" -check -noout >/dev/null 2>&1 || die "invalid RSA private key: $GITHUB_PRIVATE_KEY"
fi

PUBLIC_IP="${PUBLIC_IP:-$(curl -fsS --max-time 10 https://api.ipify.org 2>/dev/null || true)}"
[ -n "$PUBLIC_IP" ] || die "could not determine public IP; set PUBLIC_IP"

if [ "$SKIP_DNS" -eq 0 ]; then
  log "checking DNS"
  for host in "$DASHBOARD_DOMAIN" "test.$APPS_DOMAIN"; do
    resolved=$(getent ahostsv4 "$host" 2>/dev/null | awk 'NR==1{print $1}')
    if [ -z "$resolved" ]; then
      die "DNS for $host does not resolve (use --skip-dns-check to bypass)"
    fi
    if [ "$resolved" != "$PUBLIC_IP" ]; then
      warn "$host resolves to $resolved, expected $PUBLIC_IP"
      [ "$YES" -eq 1 ] && die "fix DNS or pass --skip-dns-check"
    fi
  done
fi

log "installing packages"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq mariadb-server curl jq openssl ca-certificates ufw nftables >/dev/null
if ! command -v caddy >/dev/null; then
  if [ "$TLS_MODE" = dns ]; then
    log "installing Caddy with the $DNS_PROVIDER DNS module"
    caddy_url="https://caddyserver.com/api/download?os=linux&arch=${ARCH}&p=github.com/caddy-dns/${DNS_PROVIDER}"
  else
    log "installing Caddy (on-demand TLS, no DNS plugin)"
    caddy_url="https://caddyserver.com/api/download?os=linux&arch=${ARCH}"
  fi
  if curl -fsSL --max-time 300 "$caddy_url" -o /usr/bin/caddy; then
    chmod 0755 /usr/bin/caddy
    if ! /usr/bin/caddy version >/dev/null 2>&1; then
      rm -f /usr/bin/caddy
      warn "downloaded Caddy binary is not runnable."
      warn "Install Caddy manually and re-run the installer."
    elif [ "$TLS_MODE" = dns ] && ! /usr/bin/caddy list-modules 2>/dev/null | grep -q "dns.providers.$DNS_PROVIDER"; then
      warn "Caddy is missing dns.providers.$DNS_PROVIDER; wildcard TLS will fail."
    fi
  else
    rm -f /usr/bin/caddy
    warn "could not download Caddy."
    warn "Install Caddy manually and re-run the installer."
  fi
fi

log "creating users and directories"
getent group stranos >/dev/null || groupadd --system stranos
id -u stranos >/dev/null 2>&1 || useradd --system --gid stranos --home /var/lib/stranos --shell /usr/sbin/nologin stranos
install -d -m 0750 -o root -g stranos /etc/stranos
install -d -m 0750 -o root -g stranos /etc/stranos/env
install -d -m 0750 -o root -g root /etc/caddy/apps.d
[ -f /etc/caddy/apps.d/000-default.caddy ] || printf '# Per-project routes are written here by stranos-agent.\n' > /etc/caddy/apps.d/000-default.caddy
chmod 0644 /etc/caddy/apps.d/000-default.caddy
install -d -m 0750 -o stranos -g stranos /var/lib/stranos
install -d -m 0750 -o stranos -g stranos /var/lib/stranos/staging
install -d -m 0750 -o stranos -g stranos /var/lib/stranos/logs
install -d -m 0750 -o root -g stranos /srv/apps
install -d -m 0755 -o root -g root /opt/stranos
install -d -m 0700 -o root -g root /var/backups/stranos

log "configuring MariaDB"
if [ "$SKIP_MARIADB_TUNING" -eq 0 ]; then
  install -m 0644 "$SRC/deploy/99-stranos.cnf" /etc/mysql/mariadb.conf.d/99-stranos.cnf
  systemctl enable --now mariadb >/dev/null
  systemctl restart mariadb
else
  log "keeping existing MariaDB configuration (--skip-mariadb-tuning)"
  systemctl enable --now mariadb >/dev/null 2>&1 || true
fi


mariadb <<SQL
CREATE DATABASE IF NOT EXISTS stranos CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS 'stranos'@'localhost' IDENTIFIED BY '${DB_PASSWORD}';
ALTER USER 'stranos'@'localhost' IDENTIFIED BY '${DB_PASSWORD}';
GRANT ALL PRIVILEGES ON stranos.* TO 'stranos'@'localhost';
FLUSH PRIVILEGES;
SQL

if [ -n "$GITHUB_PRIVATE_KEY" ]; then
  if [ "$GITHUB_PRIVATE_KEY" != "/etc/stranos/github-app.pem" ]; then
    install -m 0640 -o root -g stranos "$GITHUB_PRIVATE_KEY" /etc/stranos/github-app.pem
  else
    chown root:stranos /etc/stranos/github-app.pem
    chmod 0640 /etc/stranos/github-app.pem
  fi
fi

log "writing configuration"
cat > "$ENV_FILE" <<EOF
STRANOS_ENV=production
LISTEN_ADDR=${LISTEN_ADDR}
LOG_LEVEL=info
DASHBOARD_DOMAIN=${DASHBOARD_DOMAIN}
APPS_DOMAIN=${APPS_DOMAIN}
PUBLIC_IP=${PUBLIC_IP}
ACME_EMAIL=${ACME_EMAIL}
TLS_MODE=${TLS_MODE}
$(if [ "$TLS_MODE" = dns ]; then printf 'DNS_PROVIDER=%s\nDNS_API_TOKEN=%s\n' "$DNS_PROVIDER" "$DNS_API_TOKEN"; fi)
DB_DSN=stranos:${DB_PASSWORD}@unix(/run/mysqld/mysqld.sock)/stranos?parseTime=true&loc=UTC&charset=utf8mb4&timeout=5s
SESSION_SECRET=${SESSION_SECRET}
ENCRYPTION_KEY=${ENCRYPTION_KEY}
SETUP_TOKEN=${SETUP_TOKEN}
ALLOWED_GITHUB_LOGINS=${ADMIN_LOGINS}
ADMIN_GITHUB_LOGINS=${ADMIN_LOGINS}
$(if [ -n "$GITHUB_APP_ID" ]; then printf 'GITHUB_APP_ID=%s\nGITHUB_APP_SLUG=%s\nGITHUB_CLIENT_ID=%s\nGITHUB_CLIENT_SECRET=%s\nGITHUB_PRIVATE_KEY_PATH=/etc/stranos/github-app.pem\nGITHUB_WEBHOOK_SECRET=%s\n' "$GITHUB_APP_ID" "$GITHUB_APP_SLUG" "$GITHUB_CLIENT_ID" "$GITHUB_CLIENT_SECRET" "$GITHUB_WEBHOOK_SECRET"; fi)
OIDC_AUDIENCE=https://${DASHBOARD_DOMAIN}
WORKFLOW_REPO=${WORKFLOW_REPO}
WORKFLOW_VERSION=${WORKFLOW_VERSION:-v1}
TARGET_ARCH=${ARCH}
EOF
chmod 0640 "$ENV_FILE"
chown root:stranos "$ENV_FILE"

AGENT_ENV=/etc/stranos/agent.env
printf 'TARGET_ARCH=%s\n' "$ARCH" > "$AGENT_ENV"
chmod 0644 "$AGENT_ENV"
chown root:root "$AGENT_ENV"

log "installing binaries"
install_binary() {
  local name="$1"
  if [ -x "$SRC/bin/$name" ]; then
    install -m 0755 "$SRC/bin/$name" "/usr/local/bin/$name"
    return
  fi
  [ -n "$VERSION" ] || die "bin/$name not found and --version not set"
  local url="$BASE_URL/$VERSION/${name}_${VERSION#v}_linux_${ARCH}.tar.gz"
  local tmp
  tmp=$(mktemp -d)
  curl -fsSL "$url" -o "$tmp/$name.tar.gz" || die "download failed: $url"
  if curl -fsSL "$url.sha256" -o "$tmp/sum" 2>/dev/null; then
    want=$(awk 'NR==1{print $1}' "$tmp/sum")
    got=$(sha256sum "$tmp/$name.tar.gz" | awk '{print $1}')
    [ "$want" = "$got" ] || die "checksum verification failed for $name"
  else
    warn "no checksum published for $name; continuing"
  fi
  tar -C "$tmp" -xzf "$tmp/$name.tar.gz" "$name"
  install -m 0755 "$tmp/$name" "/usr/local/bin/$name"
  rm -rf "$tmp"
}
install_binary stranos
install_binary stranos-agent

log "installing units and backup job"
install -m 0644 "$SRC/deploy/stranos.service" /etc/systemd/system/stranos.service
install -m 0644 "$SRC/deploy/stranos-agent.service" /etc/systemd/system/stranos-agent.service
install -m 0644 "$SRC/deploy/stranos-backup.service" /etc/systemd/system/stranos-backup.service
install -m 0644 "$SRC/deploy/stranos-backup.timer" /etc/systemd/system/stranos-backup.timer
install -m 0755 "$SRC/deploy/stranos-backup.sh" /usr/local/bin/stranos-backup

log "writing Caddy configuration"
if command -v caddy >/dev/null; then
  tls_snippet=/etc/caddy/stranos-apps-tls.caddy
  if [ "$TLS_MODE" = dns ]; then
    cat > "$tls_snippet" <<EOF
tls {
	dns ${DNS_PROVIDER} {env.DNS_API_TOKEN}
}
EOF
  else
    cat > "$tls_snippet" <<'EOF'
tls {
	on_demand
}
EOF
  fi
  chmod 0644 "$tls_snippet"
  install -m 0644 "$SRC/deploy/Caddyfile.tmpl" /etc/caddy/Caddyfile
  if [ -f "$SRC/deploy/caddy.service" ]; then
    caddy_bin=$(command -v caddy)
    sed "s|/usr/bin/caddy|$caddy_bin|g" "$SRC/deploy/caddy.service" > /etc/systemd/system/caddy.service
    chmod 0644 /etc/systemd/system/caddy.service
  fi
  if command -v caddy >/dev/null; then
    # shellcheck source=/dev/null
    ( set -a; . "$ENV_FILE"; set +a; caddy validate --config /etc/caddy/Caddyfile >/dev/null 2>&1 ) \
      || warn "Caddyfile validation failed; check /etc/caddy/Caddyfile"
  fi
else
  warn "skipping Caddy configuration because caddy is not installed"
fi

log "configuring firewall"
if [ "$NO_UFW" -eq 0 ]; then
  ufw allow 22/tcp >/dev/null || true
  ufw allow 80/tcp >/dev/null || true
  ufw allow 443/tcp >/dev/null || true
  ufw --force enable >/dev/null || warn "could not enable ufw"
fi
if command -v nft >/dev/null; then
  nft_tmp=$(mktemp)
  sed "s/tcp dport 8080/tcp dport ${LISTEN_ADDR##*:}/g" "$SRC/deploy/nftables.conf" > "$nft_tmp"
  nft -f "$nft_tmp" || warn "could not apply nftables rules"
  rm -f "$nft_tmp"
fi

log "starting services"
systemctl daemon-reload
systemctl enable --now stranos-agent
systemctl enable --now stranos
systemctl enable --now stranos-backup.timer
if command -v caddy >/dev/null; then
  systemctl enable --now caddy
  systemctl reload caddy || systemctl restart caddy
fi

sleep 2
if curl -fsS --max-time 5 http://${LISTEN_ADDR}/healthz >/dev/null; then
  HEALTH=ok
else
  HEALTH=failed
  warn "control plane health check failed; run: journalctl -u stranos -n 100"
fi

log "done (health: $HEALTH)"
cat <<EOF

Dashboard : https://${DASHBOARD_DOMAIN}
Apps      : https://<slug>.${APPS_DOMAIN}
Config    : ${ENV_FILE}
Logs      : journalctl -u stranos -f / journalctl -u stranos-agent -f
Backups   : ${BACKUP_DIR:-/var/backups/stranos}

Next:
  1. Open the setup URL below and create the GitHub App (manifest flow).
  2. Sign in with an allowed GitHub login after the App is created.
  3. Install the App on your account or organization, then import a repository.
EOF
if [ -z "${GITHUB_APP_ID}" ]; then
  printf '\nBootstrap : https://%s/setup?token=%s\n' "$DASHBOARD_DOMAIN" "$SETUP_TOKEN"
  printf '            This one-time token works only until the GitHub App exists.\n'
else
  printf '\nSetup     : https://%s/setup\n' "$DASHBOARD_DOMAIN"
fi
