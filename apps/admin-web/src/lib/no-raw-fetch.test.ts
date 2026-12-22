import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

// 架构 §8.2：禁止在页面内手写 fetch 或散落路径字符串；所有请求统一经 packages/api-client。
const SRC_ROOT = fileURLToPath(new URL('..', import.meta.url));
const ALLOWED_API_FILE = 'lib/api.ts';

function listSourceFiles(dir: string): string[] {
  const files: string[] = [];
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    if (statSync(full).isDirectory()) {
      files.push(...listSourceFiles(full));
    } else if (/\.(ts|tsx)$/.test(entry) && !/\.test\.ts$/.test(entry)) {
      files.push(full);
    }
  }
  return files;
}

/** 去掉注释，避免文档说明中的示例文本触发检查。 */
function stripComments(source: string): string {
  return source
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/(^|[^:])\/\/.*$/gm, '$1');
}

describe('admin-web 源码约束', () => {
  const files = listSourceFiles(SRC_ROOT);

  it('至少扫描到关键源码文件', () => {
    const names = files.map((file) => relative(SRC_ROOT, file).replace(/\\/g, '/'));
    expect(names).toContain(ALLOWED_API_FILE);
    expect(names).toContain('pages/Dashboard.tsx');
    expect(names).toContain('layouts/ProtectedLayout.tsx');
    expect(names).toContain('router/index.tsx');
  });

  it('页面/组件/路由中不存在手写 fetch 调用（仅允许 query.refetch）', () => {
    const offenders: string[] = [];
    for (const file of files) {
      const rel = relative(SRC_ROOT, file).replace(/\\/g, '/');
      const code = stripComments(readFileSync(file, 'utf8'));
      if (/(^|[^.\w])fetch\s*\(/.test(code)) {
        offenders.push(rel);
      }
    }
    expect(offenders).toEqual([]);
  });

  it('除 lib/api.ts 外不硬编码接口路径字符串（如 /healthz、/readyz）', () => {
    const offenders: string[] = [];
    for (const file of files) {
      const rel = relative(SRC_ROOT, file).replace(/\\/g, '/');
      if (rel === ALLOWED_API_FILE) continue;
      const code = stripComments(readFileSync(file, 'utf8'));
      if (/['"`]\/(healthz|readyz)\b/.test(code)) {
        offenders.push(rel);
      }
    }
    expect(offenders).toEqual([]);
  });

  it('Dashboard 页面通过 api 模块调用健康检查', () => {
    const source = readFileSync(join(SRC_ROOT, 'pages/Dashboard.tsx'), 'utf8');
    expect(source).toContain("from '@/lib/api'");
    expect(source).toMatch(/fetchHealth\b/);
    expect(source).toMatch(/fetchReadyz\b/);
  });

  it('路由骨架注册 /login 与受保护布局，并遍历 ADMIN_ROUTES 清单', () => {
    const source = readFileSync(join(SRC_ROOT, 'router/index.tsx'), 'utf8');
    expect(source).toContain('LOGIN_PATH');
    expect(source).toContain('ProtectedLayout');
    expect(source).toContain('ADMIN_ROUTES');
  });
});
