#!/usr/bin/env bash
set -euo pipefail

# Install the bundled MCP profile and register it in WSARTEX.
# Nuclei exposes metadata search and tech fingerprinting only; Subfinder exposes
# passive enumeration/DNS/HTTP probe. Webshell MCP is included and registered
# enabled: it drives shells the operator registers themselves, its payload
# library is NOT shipped in this repo, and its remote-delete path requires an
# explicit human_approved=true that an agent must not set on its own.

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PREFIX="/opt/wsartex"
DSN="${WSARTEX_PG_DSN:-}"
PUBLIC_URL="${WSARTEX_OOB_PUBLIC_URL:-}"
RUN_USER="${WSARTEX_RUN_USER:-}"
NUCLEI_VERSION="${WSARTEX_NUCLEI_VERSION:-3.11.1}"
SUBFINDER_VERSION="${WSARTEX_SUBFINDER_VERSION:-2.16.0}"
GITHUB_BASE="${WSARTEX_GITHUB_BASE:-https://github.com}"

usage() { echo "Usage: sudo $0 [--prefix DIR] --dsn POSTGRES_DSN --oob-public-url http://PUBLIC_HOST:18889 [--github-base URL]"; }
while [ "$#" -gt 0 ]; do
  case "$1" in
    --prefix) PREFIX="$2"; shift 2 ;;
    --dsn) DSN="$2"; shift 2 ;;
    --oob-public-url) PUBLIC_URL="$2"; shift 2 ;;
    --run-user) RUN_USER="$2"; shift 2 ;;
    --github-base) GITHUB_BASE="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done

[[ "$(uname -s)" == Linux ]] || { echo "This installer supports Linux only." >&2; exit 1; }

# webshell_mcp.py needs PySocks (socks + sockshandler) for SOCKS egress. Prefer
# the distro package; PEP 668 blocks a bare pip install on current Debian/Ubuntu.
if ! python3 -c 'import socks, sockshandler' >/dev/null 2>&1; then
  echo "PySocks missing — installing python3-socks..."
  if command -v apt-get >/dev/null; then
    DEBIAN_FRONTEND=noninteractive apt-get install -y python3-socks >/dev/null 2>&1 || true
  fi
  if ! python3 -c 'import socks, sockshandler' >/dev/null 2>&1 && command -v pip3 >/dev/null; then
    python3 -m pip install --break-system-packages pysocks >/dev/null 2>&1 || true
  fi
  python3 -c 'import socks, sockshandler' >/dev/null 2>&1 || {
    echo "WARNING: PySocks still unavailable; the Webshell MCP will not start." >&2
    echo "         Install it manually: apt-get install -y python3-socks" >&2
  }
fi
[[ -n "$DSN" ]] || { echo "Provide --dsn or WSARTEX_PG_DSN." >&2; exit 1; }
[[ "$PUBLIC_URL" =~ ^https?://[^/]+(:[0-9]+)?$ ]] || { echo "Set --oob-public-url to a public HTTP(S) origin, e.g. http://oob.example.com:18889" >&2; exit 1; }
for cmd in python3 psql curl unzip git install; do command -v "$cmd" >/dev/null || { echo "Missing dependency: $cmd" >&2; exit 1; }; done

BIN_DIR="$PREFIX/bin"
MCP_DIR="$PREFIX/mcp-runtime"
DATA_DIR="$PREFIX/data"
TEMPLATES_DIR="$PREFIX/nuclei-templates"
if [ -z "$RUN_USER" ]; then
  RUN_USER="$(systemctl show wsartex -p User --value 2>/dev/null || true)"
  RUN_USER="${RUN_USER:-root}"
fi
PAYLOAD_DIR="$PREFIX/payloads/webshell"
mkdir -p "$BIN_DIR" "$MCP_DIR" "$DATA_DIR" "$PAYLOAD_DIR/php" "$PAYLOAD_DIR/jsp" "$PAYLOAD_DIR/aspx"
install -m 0755 "$ROOT/mcp/tools/nuclei_mcp.py" "$MCP_DIR/nuclei_mcp.py"
install -m 0755 "$ROOT/mcp/tools/recon_mcp.py" "$MCP_DIR/recon_mcp.py"
install -m 0644 "$ROOT/mcp/tools/subs.txt" "$MCP_DIR/subs.txt"
install -m 0755 "$ROOT/mcp/tools/webpath_mcp.py" "$MCP_DIR/webpath_mcp.py"
install -m 0755 "$ROOT/mcp/tools/oob_marker_mcp.py" "$MCP_DIR/oob_marker_mcp.py"
install -m 0755 "$ROOT/mcp/tools/webshell_mcp.py" "$MCP_DIR/webshell_mcp.py"

# Payload library is intentionally empty on a fresh install (see webshell/README
# upstream: no landable shells in the repo or release). Drop your own shells in
# per type and payload_list/payload_get pick them up; the header comment block
# (@summary/@scene/@param) is optional metadata and is stripped on delivery.
if [ ! -f "$PAYLOAD_DIR/README.txt" ]; then
  cat > "$PAYLOAD_DIR/README.txt" <<'TXT'
WSARTEX WebShell payload library (operator-supplied, NOT distributed in this repo).

Put your own shells in the matching type directory:
  php/    one-line eval shells and code-exec shells
  jsp/    command-exec JSP shells
  aspx/   command-exec ASPX shells

Optional metadata header (read by payload_list, stripped before payload_get
delivers the file, so nothing on the target carries this documentation):
  @summary  one-line what
  @scene    when it fits
  @param    expected request parameter name / method
TXT
fi
chown -R "$RUN_USER" "$PAYLOAD_DIR"

os_arch() {
  local arch; arch="$(uname -m)"
  case "$arch" in x86_64|amd64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; *) echo "Unsupported architecture: $arch" >&2; return 1 ;; esac
  printf 'linux %s\n' "$arch"
}
read -r os arch < <(os_arch)
fetch_pd() {
  local project="$1" version="$2" name="$3" archive tmp
  archive="${project}_${version}_${os}_${arch}.zip"
  tmp="$(mktemp -d)"
  curl -fL --retry 3 "$GITHUB_BASE/projectdiscovery/$project/releases/download/v$version/$archive" -o "$tmp/$archive"
  unzip -q "$tmp/$archive" -d "$tmp/unpack"
  install -m 0755 "$tmp/unpack/$name" "$BIN_DIR/$name"
  rm -rf "$tmp"
}

fetch_pd nuclei "$NUCLEI_VERSION" nuclei
fetch_pd subfinder "$SUBFINDER_VERSION" subfinder
if [ ! -d "$TEMPLATES_DIR/.git" ]; then
  git clone --depth 1 "$GITHUB_BASE/projectdiscovery/nuclei-templates.git" "$TEMPLATES_DIR"
fi
PROVIDER_CONFIG="$DATA_DIR/subfinder-provider-config.yaml"
if [ ! -f "$PROVIDER_CONFIG" ]; then
  cat > "$PROVIDER_CONFIG" <<'YAML'
# Optional passive-source API keys. Leave empty to use public sources only.
chaos: []
fofa: []
hunter: []
quake: []
YAML
  chmod 0600 "$PROVIDER_CONFIG"
fi
chown "$RUN_USER" "$PROVIDER_CONFIG"
chmod 0600 "$PROVIDER_CONFIG"

OOB_DATA_DIR="$DATA_DIR/oob-marker"
OOB_DB="$OOB_DATA_DIR/markers.sqlite3"
mkdir -p "$OOB_DATA_DIR"
chown "$RUN_USER" "$OOB_DATA_DIR"
ENV_FILE="$PREFIX/mcp-oob.env"
cat > "$ENV_FILE" <<EOF
WSARTEX_OOB_DB=$OOB_DB
WSARTEX_OOB_PUBLIC_URL=$PUBLIC_URL
WSARTEX_OOB_BIND=0.0.0.0
WSARTEX_OOB_PORT=18889
WSARTEX_OOB_TCP_PORT=18890
EOF
chmod 0600 "$ENV_FILE"
chown "$RUN_USER" "$PROVIDER_CONFIG"
cat > /etc/systemd/system/wsartex-oob-marker.service <<EOF
[Unit]
Description=WSARTEX privacy-preserving OOB marker listener
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$RUN_USER
EnvironmentFile=$ENV_FILE
ExecStart=/usr/bin/python3 $MCP_DIR/oob_marker_mcp.py --listen-only
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$OOB_DATA_DIR

[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable --now wsartex-oob-marker.service

# Register/update built-in MCP rows. Grant the default execution agents; conflict
# handling intentionally does not resurrect a user-disabled per-agent grant.
psql "$DSN" -v ON_ERROR_STOP=1 -v mcp_dir="$MCP_DIR" -v bin_dir="$BIN_DIR" -v data_dir="$DATA_DIR" -v payload_dir="$PAYLOAD_DIR" -v templates_dir="$TEMPLATES_DIR" -v provider_config="$PROVIDER_CONFIG" -v oob_db="$OOB_DB" -v public_url="$PUBLIC_URL" <<'SQL'
BEGIN;
INSERT INTO mcp_servers(name,transport,command,args,env,enabled,insecure)
VALUES ('Nuclei','stdio','python3',jsonb_build_array(:'mcp_dir'||'/nuclei_mcp.py'),
 jsonb_build_object('ARTEX_NUCLEI_BIN',:'bin_dir'||'/nuclei','ARTEX_NUCLEI_TEMPLATES',:'templates_dir'),true,false)
ON CONFLICT(name) DO UPDATE SET transport=EXCLUDED.transport,command=EXCLUDED.command,args=EXCLUDED.args,env=EXCLUDED.env,enabled=true;
INSERT INTO mcp_servers(name,transport,command,args,env,enabled,insecure)
VALUES ('Subfinder','stdio','python3',jsonb_build_array(:'mcp_dir'||'/recon_mcp.py'),
 jsonb_build_object('ARTEX_SUBFINDER_BIN',:'bin_dir'||'/subfinder','ARTEX_WORDLIST',:'mcp_dir'||'/subs.txt','ARTEX_SUBFINDER_PC',:'provider_config'),true,false)
ON CONFLICT(name) DO UPDATE SET transport=EXCLUDED.transport,command=EXCLUDED.command,args=EXCLUDED.args,env=EXCLUDED.env,enabled=true;
INSERT INTO mcp_servers(name,transport,command,args,env,enabled,insecure)
VALUES ('WebPath','stdio','python3',jsonb_build_array(:'mcp_dir'||'/webpath_mcp.py'),'{}',true,false)
ON CONFLICT(name) DO UPDATE SET transport=EXCLUDED.transport,command=EXCLUDED.command,args=EXCLUDED.args,env=EXCLUDED.env,enabled=true;
INSERT INTO mcp_servers(name,transport,command,args,env,enabled,insecure)
VALUES ('OOB','stdio','python3',jsonb_build_array(:'mcp_dir'||'/oob_marker_mcp.py'),
 jsonb_build_object('WSARTEX_OOB_DB',:'oob_db','WSARTEX_OOB_PUBLIC_URL',:'public_url','WSARTEX_OOB_BIND','0.0.0.0','WSARTEX_OOB_PORT','18889','WSARTEX_OOB_TCP_PORT','18890'),true,false)
ON CONFLICT(name) DO UPDATE SET transport=EXCLUDED.transport,command=EXCLUDED.command,args=EXCLUDED.args,env=EXCLUDED.env,enabled=true;
INSERT INTO mcp_servers(name,transport,command,args,env,enabled,insecure)
VALUES ('Webshell','stdio','python3',jsonb_build_array(:'mcp_dir'||'/webshell_mcp.py'),
 jsonb_build_object('ARTEX_DATA_DIR',:'data_dir','ARTEX_WEBSHELL_PAYLOAD_DIR',:'payload_dir'),true,false)
ON CONFLICT(name) DO UPDATE SET transport=EXCLUDED.transport,command=EXCLUDED.command,args=EXCLUDED.args,env=EXCLUDED.env,enabled=true;

INSERT INTO agent_visibility(agent_id,resource_kind,resource_id,mcp_tool_name,enabled)
SELECT a.id,'mcp',m.id,'',true FROM agents a CROSS JOIN mcp_servers m
WHERE a.key IN ('auto','pentest','worker') AND m.name IN ('Nuclei','Subfinder','WebPath','OOB','Webshell')
ON CONFLICT(agent_id,resource_kind,resource_id,mcp_tool_name) DO NOTHING;
COMMIT;
SQL

echo "Installed and registered Nuclei (safe tools only), Subfinder, WebPath, marker-only OOB, and Webshell."
echo "Open TCP/18889 (HTTP OOB) and TCP/18890 (token-only TCP OOB) on the VPS firewall if external callbacks must reach these listeners."
echo "Restart WSARTEX once to populate the MCP tool cache: systemctl restart wsartex"
