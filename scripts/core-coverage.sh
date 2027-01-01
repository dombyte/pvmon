#!/bin/sh
# Fails when a statement of the core (AGENTS.md section 5.1) has no test.
# Usage: core-coverage.sh <coverprofile of "go test ./...">
set -eu
profile=$1
core='/internal/(transport|profile|collector|site|storage|database|maintenance|util|config|health)/'
core="$core|/profiles/|/internal/app/(config|runtime|serve|sources|transport|retention|backup|job|location)[.]go"
core="$core|/cmd/(data|reclass|importsolis)[.]go"
# A core path that moved would pass without a word.
for dir in transport profile collector site storage database maintenance util config health; do
    grep -q "/internal/$dir/" "$profile" || { echo "core package internal/$dir: no coverage data"; exit 1; }
done
missed=$(awk -v core="$core" '$(NF-1) > 0 && $NF == 0 && $1 ~ core && $1 !~ /\/(mocks|clocktest)\// { print $1 }' "$profile")
[ -z "$missed" ] && exit 0
echo "$missed"
echo "core statements without a test: $(echo "$missed" | wc -l) blocks"
exit 1
