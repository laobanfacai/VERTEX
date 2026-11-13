#!/usr/bin/env python3
"""Minimal OOB marker MCP.

Stores only random marker tokens, creation/first-hit timestamps and a hit counter.
It intentionally discards source addresses, headers, query strings and request bodies.
"""
import argparse
import json
import os
import secrets
import sqlite3
import sys
import threading
import time
import socketserver
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlsplit

DB_PATH = os.environ.get("WSARTEX_OOB_DB", "/opt/wsartex/data/oob-markers.sqlite3")
PUBLIC_URL = os.environ.get("WSARTEX_OOB_PUBLIC_URL", "").rstrip("/")
BIND_HOST = os.environ.get("WSARTEX_OOB_BIND", "0.0.0.0")
PORT = int(os.environ.get("WSARTEX_OOB_PORT", "18889"))
TCP_PORT = int(os.environ.get("WSARTEX_OOB_TCP_PORT", "18890"))
TCP_PUBLIC_HOST = os.environ.get("WSARTEX_OOB_TCP_PUBLIC_HOST", "").strip()
MAX_WAIT = 120


def connect(cleanup=True):
    os.makedirs(os.path.dirname(os.path.abspath(DB_PATH)), exist_ok=True)
    db = sqlite3.connect(DB_PATH, timeout=10)
    if cleanup:
        db.execute("PRAGMA journal_mode=WAL")
        db.execute("CREATE TABLE IF NOT EXISTS markers(token TEXT PRIMARY KEY, created REAL NOT NULL, first_hit REAL, hits INTEGER NOT NULL DEFAULT 0, closed INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL DEFAULT 'http')")
        columns = {row[1] for row in db.execute("PRAGMA table_info(markers)")}
        if "kind" not in columns:
            db.execute("ALTER TABLE markers ADD COLUMN kind TEXT NOT NULL DEFAULT 'http'")
        db.execute("DELETE FROM markers WHERE created < ?", (time.time() - 7 * 86400,))
        db.commit()
    return db


class Handler(BaseHTTPRequestHandler):
    def log_message(self, _fmt, *_args):
        return

    def _record(self):
        # Only the opaque path token is used. Do not read or persist request metadata.
        token = urlsplit(self.path).path.strip("/")
        if len(token) == 32 and all(c in "0123456789abcdef" for c in token):
            db = connect(cleanup=False)
            now = time.time()
            db.execute("UPDATE markers SET first_hit=COALESCE(first_hit, ?), hits=hits+1 WHERE token=? AND closed=0 AND kind='http'", (now, token))
            db.commit()
            db.close()
        self.send_response(204)
        self.end_headers()

    do_GET = _record
    do_POST = _record
    do_HEAD = _record


class BoundedHTTPServer(ThreadingHTTPServer):
    request_queue_size = 64

    def __init__(self, address, handler):
        super().__init__(address, handler)
        self._slots = threading.BoundedSemaphore(32)

    def process_request(self, request, client_address):
        self._slots.acquire()
        try:
            super().process_request(request, client_address)
        except Exception:
            self._slots.release()


class TCPMarkerHandler(socketserver.BaseRequestHandler):
    def handle(self):
        # Read only the fixed-size marker token. Never log or persist peer details,
        # headers, commands, or any trailing bytes from the connection.
        self.request.settimeout(3)
        raw = bytearray()
        try:
            while len(raw) < 32:
                chunk = self.request.recv(32 - len(raw))
                if not chunk:
                    return
                raw.extend(chunk)
        except (TimeoutError, OSError):
            return
        try:
            token = raw.decode("ascii")
        except UnicodeDecodeError:
            return
        if len(token) != 32 or any(c not in "0123456789abcdef" for c in token):
            return
        db = connect(cleanup=False)
        now = time.time()
        db.execute("UPDATE markers SET first_hit=COALESCE(first_hit, ?), hits=hits+1 WHERE token=? AND closed=0 AND kind='tcp'", (now, token))
        db.commit()
        db.close()


class BoundedTCPMarkerServer(socketserver.ThreadingMixIn, socketserver.TCPServer):
    allow_reuse_address = True
    daemon_threads = True

    def __init__(self, address, handler):
        super().__init__(address, handler)
        self._slots = threading.BoundedSemaphore(32)

    def process_request(self, request, client_address):
        if not self._slots.acquire(blocking=False):
            request.close()
            return
        try:
            super().process_request(request, client_address)
        except Exception:
            self._slots.release()
            raise

    def process_request_thread(self, request, client_address):
        try:
            super().process_request_thread(request, client_address)
        finally:
            self._slots.release()
            raise

    def process_request_thread(self, request, client_address):
        try:
            super().process_request_thread(request, client_address)
        finally:
            self._slots.release()


def result(text, error=False):
    return {"content": [{"type": "text", "text": text}], "isError": error}


def create_marker(_args):
    if not PUBLIC_URL:
        return result("未配置 WSARTEX_OOB_PUBLIC_URL；请先配置公网可达的 HTTP 地址。", True)
    token = secrets.token_hex(16)
    db = connect()
    db.execute("INSERT INTO markers(token,created) VALUES(?,?)", (token, time.time()))
    db.commit()
    db.close()
    return result(json.dumps({"callback_url": PUBLIC_URL + "/" + token, "marker": token, "stored_fields": ["created_at", "first_hit", "hit_count"]}, ensure_ascii=False))


def create_tcp_marker(_args):
    host = TCP_PUBLIC_HOST or urlsplit(PUBLIC_URL).hostname or ""
    if not host or TCP_PORT < 1 or TCP_PORT > 65535:
        return result("未配置可达的 TCP marker 主机或端口。", True)
    token = secrets.token_hex(16)
    db = connect()
    db.execute("INSERT INTO markers(token,created,kind) VALUES(?,?, 'tcp')", (token, time.time()))
    db.commit()
    db.close()
    authority = f"[{host}]" if ":" in host and not host.startswith("[") else host
    return result(json.dumps({"protocol": "tcp", "host": host, "port": TCP_PORT, "marker": token,
                              "callback": f"{authority}:{TCP_PORT}", "send_exactly": token,
                              "stored_fields": ["created_at", "first_hit", "hit_count"]}, ensure_ascii=False))


def marker_status(args, wait=False):
    token = args.get("marker")
    if not isinstance(token, str) or len(token) != 32 or any(c not in "0123456789abcdef" for c in token):
        return result("marker 必须是本工具创建的 32 位十六进制 token。", True)
    timeout = min(MAX_WAIT, max(0, int(args.get("timeout", 15)))) if wait else 0
    end = time.time() + timeout
    while True:
        db = connect()
        row = db.execute("SELECT created,first_hit,hits,closed FROM markers WHERE token=?", (token,)).fetchone()
        db.close()
        if row is None:
            return result("未找到该 marker。", True)
        if row[1] is not None or not wait or time.time() >= end:
            return result(json.dumps({"seen": row[1] is not None, "hit_count": row[2], "first_hit_unix": row[1], "closed": bool(row[3])}, ensure_ascii=False))
        time.sleep(1)


def close_marker(args):
    token = args.get("marker")
    if not isinstance(token, str) or len(token) != 32 or any(c not in "0123456789abcdef" for c in token):
        return result("marker 必须是本工具创建的 32 位十六进制 token。", True)
    db = connect()
    cur = db.execute("UPDATE markers SET closed=1 WHERE token=?", (token,))
    db.commit()
    db.close()
    return result("marker 已关闭。" if cur.rowcount else "未找到该 marker。", cur.rowcount == 0)


TOOLS = [
    {"name": "oob_create_marker", "description": "创建一次性无害 HTTP 回连标记。仅记录是否命中、时间和次数；不记录 IP、请求头、查询参数或请求体。仅用于已授权目标的带外验证。", "inputSchema": {"type": "object", "properties": {}}},
    {"name": "oob_create_tcp_marker", "description": "创建一次性 TCP 连通性标记。回连方需向返回的主机端口发送 32 位 token；监听端只比较该 token 并立即关闭，不记录 IP、Shell 数据或后续字节。仅用于已授权目标的带外验证。", "inputSchema": {"type": "object", "properties": {}}},
    {"name": "oob_wait_marker", "description": "等待本工具创建的回连标记，最多 120 秒。", "inputSchema": {"type": "object", "properties": {"marker": {"type": "string"}, "timeout": {"type": "integer", "minimum": 0, "maximum": MAX_WAIT}}, "required": ["marker"]}},
    {"name": "oob_marker_status", "description": "查询标记是否命中及命中次数，不返回来源或请求内容。", "inputSchema": {"type": "object", "properties": {"marker": {"type": "string"}}, "required": ["marker"]}},
    {"name": "oob_close_marker", "description": "关闭标记，后续请求不再计数。", "inputSchema": {"type": "object", "properties": {"marker": {"type": "string"}}, "required": ["marker"]}},
]


def dispatch(method, params):
    params = params if isinstance(params, dict) else {}
    if method == "initialize":
        return {"protocolVersion": params.get("protocolVersion", "2024-11-05"), "capabilities": {"tools": {"listChanged": False}}, "serverInfo": {"name": "OOB", "version": "1.0.0-safe"}}
    if method == "ping":
        return {}
    if method == "tools/list":
        return {"tools": TOOLS}
    if method == "tools/call":
        name = params.get("name")
        args = params.get("arguments") or {}
        if name == "oob_create_marker": return create_marker(args)
        if name == "oob_create_tcp_marker": return create_tcp_marker(args)
        if name == "oob_wait_marker": return marker_status(args, True)
        if name == "oob_marker_status": return marker_status(args)
        if name == "oob_close_marker": return close_marker(args)
        return result("未知工具", True)
    if method in ("resources/list", "prompts/list"):
        return {"resources": []} if method.startswith("resources") else {"prompts": []}
    raise KeyError(method)


def serve():
    connect().close()
    if TCP_PORT > 0:
        tcp = BoundedTCPMarkerServer((BIND_HOST, TCP_PORT), TCPMarkerHandler)
        threading.Thread(target=tcp.serve_forever, name="tcp-marker", daemon=True).start()
    BoundedHTTPServer((BIND_HOST, PORT), Handler).serve_forever()


def read_frame(stream):
    first = stream.readline()
    if not first:
        return None, None
    if first.lower().startswith(b"content-length:"):
        try: length = int(first.split(b":", 1)[1].strip())
        except ValueError: return b"", "content"
        while True:
            line = stream.readline()
            if line in (b"\r\n", b"\n", b""): break
        return stream.read(length), "content"
    return first, "line"


def write_frame(obj, mode):
    raw = json.dumps(obj, separators=(",", ":")).encode()
    if mode == "content":
        sys.stdout.buffer.write(b"Content-Length: " + str(len(raw)).encode() + b"\r\n\r\n" + raw)
    else:
        sys.stdout.buffer.write(raw + b"\n")
    sys.stdout.buffer.flush()


def mcp_main():
    while True:
        raw, mode = read_frame(sys.stdin.buffer)
        if raw is None: return
        if not raw.strip(): continue
        try:
            msg = json.loads(raw)
            if "id" not in msg: continue
            try: response = {"jsonrpc": "2.0", "id": msg["id"], "result": dispatch(msg.get("method", ""), msg.get("params"))}
            except KeyError: response = {"jsonrpc": "2.0", "id": msg["id"], "error": {"code": -32601, "message": "Method not found"}}
            except Exception as exc: response = {"jsonrpc": "2.0", "id": msg["id"], "error": {"code": -32603, "message": str(exc)}}
            write_frame(response, mode)
        except Exception as exc:
            write_frame({"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": str(exc)}}, mode)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--listen-only", action="store_true")
    opts = parser.parse_args()
    try:
        if opts.listen_only: serve()
        else: mcp_main()
    except KeyboardInterrupt:
        pass
