# WSARTEX MCP bootstrap

`install-mcp.sh` installs and registers the built-in MCP profile on Linux. It installs Nuclei and Subfinder binaries, the Nuclei template repository, four MCP endpoints (Nuclei, Subfinder, WebPath, and privacy-preserving OOB markers), enables the server entries, and grants them to `auto`, `pentest`, and `worker` agents. Startup discovery then populates the MCP tool cache.

The default MCP servers are Nuclei, Subfinder, WebPath, marker-only OOB and Webshell.
Nuclei execution/auto-exploit tools, Subfinder wordlist brute force, and third-party
Hunter lookups are not exposed. The Webshell server manages sessions the operator
registers: its payload library is not shipped here, and deleting anything on the
target through `shell_del` needs an explicit `human_approved=true` that an agent
must not set on its own.

## Install

Run from the deployed source tree as root. Set the PostgreSQL DSN used by WSARTEX in the environment so it does not appear in shell history or the installer command line:

```sh
sudo -i
cd /opt/wsartex
read -rsp 'WSARTEX PostgreSQL DSN: ' WSARTEX_PG_DSN; echo
export WSARTEX_PG_DSN
bash ./mcp/install-mcp.sh --oob-public-url 'http://YOUR_PUBLIC_HOST:18889'
unset WSARTEX_PG_DSN
```

If WSARTEX runs under a non-root system user, specify it so the OOB service and Subfinder provider config have the right filesystem permissions:

```sh
sudo ./mcp/install-mcp.sh --run-user wsartex --dsn '...' --oob-public-url 'https://oob.example.com'
```

The script creates/enables `wsartex-oob-marker.service`. Configure the host firewall/security group to permit inbound TCP/18889 for HTTP markers and TCP/18890 for raw token-only TCP markers. An HTTP reverse proxy can replace only the 18889 listener; TCP callbacks require direct forwarding to 18890. The installer does not change firewall rules.

After install, restart WSARTEX once so startup MCP discovery refreshes the tool cache and records a live `tools/list` health check for each enabled server:

```sh
sudo systemctl restart wsartex
```

The installer needs Python 3, `psql`, curl, unzip, git, and network access to ProjectDiscovery release/template repositories. Optional Subfinder API keys can be added to `$PREFIX/data/subfinder-provider-config.yaml`; the file is mode 0600 and owned by the WSARTEX service user.

## Defaults and controls

- MCP entries are enabled by the installer. Initial visibility is granted only to the three task agents above. Existing per-agent disabled grants stay disabled on repeat install.
- The System → MCP page shows the last connection check, tool count, and a generic failure stage. The backend probes enabled MCPs after every WSARTEX restart; a cached tool list alone does not mean the server is currently reachable.
- The SRC-HUNTER Skill unlocks the servers by their exact MCP names: `Nuclei`, `Subfinder`, `WebPath`, and `OOB`.
- OOB marker records are automatically pruned after seven days. HTTP callbacks return an empty 204; TCP callbacks send a 32-character token and are closed after comparison. Neither listener stores source addresses, headers, request bodies, or callback data.
- Do not use the marker service to test targets outside the task's authorized scope.
