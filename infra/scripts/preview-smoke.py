#!/usr/bin/env python3
"""本地容器化验收预览冒烟检查（I74-182 / I74-183 新改版复验）。

读取 `.multica/preview-<env>.info` 中的实际入口地址（启用 Tailscale 时为 Tailscale IP 地址），验证：
  1. 版本标识：info 与 H5 `/preview-version.json` 均标记已验提交 462a552082a07264d72519d8b7e502a9cf0dd53b；
  2. 入口地址使用实际 Tailscale 地址（非 localhost），运营后台边缘与 H5 入口健康检查、页面 HTML 与首屏静态资源经该地址可访问；
  3. 平台运营 / 商户 / 顾客三个测试角色可通过真实登录接口登录；
  4. 分享卡链接（API landing_url、H5 分享卡入口）使用实际 Tailscale H5 地址而非 localhost，且经 Tailscale 入口可解析；
  5. 顾客→商户业务路径（I74-183 新改版）：
     顾客创建预订 → Mock 支付确认 → paid 立即生成核销码 → 二维码落地地址为 H5 Tailscale 地址且页面可打开
     → 商户扫码查询（paid 需显式确认接单） → 确认接单并核销（同一事务） → 双方同步 → 重复核销 409；
     以及 confirmed 订单扫码查询 → 直接确认核销 → 重复核销 409；
  6. 明确标记的降级项：AI 助手降级（AI_PROVIDER 为空）、微信渠道未配置、Mock 支付非真实支付。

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

EXPECTED_APP_COMMIT = "462a552082a07264d72519d8b7e502a9cf0dd53b"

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
        self.scripts: list[str] = []

    def handle_starttag(self, tag: str, attrs) -> None:
        attrs_map = dict(attrs)
        if tag == "script" and attrs_map.get("src"):
            self.refs.append(attrs_map["src"])
            self.scripts.append(attrs_map["src"])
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
            final_url = resp.geturl()
    except urllib.error.HTTPError as exc:
        status = exc.code
        body = exc.read()
        ctype = exc.headers.get("Content-Type", "") if exc.headers else ""
        final_url = url
    except Exception as exc:  # noqa: BLE001
        raise CheckError(f"{method} {url} 请求失败: {exc}") from exc
    if expect is not None and status not in (expect if isinstance(expect, (tuple, list)) else (expect,)):
        snippet = body[:300].decode("utf-8", "replace")
        raise CheckError(f"{method} {url} 状态码 {status}（期望 {expect}）: {snippet}")
    return status, ctype, body, final_url


def json_request(method: str, url: str, payload=None, token: str | None = None, expect=200, headers=None):
    hdrs = dict(headers or {})
    if token:
        hdrs["Authorization"] = f"Bearer {token}"
    _, _, body, _ = request(method, url, payload=payload, headers=hdrs, expect=expect)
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


def booking_status(detail: dict) -> str:
    booking = detail.get("booking") if isinstance(detail.get("booking"), dict) else detail
    return str(booking.get("status") or "")


def main() -> int:
    env_name = sys.argv[1] if len(sys.argv) > 1 else os.environ.get("MULTICA_ENVIRONMENT", "local-preview")
    info = read_info(env_name)
    admin_base = info["admin_url"].rstrip("/")
    h5_base = info["h5_url"].rstrip("/")
    tailnet_ip = info.get("tailnet_ip", "")
    merchant_id = info["merchant_id"]
    share_token = info["share_token"]
    app_commit = info.get("app_commit", "")
    h5_parsed = urllib.parse.urlparse(h5_base)
    admin_parsed = urllib.parse.urlparse(admin_base)
    expected_h5_host = tailnet_ip or "localhost"
    expected_h5_port = h5_parsed.port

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
        _, _, body, _ = request("GET", f"{base}/", headers={"Accept": "text/html"})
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
            status, _, asset_body, _ = request(
                "GET", asset_url, headers={"Accept": "*/*"}, expect=None
            )
            if status != 200 or not asset_body:
                raise CheckError(f"{label} 静态资源请求失败（status={status}）: {ref}")
            checked.add(ref)
        return f"HTML {len(body)} bytes，{len(checked)} 项首屏静态资源经 {urllib.parse.urlparse(base).hostname} 均 HTTP 200"

    # ---- 0. 版本标识与入口地址 ----
    def version_marker() -> str:
        if app_commit != EXPECTED_APP_COMMIT:
            raise CheckError(f"info app_commit={app_commit!r} 与已验提交 {EXPECTED_APP_COMMIT} 不一致")
        if "462a552" not in info.get("version", ""):
            raise CheckError(f"info version 标识异常: {info.get('version')!r}")
        version = json_request("GET", f"{h5_base}/preview-version.json")
        if version.get("commit") != EXPECTED_APP_COMMIT:
            raise CheckError(f"H5 /preview-version.json commit={version.get('commit')!r} 与已验提交不一致")
        return f"info={info.get('version')}；H5 /preview-version.json commit={version.get('commit')[:12]}…（app={version.get('app')}）"

    check("版本标识（已验提交 462a552，H5 运行时版本匹配）", version_marker)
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
        _, _, body, _ = request("GET", f"{admin_base}/", headers={"Accept": "text/html"})
        text = body.decode("utf-8", "replace")
        if "<!doctype html" not in text.lower() or "root" not in text:
            raise CheckError("运营后台首页不是预期 SPA HTML")
        return f"{len(body)} bytes"

    check("运营后台 / 返回 SPA HTML", admin_page)

    def admin_login_page() -> str:
        _, _, body, _ = request("GET", f"{admin_base}/login", headers={"Accept": "text/html"})
        text = body.decode("utf-8", "replace")
        if "<!doctype html" not in text.lower():
            raise CheckError("/login 未返回 SPA HTML（history fallback 失败）")
        return "SPA fallback 正常"

    check("运营后台 /login 页面", admin_login_page)

    check("H5 /healthz", lambda: json_request("GET", f"{h5_base}/healthz").get("status"))
    check("H5 /api/healthz 反代 API", lambda: json_request("GET", f"{h5_base}/api/healthz").get("status"))
    check("H5 /readyz 反代 API（db=ok）", lambda: json_request("GET", f"{h5_base}/readyz").get("checks", {}).get("db"))

    def h5_page() -> str:
        _, _, body, _ = request("GET", f"{h5_base}/", headers={"Accept": "text/html"})
        text = body.decode("utf-8", "replace")
        if "<!doctype html" not in text.lower():
            raise CheckError("H5 首页不是 HTML")
        return f"{len(body)} bytes"

    check("H5 / 返回 SPA HTML", h5_page)

    def h5_route() -> str:
        _, _, body, _ = request("GET", f"{h5_base}/pages/customer/home/index", headers={"Accept": "text/html"})
        text = body.decode("utf-8", "replace")
        if "<!doctype html" not in text.lower():
            raise CheckError("H5 路由回退失败，未返回 index.html")
        return "SPA fallback 正常"

    check("H5 /pages/customer/home/index 路由回退", h5_route)

    def h5_redeem_confirm_route() -> str:
        url = f"{h5_base}/pages/merchant/redeem-confirm/index?code=smoke-route-check"
        _, _, body, final_url = request("GET", url, headers={"Accept": "text/html"})
        if "<!doctype html" not in body.decode("utf-8", "replace").lower():
            raise CheckError("核销确认页路由未返回 SPA HTML")
        final_host = urllib.parse.urlparse(final_url).hostname
        if tailnet_ip and final_host != tailnet_ip:
            raise CheckError(f"核销确认页实际落到 host={final_host}（期望 {tailnet_ip}）")
        return f"SPA fallback 正常（host={final_host}）"

    check("H5 /pages/merchant/redeem-confirm/index 路由回退", h5_redeem_confirm_route)

    def h5_new_bundle_marker() -> str:
        _, _, body, _ = request("GET", f"{h5_base}/", headers={"Accept": "text/html"})
        parser = _AssetParser()
        parser.feed(body.decode("utf-8", "replace"))
        found = False
        for ref in parser.scripts:
            asset_url = urllib.parse.urljoin(f"{h5_base}/", ref)
            _, _, js_body, _ = request("GET", asset_url, headers={"Accept": "*/*"})
            text = js_body.decode("utf-8", "replace")
            if "redeem-confirm" in text:
                found = True
                break
        if not found:
            raise CheckError("H5 首屏脚本中未找到 I74-183 的 redeem-confirm 新流程页面")
        return "H5 首屏脚本包含 redeem-confirm 新流程路由"

    check("H5 产物包含 I74-183 新流程（redeem-confirm）", h5_new_bundle_marker)

    def h5_share_link() -> str:
        url = info.get("h5_customer_url") or f"{h5_base}/pages/customer/home/index?share_token={share_token}"
        parsed = urllib.parse.urlparse(url)
        if parsed.hostname in ("localhost", "127.0.0.1", "::1"):
            if tailnet_ip:
                raise CheckError(f"分享卡入口仍使用本机地址: {parsed.hostname}")
        if tailnet_ip and parsed.hostname != tailnet_ip:
            raise CheckError(f"分享卡入口 host={parsed.hostname} 不是 Tailscale 地址 {tailnet_ip}")
        if not url.startswith(f"{h5_base}/pages/customer/home/index"):
            raise CheckError("分享卡入口前缀与 H5 Tailscale 地址不一致")
        _, _, body, _ = request("GET", url, headers={"Accept": "text/html"})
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
                if tailnet_ip:
                    raise CheckError(f"分享卡 {label} 仍使用本机地址: {parsed.hostname}")
            if tailnet_ip and parsed.hostname != tailnet_ip:
                raise CheckError(f"分享卡 {label} host={parsed.hostname} 不是 Tailscale 地址 {tailnet_ip}")
        if not landing_url.startswith(f"{h5_base}/share/"):
            raise CheckError("分享卡 landing_url 前缀与 H5 Tailscale 地址不一致")
        resolved = json_request("POST", f"{h5_base}/api/v1/share-cards/{token}/resolve", {})
        if not resolved.get("valid"):
            raise CheckError("新分享卡经 H5 Tailscale 入口解析无效")
        _, _, body, final_url = request("GET", landing_url, headers={"Accept": "text/html"})
        if "<!doctype html" not in body.decode("utf-8", "replace").lower():
            raise CheckError("分享卡 landing_url 落地页面不可访问")
        resolved_host = urllib.parse.urlparse(final_url).hostname
        if tailnet_ip and resolved_host != tailnet_ip:
            raise CheckError(f"分享卡 landing_url 跳转后 host={resolved_host}（期望 {tailnet_ip}）")
        return f"landing_url host={urllib.parse.urlparse(landing_url).hostname}；经 H5 入口解析 valid=true 且可打开"

    check("分享卡链接使用实际 Tailscale H5 地址（非 localhost）", share_card_tailnet_origin)

    # ---- 3. 顾客 → 商户业务路径（I74-183：支付即出码 + 扫码确认核销）----
    booking: dict = {}

    def create_booking() -> dict:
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
                "remark": "TEST_预览冒烟-I74-183",
                "items": [{"session_menu_item_id": MAIN_MENU_ITEM_ID, "qty": 1}],
                "idempotency_key": key,
            },
            token=tokens["customer"],
            expect=201,
            headers={"Idempotency-Key": key},
        )
        created = {
            "id": body["booking"]["id"],
            "no": body["booking"]["booking_no"],
            "payment_id": (body.get("payment") or {}).get("payment_id"),
        }
        if not created["payment_id"]:
            raise CheckError("预订响应缺少 payment.payment_id")
        return created

    def customer_booking() -> str:
        booking.update(create_booking())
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
        detail = json_request("GET", f"{h5_base}/api/v1/bookings/{booking['id']}", token=tokens["customer"])
        if booking_status(detail) != "paid":
            raise CheckError(f"Mock 支付后订单状态应为 paid，实际: {booking_status(detail)}")
        return "status=paid（Mock 支付，订单 paid 待接单）"

    check("顾客 Mock 支付确认（Mock 支付，非真实支付）", mock_pay)

    def paid_immediate_redeem_code() -> str:
        body = json_request(
            "POST",
            f"{h5_base}/api/v1/bookings/{booking['id']}/redeem-token",
            {},
            token=tokens["customer"],
        )
        token = body.get("redeem_token") or ""
        payload = body.get("qr_payload") or ""
        if not token or len(token) < 100:
            raise CheckError(f"支付成功后未返回有效核销凭证（长度 {len(token)}）")
        if not payload or payload.startswith("dfredeem://"):
            raise CheckError(f"二维码 payload 异常: {payload[:60]!r}")
        parsed = urllib.parse.urlparse(payload)
        if parsed.scheme != "http":
            raise CheckError(f"预览二维码 payload 应为 HTTP 落地地址，实际 scheme={parsed.scheme}")
        if parsed.hostname in ("localhost", "127.0.0.1", "::1") and tailnet_ip:
            raise CheckError(f"二维码落地地址仍指向本机 {parsed.hostname}（应使用 Tailscale H5 地址 {tailnet_ip}）")
        if tailnet_ip and parsed.hostname != tailnet_ip:
            raise CheckError(f"二维码落地地址 host={parsed.hostname}（期望 Tailscale 地址 {tailnet_ip}）")
        if parsed.hostname != expected_h5_host or parsed.port != expected_h5_port:
            raise CheckError(f"二维码落地地址 host:port={parsed.hostname}:{parsed.port} 与 H5 入口不一致")
        if parsed.path != "/pages/merchant/redeem-confirm/index":
            raise CheckError(f"二维码落地路径异常: {parsed.path}")
        code_param = urllib.parse.parse_qs(parsed.query).get("code", [""])[0]
        if code_param != token:
            raise CheckError("二维码落地地址的 code 参数与 redeem_token 不一致")
        booking["redeem_token"] = token
        booking["qr_payload"] = payload
        return f"paid 立即出码：token 长度 {len(token)}；qr_payload host={parsed.hostname}:{parsed.port}{parsed.path}（code 匹配）"

    check("支付成功后立即生成核销码（paid 待接单可出码）", paid_immediate_redeem_code)

    def qr_landing_page() -> str:
        payload = booking.get("qr_payload") or ""
        if not payload:
            raise CheckError("未生成二维码 payload")
        _, _, body, final_url = request("GET", payload, headers={"Accept": "text/html"})
        if "<!doctype html" not in body.decode("utf-8", "replace").lower():
            raise CheckError("二维码落地页未返回 H5 SPA HTML")
        parsed = urllib.parse.urlparse(final_url)
        if parsed.hostname in ("localhost", "127.0.0.1", "::1") and tailnet_ip:
            raise CheckError(f"二维码落地页跳转到本机地址 {parsed.hostname}")
        if tailnet_ip and parsed.hostname != tailnet_ip:
            raise CheckError(f"二维码落地页最终 host={parsed.hostname}（期望 {tailnet_ip}）")
        return f"落地页可打开：host={parsed.hostname}:{parsed.port}{parsed.path}"

    check("二维码落地地址经 Tailscale H5 入口可打开（非 localhost）", qr_landing_page)

    def merchant_lookup_paid() -> str:
        token = booking.get("redeem_token") or ""
        body = json_request(
            "GET",
            f"{h5_base}/api/v1/merchant/redemptions/lookup?code={urllib.parse.quote(token, safe='')}",
            token=tokens["merchant"],
        )
        if (body.get("booking") or {}).get("id") != booking["id"]:
            raise CheckError("商户扫码查询返回的订单与顾客订单不一致")
        if body.get("can_redeem") is not False:
            raise CheckError(f"paid 待接单订单 lookup.can_redeem 应为 false，实际: {body.get('can_redeem')}")
        if body.get("requires_order_confirm") is not True:
            raise CheckError(f"paid 待接单订单 requires_order_confirm 应为 true，实际: {body.get('requires_order_confirm')}")
        return f"booking={booking['no']}；can_redeem=false，requires_order_confirm=true，reason={body.get('reason')}"

    check("商户扫码查询（paid 待接单需显式确认接单）", merchant_lookup_paid)

    def merchant_confirm_and_redeem() -> str:
        token = booking.get("redeem_token") or ""
        body = json_request(
            "POST",
            f"{h5_base}/api/v1/merchant/redemptions",
            {"redeem_token": token, "confirm_order": True},
            token=tokens["merchant"],
        )
        if booking_status(body) != "redeemed":
            raise CheckError(f"确认接单并核销后订单状态应为 redeemed，实际: {booking_status(body)}")
        if not body.get("redemption"):
            raise CheckError("核销响应缺少 redemption 记录")
        detail = json_request("GET", f"{h5_base}/api/v1/bookings/{booking['id']}", token=tokens["customer"])
        if booking_status(detail) != "redeemed" or not detail.get("redemption"):
            raise CheckError("顾客侧订单详情未同步为已核销")
        orders = json_request(
            "GET",
            f"{h5_base}/api/v1/merchant/orders?status=redeemed&page=1&page_size=100",
            token=tokens["merchant"],
        )
        items = orders.get("items") or []
        if not any(item.get("id") == booking["id"] and item.get("status") == "redeemed" for item in items):
            raise CheckError("商户订单列表未同步显示已核销订单")
        return "确认接单并核销成功；顾客详情与商户订单列表均同步 redeemed"

    check("商户确认接单并核销（paid→confirmed→redeemed 同一事务）", merchant_confirm_and_redeem)

    def duplicate_redeem_blocked() -> str:
        token = booking.get("redeem_token") or ""
        headers = {"Authorization": f"Bearer {tokens['merchant']}"}
        status, _, body, _ = request(
            "POST",
            f"{h5_base}/api/v1/merchant/redemptions",
            {"redeem_token": token, "confirm_order": True},
            headers=headers,
            expect=None,
        )
        if status != 409:
            raise CheckError(f"重复核销应返回 409，实际 {status}: {body[:200]!r}")
        try:
            code = json.loads(body.decode("utf-8")).get("code")
        except Exception:  # noqa: BLE001
            code = None
        if code and code != "ALREADY_REDEEMED":
            raise CheckError(f"重复核销错误码应为 ALREADY_REDEEMED，实际 {code}")
        return f"重复核销 409（{code or '冲突'}，幂等保护正常）"

    check("重复扫码/重复核销被拒绝（409）", duplicate_redeem_blocked)

    confirmed: dict = {}

    def merchant_confirmed_path() -> str:
        confirmed.update(create_booking())
        paid = json_request(
            "POST",
            f"{h5_base}/api/v1/payments/{confirmed['payment_id']}/mock-confirm",
            {},
            token=tokens["customer"],
        )
        if paid.get("status") != "paid":
            raise CheckError("第二单 Mock 支付状态异常")
        json_request(
            "POST",
            f"{h5_base}/api/v1/merchant/orders/{confirmed['id']}/confirm",
            {},
            token=tokens["merchant"],
        )
        token_body = json_request(
            "POST",
            f"{h5_base}/api/v1/bookings/{confirmed['id']}/redeem-token",
            {},
            token=tokens["customer"],
        )
        token = token_body.get("redeem_token") or ""
        if not token:
            raise CheckError("已确认订单未返回核销凭证")
        lookup = json_request(
            "GET",
            f"{h5_base}/api/v1/merchant/redemptions/lookup?code={urllib.parse.quote(token, safe='')}",
            token=tokens["merchant"],
        )
        if lookup.get("can_redeem") is not True or lookup.get("requires_order_confirm") is not False:
            raise CheckError(
                f"confirmed 订单 lookup 应 can_redeem=true/requires_order_confirm=false，实际: {lookup.get('can_redeem')}/{lookup.get('requires_order_confirm')}"
            )
        redeemed = json_request(
            "POST",
            f"{h5_base}/api/v1/merchant/redemptions",
            {"redeem_token": token},
            token=tokens["merchant"],
        )
        if booking_status(redeemed) != "redeemed" or not redeemed.get("redemption"):
            raise CheckError("confirmed 订单核销失败")
        status, _, body, _ = request(
            "POST",
            f"{h5_base}/api/v1/merchant/redemptions",
            {"redeem_token": token},
            headers={"Authorization": f"Bearer {tokens['merchant']}"},
            expect=None,
        )
        if status != 409:
            raise CheckError(f"confirmed 订单重复核销应返回 409，实际 {status}: {body[:200]!r}")
        return f"booking={confirmed['no']}；confirmed lookup 可核销 → 直接确认核销成功 → 重复 409"

    check("confirmed 订单扫码查询与直接确认核销（回归）", merchant_confirmed_path)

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
    print("=== I74-183 新改版（462a552）容器化验收预览冒烟结果 ===")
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
