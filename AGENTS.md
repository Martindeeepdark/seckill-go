# 分支与合并规则

- `develop`、`test`、`main` 分别对应开发、测试、生产。每次修改前检查当前分支和工作区，从最新 `origin/main` 创建独立工作分支。禁止直接在环境分支编辑、提交、变基、强推或绕过检查。合并冲突只能在合并过程中解决。
- 同一个工作分支可分别合入三个环境。允许在目标分支执行 `git merge --no-ff <工作分支>` 后正常推送，也可以提 PR。禁止将 `develop` 或 `test` 合入任何其他分支，包括其他环境分支。只有 `main` 可以作为环境分支中的合并来源。不要通过 GitHub 的 Update branch 把开发或测试分支合回工作分支。
- 在新克隆中先运行 `sh .github/scripts/install-hooks.sh`。本地检查的覆盖范围和操作示例见 [协作规范](docs/branch-policy.md)。

## 提交 PR 前必须执行

1. 按 [.github/pull_request_template.md](.github/pull_request_template.md) 写好正文。说明迭代背景、迭代目标、改动范围和测试报告。测试报告列出实际执行的命令或场景、结果与未覆盖项，未执行的测试写明原因和风险，严禁编造结果。
2. 用实际来源分支和正文文件运行 `python3 .github/scripts/check-pr.py --head <来源分支> --body-file <正文文件>`。检查失败时先修正，再提交或更新 PR。提交的正文须与检查通过的版本一致。
3. 合并 PR 前确认最新正文和来源检查通过。直接使用 Git 合并时无需创建 PR。
