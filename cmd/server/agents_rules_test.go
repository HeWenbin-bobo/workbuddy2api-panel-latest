package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAgentsMDReleaseAndCommitRules 把「AGENTS.md 写明的发版与提交规则」钉上可执行测试端：
// ① 发版命名参考直接上游 releases 命名规则；② 每次 Release 必须有 history 写清这次做了什么；
// ③ 每次 commit 写详细到底做了什么；④ 工作流 binaries.yml 中标签=标题与 history 兜底真的在。
// 防止规则只写在文档里而后续被改丢或 CI 改偏离（AGENTS.md：规则必须有执行端）。
func TestAgentsMDReleaseAndCommitRules(t *testing.T) {
	root := filepath.Join("..", "..")
	agents, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	a := string(agents)
	for _, want := range []string{
		"命名规则（参考上游 releases）",
		"发 Release 的命名必须参考上游的 releases 命名规则",
		"v<上海日期>.<上海时分>",
		"Release 标题与标签同名",
		"不要打 `v1.x` 标签",
		"每次 Release 都要有 history 正文写清楚这次发版做了什么",
		"每次 Release 都必须有 history 正文",
		"每次 commit 都要写详细到底做了什么",
	} {
		if !strings.Contains(a, want) {
			t.Errorf("AGENTS.md 缺少规则原文片段 %q（发版命名/history/commit 详细 body 规则被删改？）", want)
		}
	}

	// 收尾 checklist 的可执行验收纪律（2026-12-31 用户要求保存进度收尾时沉淀）：
	// 合 main 前对 git archive HEAD 提交快照在干净容器做全量验证，多智能体分工审查与作者分离。
	for _, want := range []string{
		"core.autocrlf=false archive HEAD",
		"只推 `origin`",
	} {
		if !strings.Contains(a, want) {
			t.Errorf("AGENTS.md 收尾 checklist 缺少执行纪律片段 %q（git archive HEAD 快照验证 / 只推 origin 边界被删改？）", want)
		}
	}

	wf, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "binaries.yml"))
	if err != nil {
		t.Fatal(err)
	}
	w := string(wf)
	for _, want := range []string{
		"fetch-depth: 0",
		`--title "v${VERSION}"`,
		`"release", "edit", tag, "--title", tag`,
		"本次发版包含",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("binaries.yml 缺少执行端片段 %q（标签=标题或 history 兜底被破坏？）", want)
		}
	}
}
