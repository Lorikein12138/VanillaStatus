#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  printf 'Usage: %s <output-zip>\n' "$0" >&2
  exit 2
fi
output_dir=$(cd "$(dirname "$1")" && pwd)
output_zip="$output_dir/$(basename "$1")"
project_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
frontend_commit=3bfca4c119321e152f0881bd692145f0ff6226b2

if [[ $(node -p 'process.versions.node.split(".")[0]') != 24 || $(bun --version) != 1.4.2 ]]; then
  printf 'Glass requires Node.js 24 and Bun 1.4.2\n' >&2
  exit 2
fi

build_dir=$(mktemp -d)
trap 'rm -rf -- "$build_dir"' EXIT
git -C "$build_dir" init --quiet
git -C "$build_dir" fetch --quiet --depth=1 https://github.com/imengying/Komari-Glass.git "$frontend_commit"
git -C "$build_dir" checkout --quiet --detach FETCH_HEAD
git -C "$build_dir" apply --check "$project_dir/frontend/glass.patch"
git -C "$build_dir" apply "$project_dir/frontend/glass.patch"
(
  cd "$build_dir"
  bun install --frozen-lockfile
  bun run build
)
shopt -s nullglob
archives=("$build_dir"/release/*.zip)
test "${#archives[@]}" -eq 1
cp -- "${archives[0]}" "$output_zip"
