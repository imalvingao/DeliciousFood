#!/usr/bin/env python3
"""preview-tailnet-proxy.py 的单元/本机集成测试（I74-182）。

验证：仅监听指定地址、HTTP 请求/头与 POST 正文透明转发、并发连接、拒绝通配绑定、
SIGTERM 后释放监听端口。不依赖 Tailscale 在线（测试用 127.0.0.1 临时端口）。

运行：
  python3 -m unittest discover -s infra/scripts/tests -p 'test_preview_tailnet_proxy.py' -v
"""

from __future__ import annotations

import http.server
import json
import os
import signal
import socket
import subprocess
import sys
import threading
import time
import unittest

SCRIPT = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "preview-tailnet-proxy.py"))


def free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        sock.bind(("127.0.0.1", 0))
        return int(sock.getsockname()[1])


class EchoHandler(http.server.BaseHTTPRequestHandler):
    def do_GET(self) -> None:  # noqa: N802
        payload = json.dumps(
            {
                "method": "GET",
                "path": self.path,
                "host": self.headers.get("Host"),
                "x_test": self.headers.get("X-Test"),
            }
        ).encode("utf-8")
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def do_POST(self) -> None:  # noqa: N802
        length = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(length)
        payload = json.dumps({"method": "POST", "path": self.path, "body": body.decode("utf-8")}).encode("utf-8")
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def log_message(self, *_args) -> None:
        return


class ThreadedHTTPServer(http.server.ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = True
    request_queue_size = 128


def wait_port(host: str, port: int, timeout: float = 5.0) -> bool:
    deadline = time.time() + timeout
    while time.time() < deadline:
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
            sock.settimeout(0.2)
            if sock.connect_ex((host, port)) == 0:
                return True
        time.sleep(0.05)
    return False


class PreviewTailnetProxyTest(unittest.TestCase):
    def setUp(self) -> None:
        self.upstream_port = free_port()
        self.upstream = ThreadedHTTPServer(("127.0.0.1", self.upstream_port), EchoHandler)
        threading.Thread(target=self.upstream.serve_forever, daemon=True).start()
        self.proxy_port = free_port()
        self.proxy = subprocess.Popen(
            [
                sys.executable,
                SCRIPT,
                "--bind",
                "127.0.0.1",
                "--forward",
                f"{self.proxy_port}={self.upstream_port}",
                "--label",
                "unit-test",
            ],
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
        )
        self.assertTrue(wait_port("127.0.0.1", self.proxy_port), "proxy 未在预期时间内监听")

    def tearDown(self) -> None:
        if self.proxy.poll() is None:
            self.proxy.send_signal(signal.SIGTERM)
            try:
                self.proxy.wait(timeout=3)
            except subprocess.TimeoutExpired:
                self.proxy.kill()
                self.proxy.wait(timeout=3)
        self.upstream.shutdown()
        self.upstream.server_close()
        if self.proxy.stdout:
            self.proxy.stdout.close()
        if self.proxy.stderr:
            self.proxy.stderr.close()

    def _request(self, method: str, path: str, body: bytes | None = None, headers: dict[str, str] | None = None) -> dict:
        hdrs = {"Host": f"127.0.0.1:{self.proxy_port}"}
        if headers:
            hdrs.update(headers)
        if body is not None:
            hdrs["Content-Length"] = str(len(body))
        lines = [f"{method} {path} HTTP/1.1", "Connection: close"]
        for key, value in hdrs.items():
            lines.append(f"{key}: {value}")
        raw = ("\r\n".join(lines) + "\r\n\r\n").encode("utf-8") + (body or b"")
        with socket.create_connection(("127.0.0.1", self.proxy_port), timeout=3) as sock:
            sock.sendall(raw)
            chunks = []
            while True:
                chunk = sock.recv(65536)
                if not chunk:
                    break
                chunks.append(chunk)
        response = b"".join(chunks)
        head, _, payload = response.partition(b"\r\n\r\n")
        self.assertIn(b"200 OK", head)
        return json.loads(payload.decode("utf-8"))

    def test_get_forwards_path_and_headers(self) -> None:
        data = self._request("GET", "/healthz?x=1", headers={"X-Test": "tailnet"})
        self.assertEqual(data["method"], "GET")
        self.assertEqual(data["path"], "/healthz?x=1")
        self.assertEqual(data["host"], f"127.0.0.1:{self.proxy_port}")
        self.assertEqual(data["x_test"], "tailnet")

    def test_post_body_forwarded(self) -> None:
        data = self._request("POST", "/api/v1/ping", body=b'{"hello":"world"}', headers={"Content-Type": "application/json"})
        self.assertEqual(data["method"], "POST")
        self.assertEqual(data["body"], '{"hello":"world"}')

    def test_concurrent_connections(self) -> None:
        errors: list[Exception] = []

        def worker(idx: int) -> None:
            try:
                data = self._request("GET", f"/c/{idx}")
                if data["path"] != f"/c/{idx}":
                    raise AssertionError(f"路径串线: {data}")
            except Exception as exc:  # noqa: BLE001
                errors.append(exc)

        threads = [threading.Thread(target=worker, args=(i,)) for i in range(8)]
        for thread in threads:
            thread.start()
        for thread in threads:
            thread.join(timeout=10)
        self.assertEqual(errors, [])

    def test_sigterm_releases_listener(self) -> None:
        self.proxy.send_signal(signal.SIGTERM)
        self.assertEqual(self.proxy.wait(timeout=3), 0)
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
            sock.settimeout(0.5)
            self.assertNotEqual(sock.connect_ex(("127.0.0.1", self.proxy_port)), 0, "SIGTERM 后端口仍在监听")

    def test_rejects_wildcard_bind(self) -> None:
        result = subprocess.run(
            [sys.executable, SCRIPT, "--bind", "0.0.0.0", "--forward", f"{free_port()}={self.upstream_port}"],
            capture_output=True,
            text=True,
            timeout=5,
            check=False,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("拒绝绑定通配地址", result.stderr)


if __name__ == "__main__":
    unittest.main()
