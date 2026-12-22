#!/usr/bin/env node
/**
 * T12 Playwright E2E 用 H5 静态服务器：
 * - 托管 apps/miniapp/dist/h5（需先执行 pnpm --filter miniapp build:h5）；
 * - 将 /api/* 代理到 Go API（默认 http://127.0.0.1:18086），与 Taro devServer 代理语义一致；
 * - browser 路由模式：未命中静态文件的 GET 请求回退到 index.html。
 *
 * 环境变量：
 *   T12_E2E_WEB_PORT（默认 4173）
 *   T12_E2E_API_TARGET（默认 http://127.0.0.1:18086）
 */
import http from 'node:http';
import { createReadStream, existsSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const distRoot = path.resolve(scriptDir, '../dist/h5');
const port = Number(process.env.T12_E2E_WEB_PORT ?? 4173);
const apiTarget = new URL(process.env.T12_E2E_API_TARGET ?? 'http://127.0.0.1:18086');

const MIME_TYPES = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.ico': 'image/x-icon',
  '.woff': 'font/woff',
  '.woff2': 'font/woff2',
};

if (!existsSync(path.join(distRoot, 'index.html'))) {
  console.error(`[serve-h5] 未找到 H5 构建产物：${distRoot}/index.html，请先执行 pnpm --filter miniapp build:h5`);
  process.exit(1);
}

function proxyApi(req, res) {
  const upstreamPath = (req.url ?? '/').replace(/^\/api/, '') || '/';
  const headers = { ...req.headers, host: apiTarget.host };
  const proxyReq = http.request(
    {
      protocol: apiTarget.protocol,
      hostname: apiTarget.hostname,
      port: apiTarget.port,
      method: req.method,
      path: upstreamPath,
      headers,
    },
    (proxyRes) => {
      res.writeHead(proxyRes.statusCode ?? 502, proxyRes.headers);
      proxyRes.pipe(res);
    },
  );
  proxyReq.on('error', (error) => {
    res.writeHead(502, { 'content-type': 'application/json; charset=utf-8' });
    res.end(JSON.stringify({ error: 'BAD_GATEWAY', message: `代理到 API 失败：${error.message}` }));
  });
  req.pipe(proxyReq);
}

function serveStatic(req, res) {
  const url = new URL(req.url ?? '/', `http://127.0.0.1:${port}`);
  let pathname = decodeURIComponent(url.pathname);
  if (pathname === '/') {
    pathname = '/index.html';
  }
  let filePath = path.resolve(distRoot, `.${pathname}`);
  if (!filePath.startsWith(distRoot)) {
    res.writeHead(403);
    res.end('Forbidden');
    return;
  }
  let isFile = existsSync(filePath) && statSync(filePath).isFile();
  if (!isFile) {
    const acceptsHtml = (req.headers.accept ?? '').includes('text/html');
    const looksLikeAsset = /\.[a-z0-9]+$/i.test(pathname);
    if ((req.method === 'GET' || req.method === 'HEAD') && acceptsHtml && !looksLikeAsset) {
      filePath = path.join(distRoot, 'index.html');
      isFile = true;
    }
  }
  if (!isFile) {
    res.writeHead(404, { 'content-type': 'text/plain; charset=utf-8' });
    res.end('Not Found');
    return;
  }
  const contentType = MIME_TYPES[path.extname(filePath).toLowerCase()] ?? 'application/octet-stream';
  res.writeHead(200, { 'content-type': contentType, 'cache-control': 'no-store' });
  if (req.method === 'HEAD') {
    res.end();
    return;
  }
  createReadStream(filePath).pipe(res);
}

const server = http.createServer((req, res) => {
  const url = req.url ?? '/';
  if (url === '/api' || url.startsWith('/api/') || url.startsWith('/api?')) {
    proxyApi(req, res);
    return;
  }
  serveStatic(req, res);
});

server.listen(port, '127.0.0.1', () => {
  console.log(`[serve-h5] listening on http://127.0.0.1:${port} -> API ${apiTarget.origin}`);
});

function shutdown() {
  server.close(() => process.exit(0));
  setTimeout(() => process.exit(0), 1000).unref();
}
process.on('SIGTERM', shutdown);
process.on('SIGINT', shutdown);
