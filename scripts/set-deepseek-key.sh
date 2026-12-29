#!/usr/bin/env bash
# Linux: use the same per-user directory as Go's os.UserConfigDir().
set +x
set -eu
umask 077

dir="${XDG_CONFIG_HOME:-$HOME/.config}/desk"
if [[ "$dir" != /* ]]; then
  echo '请将 XDG_CONFIG_HOME 设置为绝对路径。' >&2
  exit 1
fi
read -rsp 'DeepSeek API Key（输入不回显，回车保存）: ' key
printf '\n'
if [[ -z "$key" || "$key" == *[[:space:]]* ]]; then
  echo '密钥为空或含有空白字符，未保存。' >&2
  exit 1
fi

mkdir -p -- "$dir"
tmp=$(mktemp "$dir/.deepseek.XXXXXX")
trap 'rm -f -- "$tmp"' EXIT
printf '%s\n' "$key" > "$tmp"
mv -fT -- "$tmp" "$dir/deepseek.key"
printf '已保存到 %s/deepseek.key（仅当前用户可读写）。重启 Desk 后端后生效。\n' "$dir"
