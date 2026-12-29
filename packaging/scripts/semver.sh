#!/bin/sh
set -eu

raw="${1:-}"
raw="${raw#v}"
if [ -z "$raw" ]; then
  printf '0.1.0\n'
  exit 0
fi

# Garante MAJOR.MINOR.PATCH preservando sufixo de pré-lançamento e removendo metadados +build.
base="$(printf '%s' "$raw" | cut -d- -f1 | cut -d+ -f1)"
sufixo=""
case "$raw" in
  *-*) sufixo="-$(printf '%s' "$raw" | cut -d- -f2- | cut -d+ -f1)" ;;
esac

IFS=. read -r major minor patch _rest <<EOF
$base
EOF

major="${major:-0}"
minor="${minor:-0}"
patch="${patch:-0}"
printf '%s.%s.%s%s\n' "$major" "$minor" "$patch" "$sufixo"
