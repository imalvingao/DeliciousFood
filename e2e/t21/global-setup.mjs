/**
 * T21 Playwright E2E 全局准备/清理（admin-web 与 miniapp H5 共用）：
 * 1. 启动真实 Go API 与 worker（同一隔离 MySQL 库；T21_E2E_AI_PROVIDER=mock|degraded）；
 * 2. 分别托管 apps/admin-web/dist 与 apps/miniapp/dist/h5，并将 /api 代理到该 API；
 * 3. 测试结束后仅终止本次启动的精确子进程组并清理临时 blob 目录。
 *
 * 前置：隔离库已 migrate up 至 0009、完成 seed --prod 与 seed --test（生成 TEST_ 测试账号）；
 * 已构建 admin-web 与 miniapp H5 产物。预览命令见 apps/admin-web/README.md。
 *
 * 环境变量（均有本地隔离默认值，可用环境变量覆盖）：
 *   T21_E2E_AI_PROVIDER(mock|degraded) / T21_E2E_API_PORT(18087)
 *   T21_E2E_ADMIN_WEB_PORT(4183) / T21_E2E_MINIAPP_WEB_PORT(4184)
 *   T21_E2E_DATABASE_URL / T21_E2E_API_BIN / T21_E2E_WORKER_BIN / T21_E2E_GO_BIN
 *   T21_E2E_JWT_SECRET / T21_E2E_SESSION_SECRET / T21_E2E_MOCK_PAYMENT_SECRET
 *   T21_E2E_WORKER_POLL_INTERVAL(200ms) / T21_E2E_SKIP_BUILD_CHECK=1
 */
import { spawn } from 'node:child_process';
import { existsSync, mkdtempSync, rmSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(scriptDir, '../..');
const apiCwd = path.join(repoRoot, 'services/api');
const adminDist = path.join(repoRoot, 'apps/admin-web/dist');
const miniappDist = path.join(repoRoot, 'apps/miniapp/dist/h5');

const apiPort = Number(process.env.T21_E2E_API_PORT ?? 18087);
const adminPort = Number(process.env.T21_E2E_ADMIN_WEB_PORT ?? 4183);
const miniappPort = Number(process.env.T21_E2E_MINIAPP_WEB_PORT ?? 4184);
const apiOrigin = `http://127.0.0.1:${apiPort}`;

const aiMode = (process.env.T21_E2E_AI_PROVIDER ?? 'mock').trim().toLowerCase();
if (aiMode !== 'mock' && aiMode !== 'degraded') {
  throw new Error(`T21_E2E_AI_PROVIDER 仅支持 mock 或 degraded，当前为：${aiMode}`);
}
const aiProvider = aiMode === 'degraded' ? '' : 'mock';

const databaseUrl =
  process.env.T21_E2E_DATABASE_URL ??
  'mysql://deliciousfood:deliciousfood@tcp(127.0.0.1:3306)/deliciousfood_t21_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true';
const jwtSecret = process.env.T21_E2E_JWT_SECRET ?? 'test-secret-t21';
const sessionSecret = process.env.T21_E2E_SESSION_SECRET ?? 'test-session-t21';
const mockPaymentSecret = process.env.T21_E2E_MOCK_PAYMENT_SECRET ?? 'test-mock-secret-t21';

const children = [];
let blobDir = '';

function waitForHttp(url, label, timeoutMs = 60_000) {
  const startedAt = Date.now();
  return new Promise((resolve, reject) => {
    const attempt = async () => {
      if (Date.now() - startedAt > timeoutMs) {
        reject(new Error(`等待 ${label} 就绪超时：${url}`));
        return;
      }
      try {
        const response = await fetch(url);
        if (response.ok) {
          resolve();
          return;
        }
      } catch {
        // 尚未就绪
      }
      setTimeout(attempt, 250);
    };
    void attempt();
  });
}

function spawnService(name, command, args, options) {
  const child = spawn(command, args, {
    ...options,
    detached: process.platform !== 'win32',
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  let logs = '';
  const collect = (chunk) => {
    logs = `${logs}${chunk.toString()}`.slice(-8000);
  };
  child.stdout?.on('data', collect);
  child.stderr?.on('data', collect);
  child.on('exit', (code, signal) => {
    if (child.__stopping) return;
    console.error(`[t21-e2e] ${name} 提前退出（code=${code}, signal=${signal}）\n${logs}`);
  });
  child.__name = name;
  child.__logs = () => logs;
  children.push(child);
  return child;
}

function terminateService(child) {
  if (!child || child.exitCode !== null) return Promise.resolve();
  child.__stopping = true;
  return new Promise((resolve) => {
    const done = () => resolve();
    child.once('exit', done);
    try {
      if (process.platform !== 'win32' && child.pid) {
        process.kill(-child.pid, 'SIGTERM');
      } else {
        child.kill('SIGTERM');
      }
    } catch {
      done();
      return;
    }
    const timer = setTimeout(() => {
      try {
        if (process.platform !== 'win32' && child.pid) {
          process.kill(-child.pid, 'SIGKILL');
        } else {
          child.kill('SIGKILL');
        }
      } catch {
        // 已退出
      }
      resolve();
    }, 3000);
    timer.unref?.();
  });
}

async function teardown() {
  await Promise.all(children.reverse().map((child) => terminateService(child)));
  children.length = 0;
  if (blobDir) {
    rmSync(blobDir, { recursive: true, force: true });
    blobDir = '';
  }
}

export default async function globalSetup() {
  try {
    if (!existsSync(path.join(adminDist, 'index.html'))) {
      throw new Error(`缺少 admin-web 构建产物：${adminDist}/index.html，请先执行 pnpm --filter admin-web build`);
    }
    if (!existsSync(path.join(miniappDist, 'index.html'))) {
      throw new Error(`缺少 miniapp H5 构建产物：${miniappDist}/index.html，请先执行 pnpm --filter miniapp build:h5`);
    }

    blobDir = mkdtempSync(path.join(os.tmpdir(), 'df-t21-e2e-blobs-'));

    const apiBin = process.env.T21_E2E_API_BIN;
    const apiCommand = apiBin ?? process.env.T21_E2E_GO_BIN ?? 'go';
    const apiArgs = apiBin ? [] : ['run', './cmd/api'];
    const apiChild = spawnService('Go API', apiCommand, apiArgs, {
      cwd: apiCwd,
      env: {
        ...process.env,
        DATABASE_URL: databaseUrl,
        HTTP_ADDR: `127.0.0.1:${apiPort}`,
        APP_ENV: 'test',
        JWT_SECRET: jwtSecret,
        SESSION_SECRET: sessionSecret,
        PAYMENT_PROVIDER: 'mock',
        MOCK_PAYMENT_SECRET: mockPaymentSecret,
        PUBLIC_BASE_URL: apiOrigin,
        BLOB_STORE: 'local',
        BLOB_DIR: blobDir,
        AI_PROVIDER: aiProvider,
        LOG_LEVEL: 'warn',
      },
    });
    await waitForHttp(`${apiOrigin}/healthz`, 'Go API').catch((error) => {
      throw new Error(`${error.message}\n${apiChild.__logs()}`);
    });

    const workerBin = process.env.T21_E2E_WORKER_BIN;
    const workerCommand = workerBin ?? process.env.T21_E2E_GO_BIN ?? 'go';
    const workerArgs = workerBin ? [] : ['run', './cmd/worker'];
    const workerChild = spawnService('AI worker', workerCommand, workerArgs, {
      cwd: apiCwd,
      env: {
        ...process.env,
        DATABASE_URL: databaseUrl,
        APP_ENV: 'test',
        JWT_SECRET: jwtSecret,
        SESSION_SECRET: sessionSecret,
        PAYMENT_PROVIDER: 'mock',
        MOCK_PAYMENT_SECRET: mockPaymentSecret,
        AI_PROVIDER: aiProvider,
        WORKER_POLL_INTERVAL: process.env.T21_E2E_WORKER_POLL_INTERVAL ?? '200ms',
        LOG_LEVEL: 'warn',
      },
    });
    await new Promise((resolve) => setTimeout(resolve, 600));
    if (workerChild.exitCode !== null) {
      throw new Error(`AI worker 启动失败\n${workerChild.__logs()}`);
    }

    const adminWebChild = spawnService('admin-web 静态服务器', process.execPath, [path.join(scriptDir, 'serve-static.mjs')], {
      cwd: repoRoot,
      env: {
        ...process.env,
        T21_E2E_DIST_DIR: adminDist,
        T21_E2E_WEB_PORT: String(adminPort),
        T21_E2E_API_TARGET: apiOrigin,
      },
    });
    const adminOrigin = `http://127.0.0.1:${adminPort}`;
    await waitForHttp(`${adminOrigin}/`, 'admin-web 静态服务器').catch((error) => {
      throw new Error(`${error.message}\n${adminWebChild.__logs()}`);
    });

    const miniappWebChild = spawnService('miniapp H5 静态服务器', process.execPath, [path.join(scriptDir, 'serve-static.mjs')], {
      cwd: repoRoot,
      env: {
        ...process.env,
        T21_E2E_DIST_DIR: miniappDist,
        T21_E2E_WEB_PORT: String(miniappPort),
        T21_E2E_API_TARGET: apiOrigin,
      },
    });
    const miniappOrigin = `http://127.0.0.1:${miniappPort}`;
    await waitForHttp(`${miniappOrigin}/`, 'miniapp H5 静态服务器').catch((error) => {
      throw new Error(`${error.message}\n${miniappWebChild.__logs()}`);
    });

    console.log(
      `[t21-e2e] AI 模式：${aiMode}（API ${apiOrigin}，admin ${adminOrigin}，miniapp ${miniappOrigin}）`,
    );
  } catch (error) {
    await teardown();
    throw error;
  }
  return teardown;
}
