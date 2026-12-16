# 环境分支与 PR

| 分支 | 环境 | 可以合入的来源 |
|---|---|---|
| `develop` | 开发 | 工作分支、`main` |
| `test` | 测试 | 工作分支、`main` |
| `main` | 生产 | 工作分支 |

所有改动都在独立工作分支提交，包括文档、修复和机器人更新镜像标签。禁止把 `develop` 或 `test` 合入其他分支。提测和上线时分别合入原工作分支，保留该分支直到需要的环境都已合入。

## 本地合并

每个克隆安装一次。安装脚本遇到不同的同名钩子时会停止，不覆盖已有配置。

```bash
sh .github/scripts/install-hooks.sh
git fetch origin
git switch --no-track -c feature/example origin/main
# 在工作分支完成开发、测试和提交
git switch develop
git pull --ff-only origin develop
git merge --no-ff feature/example
git push origin develop
```

用 `--no-ff` 保留合并记录。若改用 PR，将原工作分支推到 GitHub 后选择目标环境，推荐选择 Create a merge commit。

## PR 检查

按 [PR 模板](../.github/pull_request_template.md) 填写四节，使用模板中的二级标题。可在发起 PR 前检查正文。

```bash
python3 .github/scripts/check-pr.py --head "$(git branch --show-current)" --body-file /tmp/pr.md
```

GitHub Actions 在创建、重开、编辑、更新提交或标记待审时检查正文和来源。同仓库的违规 PR 会尝试转为草稿，来自 fork 的 PR 仅报告检查失败。草稿修正并通过检查后需重新标记 Ready for review。正文检查验证格式与非空内容，测试真实性仍需审查。

本地钩子检查直接提交、常见的违规合并来源及推送历史。推送前请先 fetch。Git 提交不记录可靠的来源分支名，已删除或已移动的分支无法总是还原。未安装钩子的客户端不受本地检查约束。GitHub 自动转草稿依赖 Actions 写入 PR 的权限，检查执行前存在时间窗口。为保留本地合并后推送的方式，不启用强制所有改动走 PR 的规则。
