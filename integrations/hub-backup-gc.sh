#!/bin/bash
# hub-backup-gc.sh — hub/var/backup 保留策略(2026-12-15 用户批准):
# 超 30 天条目 → 打包 archive/retired-<日期>.tar.gz → tar 校验通过才删原件;校验失败零删除。
# hub/var 属 .stignore 本机层,两端各自跑各自的。
set -u
b="$HOME/harness-hub/hub/var/backup"
a="$b/archive"
log="$HOME/.hermes/logs/hub-backup-gc.log"
[ -d "$b" ] || { echo "GC-OK no-backup-dir"; exit 0; }
mkdir -p "$a"
cutoff=$(date -d '30 days ago' +%s)
names=()
while IFS= read -r d; do
  name=$(basename "$d")
  [ "$name" = archive ] && continue
  m=$(stat -c %Y "$d" 2>/dev/null) || continue
  [ "$m" -lt "$cutoff" ] && names+=("$name")
done < <(find "$b" -maxdepth 1 -mindepth 1 2>/dev/null)
if [ "${#names[@]}" -eq 0 ]; then echo "GC-OK nothing-over-30d"; exit 0; fi
ts=$(date +%Y%m%d)
out="$a/retired-$ts.tar.gz"
tar czf "$out" -C "$b" "${names[@]}" 2>>"$log"
if tar tzf "$out" >/dev/null 2>&1; then
  for n in "${names[@]}"; do rm -rf -- "$b/$n"; done
  printf '%s archived %d -> %s\n' "$(date '+%F %T')" "${#names[@]}" "$out" >> "$log"
  echo "GC-OK archived ${#names[@]}"
else
  rm -f "$out"
  echo "GC-FAIL tar verify failed, nothing deleted" >&2
  exit 1
fi
