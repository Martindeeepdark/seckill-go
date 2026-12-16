#!/bin/sh
set -eu
cd "$(git rev-parse --show-toplevel)"
if git config --get core.hooksPath >/dev/null; then
    echo "已配置 core.hooksPath，请将 .github/hooks 下的检查并入现有 hooks。" >&2
    exit 1
fi
dir=$(git rev-parse --git-path hooks)
mkdir -p "$dir"
for hook in .github/hooks/*; do
    dest="$dir/${hook##*/}"
    if [ -e "$dest" ] && ! cmp -s "$hook" "$dest"; then
        echo "已有 $dest，请手动合并，未覆盖现有 hooks。" >&2
        exit 1
    fi
done
for hook in .github/hooks/*; do
    install -m 755 "$hook" "$dir/"
done
