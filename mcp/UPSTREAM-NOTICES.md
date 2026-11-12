# MCP source notices

The bundled `nuclei_mcp.py`, `recon_mcp.py`, `webpath_mcp.py`, and `subs.txt` were adapted from `200210xsb/artex-full` at commit `78bf990890d6b0167b6c11319b777293919fad63` and are distributed under AGPL-3.0. The upstream license text is included in `UPSTREAM-LICENSE-AGPL-3.0.txt`.

WSARTEX changes in this copy:

- Nuclei exposes only `poc_stats`, `poc_search`, and `fingerprint_probe`; template execution, dangerous-template execution, update, and automatic exploit chaining are filtered from both `tools/list` and `tools/call`.
- Subfinder exposes passive enumeration, DNS resolution, and HTTP probing; wordlist brute force and third-party Hunter lookups are filtered out.
- OOB is a separate WSARTEX implementation. It stores only random markers, timestamps, hit counts, and closed state. It discards source IP, headers, query strings, and request bodies.
- The Webshell MCP (`tools/webshell_mcp.py`) is bundled, registered and enabled.
  It drives shell sessions the operator registers themselves; the payload library
  is not distributed here, matching upstream. Two fixes were needed to run it as
  a non-root service user: `import tempfile` was missing (upstream only worked
  because `/var/log` was writable), and the agent-visible tool descriptions now
  interpolate the real `STORE_PATH` / `PAYLOAD_DIR` instead of hardcoding the
  `/opt/artex` prefix.
