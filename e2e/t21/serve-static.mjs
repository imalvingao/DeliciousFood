#!/usr/bin/env node
/**
 * T21 Playwright E2E 静态服务器（同时用于 admin-web dist 与 miniapp dist/h5）：
 * - 托管 T21_E2E_DIST_DIR；
 * - 将 /api/* 代理到 T21_E2E_API_TARGET（去掉 /api 前缀，与 Vite/Taro devServer 代理一致）；
 * - 无扩展名的 GET/HEAD 请求回退到 index.html（SPA 路由）。
 */
import http from 'node:http';
import { createReadStream, existsSync, statSync } from 'node:fs';
import path from 'node:path';

const distRoot = path.resolve(process.env.T21_E2E_DIST_DIR ?? '');
const port = Number(process.env.T21_E2E_WEB_PORT ?? 4183);
const apiTarget = new URL(process.env.T21_E2E_API_TARGET ?? 'http://127.0.0.1:18087');

const MIME_TYPES = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.mjs': 'application/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.ico': 'image/x-icon',
  '.woff': 'font/woff',
  '.woff2': 'font/woff2',
  '.ttf': 'font/ttf',
  '.map': 'application/json; charset=utf-8',
};

if (!distRoot || !existsSync(path.join(distRoot, 'index.html'))) {
  console.error(`[t21-serve] 未找到构建产物：${distRoot}/index.html`);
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
  if (pathname === '/') pathname = '/index.html';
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
  console.log(`[t21-serve] ${distRoot} -> http://127.0.0.1:${port} (API ${apiTarget.origin})`);
});

function shutdown() {
  server.close(() => process.exit(0));
  setTimeout(() => process.exit(0), 1000).unref();
}
process.on('SIGTERM', shutdown);
process.on('SIGINT', shutdown);
