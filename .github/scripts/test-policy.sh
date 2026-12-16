#!/bin/sh
# Exercise Git hooks in an isolated clone and validate both PR input formats.
set -eu
cd "$(git rev-parse --show-toplevel)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

reject() {
    if "$@" >"$tmp/output" 2>&1; then
        echo "Unexpected success: $*" >&2
        exit 1
    fi
    cat "$tmp/output"
}

checker=.github/scripts/check-pr.py
cat > "$tmp/pr.md" <<'PR'
## 迭代背景
环境分支会接收未审核的直接提交。
## 迭代目标
保留两种合并方式。
## 改动范围
分支钩子及 PR 检查。
## 测试报告
临时仓库模拟直接推送，已拒绝。
PR
python3 "$checker" --head feature/demo --body-file "$tmp/pr.md"
python3 "$checker" --head main --body-file "$tmp/pr.md"
for head in develop test; do
    reject python3 "$checker" --head "$head" --body-file "$tmp/pr.md"
done
reject python3 "$checker" --head fix/demo --body-file .github/pull_request_template.md
sed 's/临时仓库.*/<!-- comment --> TODO/' "$tmp/pr.md" > "$tmp/empty.md"
reject python3 "$checker" --head fix/demo --body-file "$tmp/empty.md"
python3 -c 'import json, sys; print(json.dumps({"pull_request":{"head":{"ref":"fix/demo"},"body":sys.stdin.read()}}))' < "$tmp/pr.md" > "$tmp/event"
GITHUB_EVENT_PATH="$tmp/event" python3 "$checker"

git init -q --bare -b main "$tmp/remote"
git init -q -b main "$tmp/local"
cp -R .github "$tmp/local/"
cd "$tmp/local"
git config user.name Test
git config user.email test@example.org
git remote add origin "$tmp/remote"
git add .github
git commit -qm base
git branch develop
git branch test
git push -q origin main develop test
sh .github/scripts/install-hooks.sh
sh .github/scripts/install-hooks.sh
for branch in main develop test; do
    git switch -q "$branch"
    reject git commit --allow-empty -m direct
done
git switch -qc feature/demo main
git commit --allow-empty -qm change
git push -q origin feature/demo
reject git push origin HEAD:develop
git switch -q develop
git merge -q --no-ff --no-edit feature/demo
git push -q origin develop
git switch -q test
reject git push origin develop:test
reject git merge --no-ff --no-edit develop
git merge --abort
git merge -q --ff-only develop
reject git push origin test
git switch -q main
git merge -q --no-ff --no-edit feature/demo
git push -q origin main
git switch -q develop
git merge -q --no-ff --no-edit main
git push -q origin develop
echo 'Policy tests passed.'
