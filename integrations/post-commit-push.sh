#!/bin/sh
# harness-hub post-commit hook — commit 即自动推送本仓的汇合点。
# 汇合点由 repo 级配置决定: git config hub.pushremote <name>
#   hub 仓    -> origin (GitHub, 仅 hub 源码)
#   shared 仓 -> 本机 bare 汇合点 (primary: sync / 主机: origin), 绝不指 GitHub
# 永不阻塞提交: 推送失败只告警, 由 hub-sync-audit cron 重试。
remote=$(git config hub.pushremote)
[ -z "$remote" ] && exit 0
branch=$(git rev-parse --abbrev-ref HEAD)
if git push -q "$remote" "$branch" 2>/dev/null; then
  exit 0
fi
echo "[post-commit] push to '$remote' failed; hub-sync-audit cron will retry/alert" >&2
exit 0
