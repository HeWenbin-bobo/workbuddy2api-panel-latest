package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件钉住「发版命名参考上游 releases + 每次 Release 必须有 history 正文」的
// 规则与执行端（.github/workflows/binaries.yml + AGENTS.md）。
//
// 规则不仅写在 AGENTS.md 里：binaries.yml 的 release 步骤在 --generate-notes 后必须有
// 「无项目符号改动条目 → 用 git log 补写中文 history → 回读核对」的执行代码。本测试
// 同时做两层验证：
//   1. 结构断言：工作流 fetch-depth: 0、标题与标签同名、兜底脚本在、AGENTS.md 写明了
//      「只有 Full Changelog 链接」的反面案例与执行端；
//   2. 行为测试：把 release 步骤内嵌的 Python 兜底脚本原样抽出来，配一个假 `gh` 命令
//      和临时 git 仓真跑三种场景（有 PR 条目不动 / 只有链接自动补写并回读 / 空区间报错）。

func readReleaseStepScript(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "binaries.yml"))
	if err != nil {
		t.Fatalf("读 binaries.yml 失败: %v", err)
	}
	s := strings.ReplaceAll(string(raw), "\r\n", "\n")
	start := strings.Index(s, "      - name: release\n")
	if start < 0 {
		t.Fatal("binaries.yml 找不到 - name: release 步骤")
	}
	rest := s[start+len("      - name: release\n"):]
	end := strings.Index(rest, "\n      - name:")
	if end >= 0 {
		rest = rest[:end]
	}
	// 取 run: | 下的所有 10 空格缩进行并去缩进（纯文本解析，避免为测试新增 YAML 依赖）。
	lines := strings.Split(rest, "\n")
	inRun := false
	var script []string
	for _, l := range lines {
		if strings.HasPrefix(l, "        run: |") {
			inRun = true
			continue
		}
		if inRun {
			if strings.TrimSpace(l) == "" {
				script = append(script, "")
				continue
			}
			if !strings.HasPrefix(l, "          ") {
				break
			}
			script = append(script, l[10:])
		}
	}
	out := strings.Join(script, "\n")
	if !strings.Contains(out, "gh release create") || !strings.Contains(out, "PYEOF") {
		t.Fatalf("提取的 release 脚本不完整：%q", out)
	}
	return out
}

// extractEmbeddedPython 从 bash 脚本里抽出第一个 <<'PYEOF' ... PYEOF 块。
func extractEmbeddedPython(t *testing.T, script string) string {
	t.Helper()
	start := strings.Index(script, "<<'PYEOF'\n")
	if start < 0 {
		t.Fatal("release 脚本缺少 <<'PYEOF' 块")
	}
	body := script[start+len("<<'PYEOF'\n"):]
	end := strings.Index(body, "\nPYEOF")
	if end < 0 {
		t.Fatal("PYEOF 块未闭合")
	}
	return body[:end] + "\n"
}

func TestReleaseWorkflowEnforcesHistoryAndNaming(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "binaries.yml"))
	if err != nil {
		t.Fatal(err)
	}
	yml := strings.ReplaceAll(string(raw), "\r\n", "\n")
	for _, want := range []string{
		`tags: ["v*"]`,
		"fetch-depth: 0",
		`--title "v${VERSION}"`,
		"if: startsWith(github.ref, 'refs/tags/v')",
		`release create "v${VERSION}"`,
		"release", "edit", // 兜底补写入口
	} {
		if !strings.Contains(yml, want) {
			t.Errorf("binaries.yml 缺少关键片段 %q", want)
		}
	}

	ag, err := os.ReadFile(filepath.Join("..", "..", "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(string(ag), "\r\n", "\n")
	for _, want := range []string{
		"命名必须参考上游",
		"Release 标题与标签同名",
		"每次 Release 都必须有 history 正文",
		"只有一行 `**Full Changelog**: ...` 链接",
		"binaries.yml", // AGENTS.md 指明 CI 执行端
	} {
		if !strings.Contains(s, want) {
			t.Errorf("AGENTS.md 发布规则缺少关键内容 %q", want)
		}
	}
}

func TestReleaseHistoryFallbackScriptBehaviors(t *testing.T) {
	_ = extractEmbeddedPython(t, readReleaseStepScript(t)) // 校验 PYEOF 闭合
	_ = extractEmbeddedPython(t, readReleaseStepScript(t))
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("本机无 python3（Docker 内有）")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("本机无 bash")
	}

	// 假 gh CLI：模拟 GitHub Release API 与 create/edit 命令，状态落 JSON 文件。
	for _, tc := range []struct {
		name       string
		initial    string // 假 gh 里 --generate-notes 产生的初始 body（用占位符 SUBJ）
		wantCreate bool
		wantEdit   bool
		wantPass   bool
		wantInBody string
	}{
		{
			name:       "有PR条目时不改body",
			initial:    "## What's Changed\n* fix: something by @a in https://github.com/o/r/pull/1\n\n**Full Changelog**: ...",
			wantCreate: true, wantEdit: false, wantPass: true,
		},
		{
			name:       "只有FullChangelog链接时补写history",
			initial:    "**Full Changelog**: https://github.com/o/r/compare/v2026.12.25.2200...v2026.12.26.1015",
			wantCreate: true, wantEdit: true, wantPass: true,
			wantInBody: "## 本次发版包含",
		},
		{
			name:       "区间内无提交时拒绝发空history",
			initial:    "**Full Changelog**: link-only",
			wantCreate: true, wantEdit: false, wantPass: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			run := func(dir string, args ...string) {
				t.Helper()
				cmd := exec.Command(args[0], args[1:]...)
				cmd.Dir = dir
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v 失败: %v\n%s", args, err, out)
				}
			}
			// 真实临时 git 仓（fetch-depth: 0 等价环境）。
			run(tmp, "git", "init", "-q")
			run(tmp, "git", "config", "user.email", "t@example.com")
			run(tmp, "git", "config", "user.name", "t")
			run(tmp, "git", "commit", "--allow-empty", "-qm", "prev commit")
			run(tmp, "git", "tag", "v2026.12.25.2200")
			if tc.name != "区间内无提交时拒绝发空history" {
				run(tmp, "git", "commit", "--allow-empty", "-qm", "fix(upstream): 模拟直推修复")
			}
			run(tmp, "git", "tag", "v2026.12.26.1015")

			// 假 gh：用 shell 脚本包装记录调用与返回 body
			binDir := filepath.Join(tmp, "bin")
			os.MkdirAll(binDir, 0o755)
			ghScript := `#!/usr/bin/env bash
set -euo pipefail
STATE="$FAKE_GH_STATE"
if [[ "$1" == "release" && "$2" == "create" ]]; then
  echo "create $*" >> "$STATE.log"
  exit 0
fi
if [[ "$1" == "api" ]]; then
  python3 -c 'import json,sys; print(json.dumps({"body": open(sys.argv[1], encoding="utf-8").read()}))' "$STATE.md"
  exit 0
fi
if [[ "$1" == "release" && "$2" == "edit" ]]; then
  echo "edit $*" >> "$STATE.log"
  while [[ $# -gt 0 ]]; do
    if [[ "$1" == "--notes-file" ]]; then cp "$2" "$STATE.md"; shift 2; continue; fi
    shift
  done
  exit 0
fi
exit 1
`
			ghPath := filepath.Join(binDir, "gh")
			os.WriteFile(ghPath, []byte(ghScript), 0o755)
			stateFile := filepath.Join(tmp, "ghstate")
			os.WriteFile(stateFile+".md", []byte(tc.initial), 0o644)

			script := readReleaseStepScript(t)
			pyIdx := strings.Index(script, "python3 - <<'PYEOF'")
			if pyIdx < 0 {
				t.Fatal("切分脚本失败")
			}
			pyCmd := script[pyIdx:]
			fullBash := "set -euo pipefail\ngh release create \"v${VERSION}\" dist/*.zip --title \"v${VERSION}\" --generate-notes\n" + pyCmd
			cmd := exec.Command("bash", "-c", fullBash)
			cmd.Dir = tmp
			cmd.Env = append(os.Environ(),
				"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"FAKE_GH_STATE="+stateFile,
				"VERSION=2026.12.26.1015",
				"GITHUB_REPOSITORY=owner/repo",
			)
			out, err := cmd.CombinedOutput()
			if tc.wantPass && err != nil {
				t.Fatalf("期望成功但失败：%v\n%s", err, out)
			}
			if !tc.wantPass && err == nil {
				t.Fatalf("空 history 区间应判红，但脚本返回成功\n%s", out)
			}
			mdBytes, _ := os.ReadFile(stateFile + ".md")
			logBytes, _ := os.ReadFile(stateFile + ".log")
			hasEdit := strings.Contains(string(logBytes), "edit ")
			if hasEdit != tc.wantEdit {
				t.Fatalf("是否调用 gh release edit = %v, want %v\n脚本输出:\n%s\n日志:\n%s", hasEdit, tc.wantEdit, out, logBytes)
			}
			if tc.wantEdit {
				notesBytes, _ := os.ReadFile(filepath.Join(tmp, "release-notes.md"))
				if tc.wantInBody != "" && !strings.Contains(string(notesBytes), tc.wantInBody) {
					t.Fatalf("补写的 history 缺少 %q:\n%s", tc.wantInBody, notesBytes)
				}
				if !strings.Contains(string(mdBytes), "fix(upstream): 模拟直推修复") {
					t.Fatalf("补写后 gh 存储里的正文未含提交条目:\n%s", mdBytes)
				}
			}
		})
	}
}
