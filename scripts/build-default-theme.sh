#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
project_dir="$PWD"
frontend_commit=1dba84a866b326a47d549c3cbee3aa09e2d024cc
build_dir=$(mktemp -d)
trap 'rm -rf -- "$build_dir"' EXIT

git -C "$build_dir" init --quiet --initial-branch=master
git -C "$build_dir" fetch --quiet --depth=1 https://github.com/komari-monitor/komari-web.git "$frontend_commit"
git -C "$build_dir" checkout --quiet --detach FETCH_HEAD
git -C "$build_dir" apply --check "$project_dir/frontend/default-theme.patch"
git -C "$build_dir" apply "$project_dir/frontend/default-theme.patch"
(
  cd "$build_dir"
  npm ci
  npm run build
)

test -f "$build_dir/dist/index.html"
theme_dir="$project_dir/web/public/defaultTheme"
mkdir -p "$theme_dir"
tar -cf "$build_dir/dist.tar" -C "$build_dir/dist" .
zstd -19 -T2 -q -f "$build_dir/dist.tar" -o "$theme_dir/dist.tar.zst"
cp "$build_dir/komari-theme.json" "$theme_dir/"
