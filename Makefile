# 夜宵共创平台 monorepo 顶层 Makefile（架构 §1.3 / T01）
#
# 常用流程（全新 clone 后）：
#   make dev-up        # 启动本地依赖（MySQL 8 / Redis；首次自动从 infra/.env.example 生成 infra/.env）
#   make migrate       # 执行全部数据库迁移（= make migrate-up）
#   make seed          # 幂等种子数据（默认生产种子：1 平台 1 城市 1 商户 + 平台运营 + 商户管理员 + 首期开关）
#   make test          # Go 单元测试 + 集成测试（读取 infra/.env 的 TEST_DATABASE_URL）+ 前端测试
#   make gen           # 由 openapi.yaml 生成 Go 服务端骨架（oapi-codegen）与 packages/api-client 类型
#   make lint          # go vet + openapi lint + 前端 eslint + typecheck
#   make build         # Go 编译 + admin-web 构建 + miniapp（weapp/h5）构建
#
# 约定：
#   - Go 工具位于 services/api 独立 module；前端为 pnpm workspace（apps/*、packages/*）。
#   - infra/.env 已被 .gitignore 忽略；CI 中不创建该文件，而是直接使用 job 环境变量。
#   - 可用变量覆盖：ENV_FILE、STEPS、GO、PNPM、OAPI_CODEGEN。

SHELL := /bin/bash
.DEFAULT_GOAL := help

ENV_FILE ?= infra/.env
COMPOSE_FILE := infra/docker-compose.dev.yml
API_DIR := services/api

GO ?= go
PNPM ?= pnpm
# oapi-codegen 版本固定，保障生成幂等（架构 §8.1）；本地已安装二进制时可覆盖为 OAPI_CODEGEN=oapi-codegen。
OAPI_CODEGEN_VERSION ?= v2.4.1
OAPI_CODEGEN ?= $(GO) run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@$(OAPI_CODEGEN_VERSION)

# 在子 shell 中加载 infra/.env（存在时）：逐行解析 KEY=VALUE，去掉值两侧单引号，
# 且只设置当前尚未存在的环境变量（命令行显式传入的变量优先，如 CI 中的 TEST_DATABASE_URL）。
# 用法：$(WITH_ENV) <命令>
define WITH_ENV
if [ -f "$(ENV_FILE)" ]; then while IFS= read -r __line || [ -n "$$__line" ]; do \
	case "$$__line" in ''|\#*) continue ;; esac; \
	__key="$${__line%%=*}"; __val="$${__line#*=}"; \
	__key="$$(printf '%s' "$$__key" | tr -d ' \t')"; \
	case "$$__key" in ''|*[!A-Za-z0-9_]*) continue ;; esac; \
	case "$$__val" in \'*\') __val="$${__val#\'}"; __val="$${__val%\'}" ;; esac; \
	if [ -z "$${!__key+x}" ]; then export "$$__key=$$__val"; fi; \
done < "$(ENV_FILE)"; fi;
endef

# 支持 `make migrate-down 1`（位置参数，回滚步数）与 `make migrate-down STEPS=2`。
STEP_GOAL := $(word 2,$(MAKECMDGOALS))
ALLOWED_STEPS := 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20
ifneq ($(filter $(STEP_GOAL),$(ALLOWED_STEPS)),)
$(STEP_GOAL):
	@:
POSITIONAL_STEPS := $(STEP_GOAL)
endif
MIGRATE_DOWN_STEPS := $(if $(POSITIONAL_STEPS),$(POSITIONAL_STEPS),$(if $(STEPS),$(STEPS),1))

.PHONY: help env-file dev-up dev-down dev-ps dev-logs run-api run-worker \
	migrate migrate-up migrate-down \
	migrate-down-all migrate-version migrate-verify seed seed-prod seed-test \
	test test-go test-unit test-integration test-acceptance test-js gen gen-check lint lint-go lint-openapi \
	lint-js build build-go build-js ci clean

help:
	@echo "夜宵共创平台 — 常用目标："
	@echo "  make dev-up            启动本地依赖（MySQL 8 / Redis；minio 可选：COMPOSE_PROFILES=minio）"
	@echo "  make dev-down          停止本地依赖"
	@echo "  make dev-logs          查看依赖日志"
	@echo "  make run-api           本地运行 API（读取 infra/.env，默认 :8080）"
	@echo "  make run-worker        本地运行 worker 空轮询骨架"
	@echo "  make migrate           执行全部待执行迁移（= make migrate-up）"
	@echo "  make migrate-down [N]  回滚 N 步（默认 1）；make migrate-down-all 回滚全部（仅测试库）"
	@echo "  make migrate-verify    up → 全量 down → up 可重复性验证（CI 使用）"
	@echo "  make seed              幂等种子（默认生产种子；= make seed-prod；seed-test 仅建 TEST_ 隔离数据）"
	@echo "  make seed-test         测试种子（TEST_ 前缀城市/商户；也可传 SEED_MODE=test 或 ./cmd/seed --env=test）"
	@echo "  make test              go test ./... + pnpm test"
	@echo "  make test-unit         仅 Go 单元测试（不加载 infra/.env，不需要数据库）"
	@echo "  make test-integration  仅 Go 集成测试（需 TEST_DATABASE_URL）"
	@echo "  make test-acceptance   独立验收测试 AC-01~AC-16（需 TEST_ACCEPTANCE_DATABASE_URL 或 TEST_DATABASE_URL，串行执行）"
	@echo "  make gen               生成 Go 服务端骨架（services/api/internal/httpapi/openapi.gen.go）与 api-client 类型"
	@echo "  make gen-check         生成后校验工作区无差异（CI 一致性检查）"
	@echo "  make lint              go vet + openapi lint + pnpm lint + pnpm typecheck"
	@echo "  make build             go build + admin-web + miniapp(weapp/h5) 构建"
	@echo "  make ci                本地按 CI 顺序执行全部检查"

# 若 infra/.env 不存在则从示例复制（仅本地开发占位值；真实密钥请勿提交）。
env-file:
	@if [ ! -f "$(ENV_FILE)" ]; then \
		cp "$(ENV_FILE).example" "$(ENV_FILE)"; \
		echo "已从 $(ENV_FILE).example 生成 $(ENV_FILE)（本地开发占位值，勿提交）"; \
	fi

# ---------------------------------------------------------------------------
# 本地依赖（docker compose）
# ---------------------------------------------------------------------------
dev-up: env-file
	@command -v docker >/dev/null 2>&1 || { echo "未找到 docker：请先安装 Docker Desktop / Docker Engine（含 compose v2）"; exit 1; }
	docker compose -f $(COMPOSE_FILE) --env-file $(ENV_FILE) $(if $(COMPOSE_PROFILES),--profile $(COMPOSE_PROFILES),) up -d
	bash infra/scripts/wait-for-deps.sh $(COMPOSE_FILE) $(ENV_FILE)

dev-down: env-file
	docker compose -f $(COMPOSE_FILE) --env-file $(ENV_FILE) $(if $(COMPOSE_PROFILES),--profile $(COMPOSE_PROFILES),) down

dev-ps: env-file
	docker compose -f $(COMPOSE_FILE) --env-file $(ENV_FILE) $(if $(COMPOSE_PROFILES),--profile $(COMPOSE_PROFILES),) ps

dev-logs: env-file
	docker compose -f $(COMPOSE_FILE) --env-file $(ENV_FILE) $(if $(COMPOSE_PROFILES),--profile $(COMPOSE_PROFILES),) logs -f --tail=100

# ---------------------------------------------------------------------------
# 本地运行（读取 infra/.env）
# ---------------------------------------------------------------------------
run-api: env-file
	@$(WITH_ENV) cd $(API_DIR) && $(GO) run ./cmd/api

run-worker: env-file
	@$(WITH_ENV) cd $(API_DIR) && $(GO) run ./cmd/worker

# ---------------------------------------------------------------------------
# 数据库迁移（golang-migrate；需要 DATABASE_URL）
# ---------------------------------------------------------------------------
migrate: migrate-up

migrate-up: env-file
	@$(WITH_ENV) [ -n "$$DATABASE_URL" ] || { echo "DATABASE_URL 未设置（请检查 $(ENV_FILE) 或环境变量）"; exit 1; }
	@$(WITH_ENV) cd $(API_DIR) && $(GO) run ./cmd/migrate up

migrate-down: env-file
	@$(WITH_ENV) [ -n "$$DATABASE_URL" ] || { echo "DATABASE_URL 未设置（请检查 $(ENV_FILE) 或环境变量）"; exit 1; }
	@$(WITH_ENV) cd $(API_DIR) && $(GO) run ./cmd/migrate down $(MIGRATE_DOWN_STEPS)

migrate-down-all: env-file
	@$(WITH_ENV) [ -n "$$DATABASE_URL" ] || { echo "DATABASE_URL 未设置（请检查 $(ENV_FILE) 或环境变量）"; exit 1; }
	@$(WITH_ENV) cd $(API_DIR) && $(GO) run ./cmd/migrate down

migrate-version: env-file
	@$(WITH_ENV) cd $(API_DIR) && $(GO) run ./cmd/migrate version

# 验证：全量 up → 全量 down → 全量 up（架构 §2.1/§7.1）。
# 固定作用于 TEST_DATABASE_URL（缺省回退 DATABASE_URL）：会删除该库全部业务表，禁止指向生产库。
migrate-verify: env-file
	@$(WITH_ENV) cd $(API_DIR) && export DATABASE_URL="$${TEST_DATABASE_URL:-$$DATABASE_URL}" && \
		[ -n "$$DATABASE_URL" ] || { echo "TEST_DATABASE_URL/DATABASE_URL 未设置"; exit 1; } && \
		echo "== migrate up" && $(GO) run ./cmd/migrate up && \
		echo "== migrate down (all)" && $(GO) run ./cmd/migrate down && \
		echo "== migrate up (again)" && $(GO) run ./cmd/migrate up

# ---------------------------------------------------------------------------
# 幂等种子数据（T04）：按自然键幂等；管理员初始密码由 SEED_PLATFORM_ADMIN_PASSWORD /
# SEED_MERCHANT_ADMIN_PASSWORD 注入（明文不落库不打印；身份已存在时无需提供）。
#   make seed / make seed-prod：生产种子（1 平台 1 城市 1 商户 + 平台运营 + 商户管理员 + 首期开关）
#   make seed-test：测试种子（仅创建 TEST_ 前缀隔离数据，不写生产种子）
# ---------------------------------------------------------------------------
seed: env-file
	@$(WITH_ENV) cd $(API_DIR) && $(GO) run ./cmd/seed

seed-prod: env-file
	@$(WITH_ENV) cd $(API_DIR) && $(GO) run ./cmd/seed --prod

seed-test: env-file
	@$(WITH_ENV) cd $(API_DIR) && $(GO) run ./cmd/seed --test

# ---------------------------------------------------------------------------
# 测试
# ---------------------------------------------------------------------------
test: test-go test-js

# 加载 infra/.env：TEST_DATABASE_URL 存在时集成测试会真实连接 MySQL。
test-go: env-file
	@$(WITH_ENV) cd $(API_DIR) && $(GO) test ./...

# 仅单元测试：不加载 infra/.env，不依赖数据库（集成测试会因未配置 DSN 自动跳过）。
test-unit:
	cd $(API_DIR) && TEST_DATABASE_URL= DATABASE_URL= $(GO) test ./...

test-integration: env-file
	@$(WITH_ENV) cd $(API_DIR) && $(GO) test -count=1 ./tests/integration/...

# 独立验收测试（AC-01~AC-16）：默认复用 TEST_DATABASE_URL；必须指向 *_test 库。
# 串行执行（-p 1）避免多个用例并发重置同一测试库；未配置数据库时用例自动 Skip。
test-acceptance: env-file
	@$(WITH_ENV) TEST_ACCEPTANCE_DATABASE_URL="$(if $(TEST_ACCEPTANCE_DATABASE_URL),$(TEST_ACCEPTANCE_DATABASE_URL),$(TEST_DATABASE_URL))" \
		cd $(API_DIR) && $(GO) test -count=1 -p 1 ./tests/acceptance/...

test-js:
	$(PNPM) test

# ---------------------------------------------------------------------------
# 代码生成（OpenAPI 唯一源 → Go 服务端骨架 + api-client 类型）
# ---------------------------------------------------------------------------
gen:
	$(PNPM) gen
	cd $(API_DIR) && $(OAPI_CODEGEN) -config oapi-codegen.yaml openapi/openapi.yaml

gen-check: gen
	@GEN_PATHS="packages/api-client/src/generated services/api/internal/httpapi/openapi.gen.go"; \
	if ! git diff --quiet -- $$GEN_PATHS || [ -n "$$(git ls-files --others --exclude-standard -- $$GEN_PATHS)" ]; then \
		echo "生成产物与已提交文件不一致，请运行 make gen 并提交变更"; \
		git diff --stat -- $$GEN_PATHS; \
		git ls-files --others --exclude-standard -- $$GEN_PATHS; \
		exit 1; \
	fi

# ---------------------------------------------------------------------------
# 静态检查
# ---------------------------------------------------------------------------
lint: lint-go lint-openapi lint-js

lint-go:
	cd $(API_DIR) && $(GO) vet ./...

lint-openapi:
	$(PNPM) lint:openapi

lint-js:
	$(PNPM) lint
	$(PNPM) typecheck

# ---------------------------------------------------------------------------
# 构建
# ---------------------------------------------------------------------------
build: build-go build-js

build-go:
	cd $(API_DIR) && $(GO) build ./...

build-js:
	$(PNPM) build

# 本地等价 CI 流水线（需先 make dev-up；会使用 infra/.env 中的测试库）
ci: lint test migrate-verify gen-check build

clean:
	rm -rf $(API_DIR)/bin $(API_DIR)/coverage.out apps/admin-web/dist apps/miniapp/dist apps/admin-web/.vite
