#!/usr/bin/env python3
"""Tailnet-only TCP 入口转发（I74-182）。

将宿主机 Tailscale IPv4 地址上的指定端口原样转发到仅监听 127.0.0.1 的预览入口
（运营后台/API 边缘 Caddy 与 H5 Nginx）。仅绑定传入的单个 Tailscale IP，绝不监听
0.0.0.0 / LAN / 公网；不修改 Tailscale Serve/Funnel 配置、ACL 或账户权限。

生命周期：由 preview-start.sh 作为 Multica environment 进程组的子进程启动，
preview-stop.sh 会终止该进程；TTL 到期时 daemon 终止整个进程组，进程退出即释放
Tailscale 地址上的监听端口，不会留下持久路由指向后续复用端口的服务。
"""

from __future__ import annotations

import argparse
import signal
import socket
import socketserver
import sys
import threading


class ForwardHandler(socketserver.BaseRequestHandler):
    """在客户端与 127.0.0.1 上游端口之间双向转发原始 TCP 字节（保留 Host 等 HTTP 头）。"""

    def handle(self) -> None:  # type: ignore[override]
        server: ForwardServer = self.server  # type: ignore[assignment]
        try:
            upstream = socket.create_connection(("127.0.0.1", server.upstream_port), timeout=10)
        except OSError:
            # 上游暂不可用（例如预览即将停止）：返回 502，避免浏览器长时间挂起。
            try:
                self.request.sendall(
                    b"HTTP/1.1 502 Bad Gateway\r\n"
                    b"Content-Type: text/plain; charset=utf-8\r\n"
                    b"Content-Length: 12\r\n"
                    b"Connection: close\r\n\r\n"
                    b"Bad Gateway\n"
                )
            except OSError:
                pass
            return

        upstream.settimeout(None)
        self.request.settimeout(None)

        def pipe(src: socket.socket, dst: socket.socket) -> None:
            try:
                while True:
                    chunk = src.recv(65536)
                    if not chunk:
                        break
                    dst.sendall(chunk)
            except OSError:
                pass
            finally:
                try:
                    dst.shutdown(socket.SHUT_WR)
                except OSError:
                    pass

        upstream_thread = threading.Thread(target=pipe, args=(self.request, upstream), daemon=True)
        upstream_thread.start()
        try:
            pipe(upstream, self.request)
            upstream_thread.join(timeout=2)
        finally:
            try:
                upstream.close()
            except OSError:
                pass


class ForwardServer(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True
    request_queue_size = 128
    address_family = socket.AF_INET

    def __init__(self, bind_ip: str, bind_port: int, upstream_port: int):
        self.upstream_port = upstream_port
        super().__init__((bind_ip, bind_port), ForwardHandler)

    def server_bind(self) -> None:
        # TCPServer.server_bind 默认会调用 socket.getfqdn（反向 DNS 可能很慢）；直接绑定地址。
        self.socket.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self.socket.bind(self.server_address)
        self.server_address = self.socket.getsockname()
        self.server_name = str(self.server_address[0])
        self.server_port = int(self.server_address[1])


def parse_forward(value: str) -> tuple[int, int]:
    try:
        bind_port_s, upstream_port_s = value.split("=", 1)
        bind_port = int(bind_port_s)
        upstream_port = int(upstream_port_s)
    except ValueError as exc:
        raise argparse.ArgumentTypeError(f"无效的 --forward 格式: {value!r}（应为 BIND_PORT=UPSTREAM_PORT）") from exc
    if not (1 <= bind_port <= 65535 and 1 <= upstream_port <= 65535):
        raise argparse.ArgumentTypeError(f"端口超出范围: {value!r}")
    return bind_port, upstream_port


def main() -> int:
    parser = argparse.ArgumentParser(description="Tailnet-only TCP forwarder for the local preview stack")
    parser.add_argument("--bind", required=True, help="Tailscale IPv4 address to listen on（禁止 0.0.0.0）")
    parser.add_argument(
        "--forward",
        action="append",
        default=[],
        type=parse_forward,
        metavar="BIND_PORT=UPSTREAM_PORT",
        help="转发规则，可重复；上游固定为 127.0.0.1",
    )
    parser.add_argument("--label", default="local-preview", help="日志中的项目标识（不含密钥）")
    args = parser.parse_args()

    if not args.bind or args.bind in ("0.0.0.0", "::", "*"):
        print("[tailnet-proxy] 错误：拒绝绑定通配地址，必须指定 Tailscale IPv4", file=sys.stderr, flush=True)
        return 2
    if not args.forward:
        print("[tailnet-proxy] 错误：至少需要一个 --forward", file=sys.stderr, flush=True)
        return 2

    servers: list[ForwardServer] = []
    try:
        for bind_port, upstream_port in args.forward:
            server = ForwardServer(args.bind, bind_port, upstream_port)
            servers.append(server)
            print(
                f"[tailnet-proxy] {args.label}: listening http://{args.bind}:{bind_port} -> 127.0.0.1:{upstream_port}",
                flush=True,
            )
    except OSError as exc:
        print(f"[tailnet-proxy] 错误：无法绑定 {args.bind} 端口: {exc}", file=sys.stderr, flush=True)
        for server in servers:
            server.server_close()
        return 1

    stop_event = threading.Event()

    def handle_signal(signum: int, _frame) -> None:
        print(f"[tailnet-proxy] 收到信号 {signum}，关闭 Tailscale 监听", flush=True)
        stop_event.set()

    signal.signal(signal.SIGTERM, handle_signal)
    signal.signal(signal.SIGINT, handle_signal)

    for server in servers:
        threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.2}, daemon=True).start()

    try:
        while not stop_event.wait(1):
            pass
    finally:
        for server in servers:
            server.shutdown()
            server.server_close()
        print("[tailnet-proxy] 已关闭监听", flush=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
