import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  ALL_ROUTES,
  CUSTOMER_ROUTES,
  HOME_ROUTE_PATH,
  MERCHANT_LOGIN_ROUTE_PATH,
  MERCHANT_ROUTES,
  findRoute,
  getRoute,
  sectionOf,
} from './routes.ts';

const srcRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const miniappRoot = path.resolve(srcRoot, '..');

test('路由清单：18 个页面，customer 6 个 + merchant 12 个，首页在首位', () => {
  assert.equal(CUSTOMER_ROUTES.length, 6);
  assert.equal(MERCHANT_ROUTES.length, 12);
  assert.equal(ALL_ROUTES.length, 18);
  assert.equal(ALL_ROUTES[0]?.path, HOME_ROUTE_PATH);
  assert.equal(HOME_ROUTE_PATH, 'pages/customer/home/index');
  assert.equal(MERCHANT_LOGIN_ROUTE_PATH, 'pages/merchant/login/index');
  assert.equal(sectionOf(HOME_ROUTE_PATH), 'customer');
  assert.equal(sectionOf(MERCHANT_LOGIN_ROUTE_PATH), 'merchant');
});

test('路由清单：路径唯一、格式符合 pages/<section>/<name>/index、标题非空', () => {
  const paths = new Set<string>();
  for (const route of ALL_ROUTES) {
    assert.ok(!paths.has(route.path), `重复路由：${route.path}`);
    paths.add(route.path);
    assert.match(route.path, /^pages\/(customer|merchant)\/[a-z-]+\/index$/);
    assert.ok(route.title.trim().length > 0, `路由缺少标题：${route.path}`);
    assert.ok(route.description.trim().length > 0, `路由缺少说明：${route.path}`);
    assert.equal(route.path.startsWith(`pages/${route.section}/`), true);
  }
});

test('findRoute / getRoute：命中返回定义，未登记抛出错误', () => {
  const login = findRoute(MERCHANT_LOGIN_ROUTE_PATH);
  assert.equal(login?.title, '商户登录');
  assert.equal(findRoute('pages/customer/unknown/index'), undefined);
  assert.throws(() => getRoute('pages/customer/unknown/index'), /未登记/);
});

test('每个路由在 src/pages 下都有对应的 index.tsx 与 index.config.ts', () => {
  for (const route of ALL_ROUTES) {
    const pageTsx = path.join(srcRoot, `${route.path}.tsx`);
    const pageConfig = path.join(srcRoot, `${route.path}.config.ts`);
    assert.equal(fs.existsSync(pageTsx), true, `缺少页面文件：${pageTsx}`);
    assert.equal(fs.existsSync(pageConfig), true, `缺少页面配置：${pageConfig}`);
    const configText = fs.readFileSync(pageConfig, 'utf8');
    assert.ok(configText.includes('definePageConfig'), `${pageConfig} 应使用 definePageConfig`);
    assert.ok(configText.includes(route.title), `${pageConfig} 标题应与路由定义一致`);
  }
});

test('app.config.ts 的 pages 与 ALL_ROUTES 完全一致且顺序相同', () => {
  const appConfigText = fs.readFileSync(path.join(srcRoot, 'app.config.ts'), 'utf8');
  const match = appConfigText.match(/pages:\s*\[([\s\S]*?)\]/);
  assert.ok(match, 'app.config.ts 应包含 pages 数组');
  const pages = [...match[1]!.matchAll(/'([^']+)'/g)].map((item) => item[1]);
  assert.deepEqual(
    pages,
    ALL_ROUTES.map((route) => route.path),
  );
});

test('页面与服务层不直接手写 fetch（统一经 api-client）', () => {
  const files: string[] = [];
  const walk = (dir: string) => {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        walk(full);
      } else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.endsWith('.test.ts')) {
        files.push(full);
      }
    }
  };
  walk(srcRoot);

  const stripComments = (content: string): string =>
    content.replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:])\/\/.*$/gm, '$1');
  const rawFetchPattern = /\bfetch\s*\(|Taro\.request\s*\(/;
  for (const file of files) {
    const rel = path.relative(srcRoot, file);
    const content = stripComments(fs.readFileSync(file, 'utf8'));
    // 仅允许 api.ts（Taro.request 适配）与 miniapp-api.ts（工厂注入）出现底层请求调用。
    if (rel === path.join('services', 'api.ts') || rel === path.join('services', 'miniapp-api.ts')) {
      continue;
    }
    assert.equal(rawFetchPattern.test(content), false, `${rel} 不应直接调用 fetch/Taro.request`);
  }
  // 页面中不得直接写请求路径字符串或直接调用 fetch（统一经 services/api 的 api-client 方法）。
  for (const file of files) {
    const rel = path.relative(srcRoot, file);
    if (!rel.startsWith('pages/')) continue;
    const content = stripComments(fs.readFileSync(file, 'utf8'));
    assert.equal(/\bfetch\s*\(|\bTaro\s*\.\s*request\b/.test(content), false, `${rel} 不应直接调用 fetch`);
    assert.equal(content.includes("'/healthz'") || content.includes('"/healthz"'), false, `${rel} 不应散落接口路径`);
  }
  // 首页必须经 services/api 的 fetchHealth 调用 /healthz。
  const homePage = fs.readFileSync(path.join(srcRoot, 'pages/customer/home/index.tsx'), 'utf8');
  assert.ok(homePage.includes("from '../../../services/api'"));
  assert.ok(homePage.includes('fetchHealth('));
});

test('miniapp 目录不含 .env 真实文件（仅允许 .env.example）', () => {
  const entries = fs.readdirSync(miniappRoot);
  const envFiles = entries.filter((name) => name === '.env' || (name.startsWith('.env.') && name !== '.env.example'));
  assert.deepEqual(envFiles, []);
  assert.ok(entries.includes('.env.example'));
});
