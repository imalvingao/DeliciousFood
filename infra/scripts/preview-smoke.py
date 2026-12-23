#!/usr/bin/env python3
"""本地容器化验收预览冒烟检查（I74-182）。

读取 `.multica/preview-<env>.info` 中的实际入口地址（启用 Tailscale 时为 Tailscale IP 地址），验证：
  1. 入口地址使用实际 Tailscale 地址（非 localhost），运营后台边缘与 H5 入口健康检查、页面 HTML 与首屏静态资源经该地址可访问；
  2. 平台运营 / 商户 / 顾客三个测试角色可通过真实登录接口登录；
  3. 顾客→商户业务路径：顾客创建预订（Mock 支付）→ Mock 支付确认 → 商户确认订单 → 商户核销；
  4. 分享卡链接（API landing_url、H5 分享卡入口）使用实际 Tailscale 地址而非 localhost，且经 Tailscale 入口可解析；
  5. 明确标记的降级项：AI 助手降级（AI_PROVIDER 为空）、微信渠道未配置。

用法（仓库根目录）：
  python3 infra/scripts/preview-smoke.py [env-name]
默认 env-name=local-preview；不打印任何密码/令牌。
"""

from __future__ import annotations

import html.parser
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

REPO_ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

MAIN_SESSION_ID = "01JT12MAINSESS000000000000"
MAIN_SLOT_ID = "01JT12SLOTMAIN100000000000"
MAIN_MENU_ITEM_ID = "01JT12MENUMAIN100000000000"

PLATFORM_USERNAME = "TEST_platform_admin"
PLATFORM_PASSWORD = "TEST_Platform#Passw0rd"
MERCHANT_USERNAME = "TEST_merchant_owner"
MERCHANT_PASSWORD = "TEST_Merchant#Passw0rd"
CUSTOMER_USERNAME = "TEST_customer"
CUSTOMER_PASSWORD = "TEST_Customer#Passw0rd"


class CheckError(RuntimeError):
    pass


class _AssetParser(html.parser.HTMLParser):
    """提取首屏 HTML 引用的 script/stylesheet/modulepreload 资源。"""

    def __init__(self) -> None:
        super().__init__()
        self.refs: list[str] = []

    def handle_starttag(self, tag: str, attrs) -> None:
        attrs_map = dict(attrs)
        if tag == "script" and attrs_map.get("src"):
            self.refs.append(attrs_map["src"])
        elif tag == "link":
            rels = (attrs_map.get("rel") or "").lower().split()
            href = attrs_map.get("href")
            if href and ("stylesheet" in rels or "modulepreload" in rels or "preload" in rels):
                self.refs.append(href)


# 直接连接目标地址，避免环境中的 HTTP_PROXY 把 Tailscale 内网请求转发到代理。
_OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def request(method: str, url: str, payload=None, headers=None, expect=200):
    data = None
    hdrs = {"Accept": "application/json, text/html;q=0.9, */*;q=0.8"}
    if headers:
        hdrs.update(headers)
    if payload is not None:
        data = json.dumps(payload).encode("utf-8")
        hdrs["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, headers=hdrs, method=method)
    try:
        with _OPENER.open(req, timeout=20) as resp:
            status = resp.status
            body = resp.read()
            ctype = resp.headers.get("Content-Type", "")
    except urllib.error.HTTPError as exc:
        status = exc.code
        body = exc.read()
        ctype = exc.headers.get("Content-Type", "") if exc.headers else ""
    except Exception as exc:  # noqa: BLE001
        raise CheckError(f"{method} {url} 请求失败: {exc}") from exc
    if expect is not None and status not in (expect if isinstance(expect, (tuple, list)) else (expect,)):
        snippet = body[:300].decode("utf-8", "replace")
        raise CheckError(f"{method} {url} 状态码 {status}（期望 {expect}）: {snippet}")
    return status, ctype, body


def json_request(method: str, url: str, payload=None, token: str | None = None, expect=200, headers=None):
    hdrs = dict(headers or {})
    if token:
        hdrs["Authorization"] = f"Bearer {token}"
    _, _, body = request(method, url, payload=payload, headers=hdrs, expect=expect)
    return json.loads(body.decode("utf-8"))


def read_info(env_name: str) -> dict[str, str]:
    path = os.path.join(REPO_ROOT, ".multica", f"preview-{env_name}.info")
    if not os.path.isfile(path):
        raise CheckError(f"找不到验收信息文件: {path}（请先 multica env start local-preview）")
    info: dict[str, str] = {}
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            key, value = line.split("=", 1)
            info[key.strip()] = value.strip()
    return info


def main() -> int:
    env_name = sys.argv[1] if len(sys.argv) > 1 else os.environ.get("MULTICA_ENVIRONMENT", "local-preview")
    info = read_info(env_name)
    admin_base = info["admin_url"].rstrip("/")
    h5_base = info["h5_url"].rstrip("/")
    tailnet_ip = info.get("tailnet_ip", "")
    merchant_id = info["merchant_id"]
    share_token = info["share_token"]

    results: list[tuple[bool, str, str]] = []

    def check(name: str, fn):
        try:
            detail = fn()
            results.append((True, name, str(detail or "")))
        except Exception as exc:  # noqa: BLE001
            results.append((False, name, str(exc)))

    def assert_entry_origin(base: str, label: str) -> str:
        parsed = urllib.parse.urlparse(base)
        if parsed.scheme != "http" or not parsed.hostname:
            raise CheckError(f"{label} 地址格式异常: {base}")
        if parsed.hostname in ("localhost", "127.0.0.1", "::1"):
            if tailnet_ip:
                raise CheckError(f"{label} 仍指向本机地址 {parsed.hostname}（应使用 Tailscale 地址 {tailnet_ip}）")
            return f"本机回退 host={parsed.hostname}:{parsed.port}"
        if tailnet_ip and parsed.hostname != tailnet_ip:
            raise CheckError(f"{label} host={parsed.hostname} 与 info 中 tailnet_ip={tailnet_ip} 不一致")
        return f"host={parsed.hostname}:{parsed.port}"

    def verify_assets(base: str, label: str) -> str:
        _, _, body = request("GET", f"{base}/", headers={"Accept": "text/html"})
        text = body.decode("utf-8", "replace")
        for bad in ("http://localhost", "http://127.0.0.1", "//localhost", "//127.0.0.1"):
            if bad in text:
                raise CheckError(f"{label} 首页 HTML 含本机硬编码地址: {bad}")
        parser = _AssetParser()
        parser.feed(text)
        if not parser.refs:
            raise CheckError(f"{label} 首页 HTML 未发现可校验的静态资源")
        checked: set[str] = set()
        for ref in parser.refs:
            if ref.startswith(("data:", "blob:")):
                continue
            asset_url = urllib.parse.urljoin(f"{base}/", ref)
            parsed = urllib.parse.urlparse(asset_url)
            if parsed.hostname in ("localhost", "127.0.0.1", "::1"):
                raise CheckError(f"{label} 静态资源仍引用本机地址: {ref}")
            if tailnet_ip and parsed.hostname != tailnet_ip:
                raise CheckError(f"{label} 静态资源 host={parsed.hostname} 与 Tailscale 地址 {tailnet_ip} 不一致: {ref}")
            request("GET", asset_url, headers={"Accept": "*/*"})
            checked.add(ref)
        return f"HTML {len(body)} bytes，{len(checked)} 项首屏静态资源经 {urllib.parse.urlparse(base).hostname} 均 HTTP 200"

    # ---- 0. 入口地址（跨机 Tailscale / 本机回退） ----
    check(
        "入口地址使用实际 Tailscale 地址（非 localhost）",
        lambda: f"{assert_entry_origin(admin_base, 'admin_url')}; {assert_entry_origin(h5_base, 'h5_url')}",
    )

    # ---- 1. 健康检查与页面 ----
    check("运营后台边缘 /healthz", lambda: json_request("GET", f"{admin_base}/healthz").get("status"))
    check(
        "运营后台边缘 /readyz（db=ok）",
        lambda: json_request("GET", f"{admin_base}/readyz").get("checks", {}).get("db"),
    )
    check("运营后台 /api/healthz（/api 前缀剥离）", lambda: json_request("GET", f"{admin_base}/api/healthz").get("status"))

    def admin_page() -> str:
        _, _, body = request("GET", f"{admin_base}/", headers={"Accept": "text/html"})
        text = body.decode("utf-8", "replace")
        if "<!doctype html" not in text.lower() or "root" not in text:
            raise CheckError("运营后台首页不是预期 SPA HTML")
        return f"{len(body)} bytes"

    check("运营后台 / 返回 SPA HTML", admin_page)

    def admin_login_page() -> str:
        _, _, body = request("GET", f"{admin_base}/login", headers={"Accept": "text/html"})
        text = body.decode("utf-8", "replace")
        if "<!doctype html" not in text.lower():
            raise CheckError("/login 未返回 SPA HTML（history fallback 失败）")
        return "SPA fallback 正常"

    check("运营后台 /login 页面", admin_login_page)

    check("H5 /healthz", lambda: json_request("GET", f"{h5_base}/healthz").get("status"))
    check("H5 /api/healthz 反代 API", lambda: json_request("GET", f"{h5_base}/api/healthz").get("status"))
    check("H5 /readyz 反代 API（db=ok）", lambda: json_request("GET", f"{h5_base}/readyz").get("checks", {}).get("db"))

    def h5_page() -> str:
        _, _, body = request("GET", f"{h5_base}/", headers={"Accept": "text/html"})
        text = body.decode("utf-8", "replace")
        if "<!doctype html" not in text.lower():
            raise CheckError("H5 首页不是 HTML")
        return f"{len(body)} bytes"

    check("H5 / 返回 SPA HTML", h5_page)

    def h5_route() -> str:
        _, _, body = request("GET", f"{h5_base}/pages/customer/home/index", headers={"Accept": "text/html"})
        text = body.decode("utf-8", "replace")
        if "<!doctype html" not in text.lower():
            raise CheckError("H5 路由回退失败，未返回 index.html")
        return "SPA fallback 正常"

    check("H5 /pages/customer/home/index 路由回退", h5_route)

    def h5_share_link() -> str:
        url = info.get("h5_customer_url") or f"{h5_base}/pages/customer/home/index?share_token={share_token}"
        parsed = urllib.parse.urlparse(url)
        if parsed.hostname in ("localhost", "127.0.0.1", "::1"):
            raise CheckError(f"分享卡入口仍使用本机地址: {parsed.hostname}")
        if tailnet_ip and parsed.hostname != tailnet_ip:
            raise CheckError(f"分享卡入口 host={parsed.hostname} 不是 Tailscale 地址 {tailnet_ip}")
        if not url.startswith(f"{h5_base}/pages/customer/home/index"):
            raise CheckError("分享卡入口前缀与 H5 Tailscale 地址不一致")
        _, _, body = request("GET", url, headers={"Accept": "text/html"})
        if "<!doctype html" not in body.decode("utf-8", "replace").lower():
            raise CheckError("分享卡入口页面不可访问")
        return f"分享卡入口页面可访问（host={parsed.hostname}）"

    check("H5 分享卡验收入口", h5_share_link)
    check("运营后台首屏静态资源（Tailscale 入口）", lambda: verify_assets(admin_base, "运营后台"))
    check("H5 首屏静态资源（Tailscale 入口）", lambda: verify_assets(h5_base, "H5"))

    # ---- 2. 三角色真实登录 ----
    tokens: dict[str, str] = {}

    def login_platform() -> str:
        body = json_request(
            "POST",
            f"{admin_base}/api/v1/auth/login",
            {"provider": "password", "username": PLATFORM_USERNAME, "password": PLATFORM_PASSWORD},
        )
        token = body.get("access_token") or ""
        if not token:
            raise CheckError("未返回 access_token")
        me = json_request("GET", f"{admin_base}/api/v1/auth/me", token=token)
        roles = me.get("roles") or []
        if "platform_admin" not in roles:
            raise CheckError(f"平台运营账号角色不含 platform_admin: {roles}")
        tokens["platform"] = token
        return f"roles={roles}"

    check("平台运营登录（TEST_platform_admin）", login_platform)

    def login_merchant() -> str:
        body = json_request(
            "POST",
            f"{h5_base}/api/v1/auth/login",
            {"provider": "password", "username": MERCHANT_USERNAME, "password": MERCHANT_PASSWORD},
        )
        token = body.get("access_token") or ""
        ctx = body.get("merchant_context") or {}
        if not token or ctx.get("merchant_id") != merchant_id:
            raise CheckError(f"商户登录上下文异常: merchant_id={ctx.get('merchant_id')}")
        tokens["merchant"] = token
        return f"merchant_id={merchant_id}"

    check("商户登录（TEST_merchant_owner）", login_merchant)

    def login_customer() -> str:
        body = json_request(
            "POST",
            f"{h5_base}/api/v1/auth/login",
            {"provider": "password", "username": CUSTOMER_USERNAME, "password": CUSTOMER_PASSWORD},
        )
        token = body.get("access_token") or ""
        if not token:
            raise CheckError("未返回 access_token")
        tokens["customer"] = token
        return "登录成功"

    check("顾客登录（TEST_customer）", login_customer)

    def share_card_tailnet_origin() -> str:
        if "merchant" not in tokens:
            raise CheckError("商户未登录，无法生成分享卡")
        card = json_request(
            "POST",
            f"{admin_base}/api/v1/merchant/share-cards",
            {"merchant_id": merchant_id, "session_id": MAIN_SESSION_ID, "channel": "miniapp"},
            token=tokens["merchant"],
            expect=201,
        )
        token = card.get("token") or ""
        landing_url = card.get("landing_url") or ""
        image_url = card.get("image_url") or ""
        if not token or not landing_url or not image_url:
            raise CheckError("分享卡响应缺少 token/landing_url/image_url")
        for label, url in (("landing_url", landing_url), ("image_url", image_url)):
            parsed = urllib.parse.urlparse(url)
            if parsed.hostname in ("localhost", "127.0.0.1", "::1"):
                raise CheckError(f"分享卡 {label} 仍使用本机地址: {parsed.hostname}")
            if tailnet_ip and parsed.hostname != tailnet_ip:
                raise CheckError(f"分享卡 {label} host={parsed.hostname} 不是 Tailscale 地址 {tailnet_ip}")
        if not landing_url.startswith(f"{admin_base}/share/"):
            raise CheckError("分享卡 landing_url 前缀与运营后台 Tailscale 地址不一致")
        resolved = json_request("POST", f"{h5_base}/api/v1/share-cards/{token}/resolve", {})
        if not resolved.get("valid"):
            raise CheckError("新分享卡经 H5 Tailscale 入口解析无效")
        return f"landing_url host={urllib.parse.urlparse(landing_url).hostname}；经 H5 入口解析 valid=true"

    check("分享卡链接使用实际 Tailscale 地址（非 localhost）", share_card_tailnet_origin)

    # ---- 3. 顾客 → 商户业务路径（Mock 支付 + 确认 + 核销）----
    booking: dict = {}

    def customer_booking() -> str:
        key = f"preview-smoke-{int(time.time() * 1000)}"
        body = json_request(
            "POST",
            f"{h5_base}/api/v1/bookings",
            {
                "session_id": MAIN_SESSION_ID,
                "slot_id": MAIN_SLOT_ID,
                "party_size": 2,
                "contact_name": "TEST_验收顾客",
                "contact_phone": "13800138000",
                "remark": "TEST_预览冒烟",
                "items": [{"session_menu_item_id": MAIN_MENU_ITEM_ID, "qty": 1}],
                "idempotency_key": key,
            },
            token=tokens["customer"],
            expect=201,
            headers={"Idempotency-Key": key},
        )
        booking["id"] = body["booking"]["id"]
        booking["no"] = body["booking"]["booking_no"]
        booking["payment_id"] = (body.get("payment") or {}).get("payment_id")
        if not booking["payment_id"]:
            raise CheckError("预订响应缺少 payment.payment_id")
        return f"booking_no={booking['no']}"

    check("顾客创建预订（TEST_主流程夜宵场，Mock 支付待确认）", customer_booking)

    def mock_pay() -> str:
        body = json_request(
            "POST",
            f"{h5_base}/api/v1/payments/{booking['payment_id']}/mock-confirm",
            {},
            token=tokens["customer"],
        )
        if body.get("status") != "paid":
            raise CheckError(f"Mock 支付返回状态异常: {body.get('status')}")
        return "status=paid（Mock 支付）"

    check("顾客 Mock 支付确认", mock_pay)

    def merchant_confirm() -> str:
        body = json_request(
            "POST",
            f"{h5_base}/api/v1/merchant/orders/{booking['id']}/confirm",
            {},
            token=tokens["merchant"],
        )
        return f"status={body.get('status') or body.get('booking', {}).get('status') or 'ok'}"

    check("商户确认订单", merchant_confirm)

    def merchant_redeem() -> str:
        body = json_request(
            "POST",
            f"{h5_base}/api/v1/bookings/{booking['id']}/redeem",
            {"code": booking["no"]},
            token=tokens["merchant"],
        )
        return f"核销响应状态={body.get('status') or body.get('booking', {}).get('status') or 'ok'}"

    check("商户核销订单（订单号）", merchant_redeem)

    def duplicate_redeem_blocked() -> str:
        hdrs = {"Authorization": f"Bearer {tokens['merchant']}", "Content-Type": "application/json"}
        status, _, body = request(
            "POST",
            f"{h5_base}/api/v1/bookings/{booking['id']}/redeem",
            {"code": booking["no"]},
            headers=hdrs,
            expect=None,
        )
        if status != 409:
            raise CheckError(f"重复核销应返回 409，实际 {status}: {body[:200]!r}")
        return "重复核销 409（幂等保护正常）"

    check("重复核销被拒绝", duplicate_redeem_blocked)

    # ---- 4. 降级与 Mock 明确标记 ----
    def ai_degraded() -> str:
        body = json_request("GET", f"{h5_base}/api/v1/ai/status", token=tokens["platform"])
        status = body.get("status")
        if status != "degraded":
            raise CheckError(f"AI 状态应为 degraded（AI_PROVIDER 为空），实际: {status}")
        return f"status=degraded（AI 助手降级，reason={body.get('reason')}）"

    check("AI 助手降级标记", ai_degraded)

    def mock_channel_marked() -> str:
        body = json_request("GET", f"{h5_base}/api/v1/channels")
        items = body if isinstance(body, list) else body.get("items", [])
        mock = next((c for c in items if c.get("code") == "mock"), None)
        if not mock:
            raise CheckError("未返回 mock 渠道能力矩阵")
        detail = (mock.get("capability_details") or {}).get("payment") or {}
        if detail.get("status") != "sandbox":
            raise CheckError(f"mock 支付能力应标记 sandbox，实际: {detail}")
        return f"mock payment status={detail.get('status')}（Mock 支付，非真实支付）"

    check("Mock 支付明确标记（非真实支付）", mock_channel_marked)

    def wechat_unauthorized() -> str:
        body = json_request("GET", f"{h5_base}/api/v1/channels")
        items = body if isinstance(body, list) else body.get("items", [])
        wechat = next((c for c in items if c.get("code") == "wechat"), None)
        if not wechat:
            raise CheckError("未返回 wechat 渠道能力矩阵")
        details = wechat.get("capability_details") or {}
        login_status = (details.get("login") or {}).get("status")
        payment_status = (details.get("payment") or {}).get("status")
        if login_status != "unauthorized" or payment_status != "unauthorized":
            raise CheckError(f"wechat 登录/支付应为 unauthorized，实际 login={login_status}, payment={payment_status}")
        return f"wechat login={login_status}, payment={payment_status}（未配置真实微信参数，不宣称可用）"

    check("微信渠道未授权降级（不宣称真实微信可用）", wechat_unauthorized)

    failed = 0
    print("=== I74-182 本地容器化验收预览冒烟结果 ===")
    for ok, name, detail in results:
        mark = "PASS" if ok else "FAIL"
        if not ok:
            failed += 1
        print(f"[{mark}] {name}: {detail}")
    print(f"--- 合计 {len(results) - failed} passed / {failed} failed ---")
    return 1 if failed else 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except CheckError as exc:
        print(f"[preview-smoke] 错误: {exc}", file=sys.stderr)
        sys.exit(1)
