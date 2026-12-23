/**
 * T12 Playwright E2E 全局准备/清理：
 * 1. 向隔离测试库导入 T12 夹具（默认 deliciousfood_t12_test；可用 T12_E2E_SKIP_FIXTURE=1 跳过）；
 * 2. 从数据库解析 TEST_MERCHANT 的商户 ID，写入 e2e/.merchant-id 供 spec 读取
 *    （T12_E2E_MERCHANT_ID 可覆盖；seed --test 每次生成新 ULID，不能硬编码）；
 * 3. 启动 Go API（T12_E2E_API_BIN 指定已编译二进制；否则 `go run ./cmd/api`）；
 * 4. 启动 H5 静态服务器（托管 apps/miniapp/dist/h5 并代理 /api -> Go API）；
 * 5. 测试结束后终止本次启动的精确子进程组（不影响其他进程）并清理生成的商户 ID 文件。
 *
 * 环境变量（均带本地默认值）：
 *   T12_E2E_API_BIN / T12_E2E_API_PORT(18086) / T12_E2E_DATABASE_URL
 *   T12_E2E_DB_HOST(127.0.0.1) / T12_E2E_DB_PORT(13306) / T12_E2E_DB_USER(root) / T12_E2E_DB_PASSWORD
 *   T12_E2E_DB_NAME(deliciousfood_t12_test) / T12_E2E_MYSQL_BIN(mysql)
 *   T12_E2E_WEB_PORT(4173) / T12_E2E_MERCHANT_ID（可选覆盖）
 *   T12_E2E_REDEEM_LANDING_BASE_URL（可选，默认 H5 地址，用于核销二维码落地 URL）
 */
import { spawn, spawnSync } from 'node:child_process';
import { readFileSync, rmSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(scriptDir, '../../..');
const apiCwd = path.join(repoRoot, 'services/api');
const fixturePath = path.join(
  repoRoot,
  'apps/miniapp/tests/integration/fixtures/t12-customer-flow.sql',
);
const redeemFixturePath = path.join(
  repoRoot,
  'apps/miniapp/tests/integration/fixtures/i74-185-other-merchant.sql',
);

const webPort = Number(process.env.T12_E2E_WEB_PORT ?? 4173);
const apiPort = Number(process.env.T12_E2E_API_PORT ?? 18086);
const webOrigin = `http://127.0.0.1:${webPort}`;
const apiOrigin = `http://127.0.0.1:${apiPort}`;

const dbHost = process.env.T12_E2E_DB_HOST ?? '127.0.0.1';
const dbPort = process.env.T12_E2E_DB_PORT ?? '13306';
const dbUser = process.env.T12_E2E_DB_USER ?? 'root';
const dbPassword = process.env.T12_E2E_DB_PASSWORD ?? '';
const dbName = process.env.T12_E2E_DB_NAME ?? 'deliciousfood_t12_test';
const mysqlBin = process.env.T12_E2E_MYSQL_BIN ?? 'mysql';

const databaseUrl =
  process.env.T12_E2E_DATABASE_URL ??
  `mysql://deliciousfood:deliciousfood@tcp(${dbHost}:${dbPort})/${dbName}?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true`;

const merchantIdFile = path.join(scriptDir, '.merchant-id');
const children = [];

function mysqlEnv() {
  return { ...process.env, ...(dbPassword ? { MYSQL_PWD: dbPassword } : {}) };
}

function mysqlBaseArgs() {
  return [
    `-h${dbHost}`,
    `-P${dbPort}`,
    `-u${dbUser}`,
    '--default-character-set=utf8mb4',
  ];
}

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
        // 服务尚未就绪，继续等待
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
    console.error(`[e2e] ${name} 提前退出（code=${code}, signal=${signal}）\n${logs}`);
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
  rmSync(merchantIdFile, { force: true });
}

function importSqlFixture(filePath, label) {
  const args = [...mysqlBaseArgs(), dbName];
  const result = spawnSync(mysqlBin, args, {
    input: readFileSync(filePath, 'utf8'),
    env: mysqlEnv(),
    encoding: 'utf8',
    maxBuffer: 16 * 1024 * 1024,
  });
  if (result.error) {
    throw new Error(`导入 ${label} 失败（mysql 命令不可用？请设置 T12_E2E_MYSQL_BIN）：${result.error.message}`);
  }
  if (result.status !== 0) {
    throw new Error(`导入 ${label} 失败（exit=${result.status}）：${result.stderr}`);
  }
  console.log(`[e2e] 已导入夹具（${label}）`);
}

function importFixture() {
  if (process.env.T12_E2E_SKIP_FIXTURE === '1') {
    console.log('[e2e] 跳过 T12 夹具导入（T12_E2E_SKIP_FIXTURE=1）');
    return;
  }
  importSqlFixture(fixturePath, 't12-customer-flow.sql');
  importSqlFixture(redeemFixturePath, 'i74-185-other-merchant.sql');
}

function resolveMerchantId() {
  const override = process.env.T12_E2E_MERCHANT_ID?.trim();
  if (override) {
    writeFileSync(merchantIdFile, `${override}\n`, 'utf8');
    console.log(`[e2e] 使用 T12_E2E_MERCHANT_ID 指定商户：${override}`);
    return;
  }
  const result = spawnSync(
    mysqlBin,
    [
      ...mysqlBaseArgs(),
      '-N',
      '-B',
      dbName,
      '-e',
      "SELECT id FROM merchant WHERE name = 'TEST_MERCHANT' ORDER BY created_at ASC LIMIT 1",
    ],
    { env: mysqlEnv(), encoding: 'utf8', maxBuffer: 1024 * 1024 },
  );
  if (result.error) {
    throw new Error(`查询 TEST_MERCHANT 失败（mysql 命令不可用？请设置 T12_E2E_MYSQL_BIN）：${result.error.message}`);
  }
  if (result.status !== 0) {
    throw new Error(`查询 TEST_MERCHANT 失败（exit=${result.status}）：${result.stderr}`);
  }
  const merchantId = result.stdout
    .split(/\r?\n/)
    .map((line) => line.trim())
    .find(Boolean);
  if (!merchantId) {
    throw new Error(
      `未在数据库 ${dbName} 中查到 TEST_MERCHANT；请先按 apps/miniapp/README.md 完成 migrate up、seed --test 与 test-customer.sql 导入，或设置 T12_E2E_MERCHANT_ID`,
    );
  }
  writeFileSync(merchantIdFile, `${merchantId}\n`, 'utf8');
  console.log(`[e2e] 已从数据库解析 TEST_MERCHANT：${merchantId}`);
}

export default async function globalSetup() {
  try {
    importFixture();
    resolveMerchantId();

    const apiBin = process.env.T12_E2E_API_BIN;
    const apiCommand = apiBin ?? process.env.T12_E2E_GO_BIN ?? 'go';
    const apiArgs = apiBin ? [] : ['run', './cmd/api'];
    const apiChild = spawnService('Go API', apiCommand, apiArgs, {
      cwd: apiCwd,
      env: {
        ...process.env,
        DATABASE_URL: databaseUrl,
        HTTP_ADDR: `127.0.0.1:${apiPort}`,
        APP_ENV: 'test',
        JWT_SECRET: process.env.T12_E2E_JWT_SECRET ?? 'test-secret-t12',
        SESSION_SECRET: process.env.T12_E2E_SESSION_SECRET ?? 'test-session-t12',
        PAYMENT_PROVIDER: 'mock',
        MOCK_PAYMENT_SECRET: process.env.T12_E2E_MOCK_PAYMENT_SECRET ?? 'test-mock-secret',
        PUBLIC_BASE_URL: apiOrigin,
        REDEEM_LANDING_BASE_URL: process.env.T12_E2E_REDEEM_LANDING_BASE_URL ?? webOrigin,
        LOG_LEVEL: 'warn',
      },
    });
    await waitForHttp(`${apiOrigin}/healthz`, 'Go API').catch((error) => {
      throw new Error(`${error.message}\n${apiChild.__logs()}`);
    });

    const webChild = spawnService(
      'H5 静态服务器',
      process.execPath,
      [path.join(scriptDir, 'serve-h5.mjs')],
      {
        cwd: repoRoot,
        env: {
          ...process.env,
          T12_E2E_WEB_PORT: String(webPort),
          T12_E2E_API_TARGET: apiOrigin,
        },
      },
    );
    await waitForHttp(`${webOrigin}/`, 'H5 静态服务器').catch((error) => {
      throw new Error(`${error.message}\n${webChild.__logs()}`);
    });
  } catch (error) {
    await teardown();
    throw error;
  }
  return teardown;
}
