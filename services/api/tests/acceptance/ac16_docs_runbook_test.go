package acceptance

import (
	"os"
	"strings"
	"testing"
)

// TestAC16_DocsAndRunbook 对应 AC-16：文档与运行手册（数据字典、API 文档、验收报告、部署/备份恢复演练记录）。
//
// 可执行部分（静态文档评审）：
//   - docs/ 存在 README.md、api.md、data-dictionary.md、acceptance-report.md；
//   - openapi.yaml、services/api/tests/README.md 存在，tests/README.md 说明验收测试运行方式；
//   - 验收报告覆盖 AC-01~AC-16，含 660 分口径与 NE-xx 追溯映射，且不含旧计费口径；
//   - Docs/README.md 引用 acceptance-report；api.md 记录 FEATURE_DISABLED/WHITELIST_REQUIRED/RULE_VIOLATION；
//   - data-dictionary.md 覆盖 platform/city/merchant/audit_log；
//   - Makefile 提供 test-acceptance 目标。
//
// 阻塞部分（T22 未交付）：
//
//	infra/scripts/backup.sh 与 restore.sh 的备份→恢复演练执行（需生产 compose / 脚本 / 真实备份恢复记录）；
//	架构设计基线归档至 docs/、docs/runbook.md、docs/deployment.md、docs/metrics.md、
//	infra/docker-compose.prod.yml、infra/Caddyfile、Dockerfile.api。
func TestAC16_DocsAndRunbook(t *testing.T) {
	docsReadme := mustReadRepoFile(t, "docs", "README.md")
	apiDoc := mustReadRepoFile(t, "docs", "api.md")
	dataDict := mustReadRepoFile(t, "docs", "data-dictionary.md")
	report := mustReadRepoFile(t, "docs", "acceptance-report.md")
	spec := mustReadRepoFile(t, "services", "api", "openapi", "openapi.yaml")
	testsReadme := mustReadRepoFile(t, "services", "api", "tests", "README.md")
	makefile := mustReadRepoFile(t, "Makefile")
	rootReadme := mustReadRepoFile(t, "README.md")

	// 1. Docs/README.md 引用验收报告与运行手册占位。
	if !strings.Contains(docsReadme, "acceptance-report") {
		t.Errorf("AC-16 docs/README.md 应引用 acceptance-report.md")
	}

	// 2. API 文档记录统一错误码。
	for _, code := range []string{"FEATURE_DISABLED", "WHITELIST_REQUIRED", "RULE_VIOLATION", "ALREADY_REDEEMED", "NOT_IMPLEMENTED"} {
		if !strings.Contains(apiDoc, code) {
			t.Errorf("AC-16 docs/api.md 缺少错误码 %s 说明", code)
		}
	}

	// 3. 数据字典覆盖平台/城市/商户/审计等基础表。
	for _, table := range []string{"platform", "city", "merchant", "audit_log", "feature_flag", "pilot_whitelist"} {
		if !strings.Contains(dataDict, table) {
			t.Errorf("AC-16 docs/data-dictionary.md 缺少表 %s", table)
		}
	}

	// 4. 验收报告：覆盖 AC-01~AC-16、660 分口径、NE-xx 追溯映射、缺陷清单与阻塞说明。
	for i := 1; i <= 16; i++ {
		ac := "AC-" + twoDigits(i)
		if !strings.Contains(report, ac) {
			t.Errorf("AC-16 docs/acceptance-report.md 缺少 %s 的验收结果", ac)
		}
	}
	for _, want := range []string{"660", "6.6", "NE-", "追溯", "缺陷", "阻塞"} {
		if !strings.Contains(report, want) {
			t.Errorf("AC-16 docs/acceptance-report.md 缺少 %q", want)
		}
	}
	for _, old := range []string{"9.9 元", "9.9元", "990 分", "990分", "首期免费"} {
		for name, body := range map[string]string{
			"docs/acceptance-report.md": report,
			"docs/api.md":               apiDoc,
			"docs/data-dictionary.md":   dataDict,
			"services/api/openapi.yaml": spec,
			"README.md":                 rootReadme,
		} {
			if strings.Contains(body, old) {
				t.Errorf("AC-16 %s 仍包含已作废的旧计费口径 %q（应以 6.6 元/660 分为准）", name, old)
			}
		}
	}
	// 报告需明确区分实际运行与静态/阻塞状态。
	for _, want := range []string{"PASS", "BLOCKED", "GAP"} {
		if !strings.Contains(report, want) {
			t.Errorf("AC-16 docs/acceptance-report.md 应包含状态标识 %s（区分通过/阻塞/缺口）", want)
		}
	}

	// 5. tests/README.md 说明验收测试入口与隔离 DSN。
	for _, want := range []string{"acceptance", "TEST_ACCEPTANCE_DATABASE_URL", "test-acceptance"} {
		if !strings.Contains(testsReadme, want) {
			t.Errorf("AC-16 services/api/tests/README.md 缺少 %q", want)
		}
	}
	if strings.Contains(testsReadme, "T01 阶段暂未建立") {
		t.Errorf("AC-16 services/api/tests/README.md 仍保留过时的“acceptance 暂未建立”说明")
	}

	// 6. Makefile 提供 test-acceptance 目标。
	if !strings.Contains(makefile, "test-acceptance:") {
		t.Errorf("AC-16 Makefile 缺少 test-acceptance 目标")
	}

	// 7. T22 运行/部署/备份恢复交付物检查：未交付则记录 GAP，不伪造通过。
	type docCheck struct {
		parts []string
		label string
	}
	missing := []docCheck{}
	for _, c := range []docCheck{
		{[]string{"docs", "runbook.md"}, "docs/runbook.md（运行手册，T22）"},
		{[]string{"docs", "deployment.md"}, "docs/deployment.md（部署手册，T22）"},
		{[]string{"docs", "metrics.md"}, "docs/metrics.md（指标说明，T14）"},
		{[]string{"infra", "docker-compose.prod.yml"}, "infra/docker-compose.prod.yml（生产 compose，T22）"},
		{[]string{"infra", "Caddyfile"}, "infra/Caddyfile（反向代理，T22）"},
		{[]string{"infra", "scripts", "backup.sh"}, "infra/scripts/backup.sh（备份脚本，T22）"},
		{[]string{"infra", "scripts", "restore.sh"}, "infra/scripts/restore.sh（恢复脚本，T22）"},
		{[]string{"services", "api", "Dockerfile"}, "services/api/Dockerfile（API 镜像，T22）"},
	} {
		if _, err := os.Stat(repoPath(c.parts...)); err != nil {
			missing = append(missing, c)
			t.Logf("GAP AC-16: 缺少交付物 %s", c.label)
		}
	}

	// 8. 备份→恢复演练：脚本不存在时明确 BLOCKED。
	if _, err := os.Stat(repoPath("infra", "scripts", "backup.sh")); err != nil {
		t.Logf("BLOCKED AC-16: 备份→恢复演练（backup.sh → restore.sh 恢复出可查询数据并留存演练记录）依赖 T22 部署与备份脚本交付")
	} else {
		t.Logf("BLOCKED AC-16: backup.sh/restore.sh 已存在但自动演练需在隔离环境执行并核验恢复后可查询数据，留待 T22 联调验收执行")
	}
	t.Logf("GAP AC-16: docs/ 尚未归档架构设计基线（基线当前见 issue I74-74 附件）；缺失交付物 %d 项", len(missing))
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}
