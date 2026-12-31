#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
root="$PWD"
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT

build_frontend() {
  local name="$1" tag="$2" revision="$3"
  local src="$work/$name"
  git clone --depth 1 --branch "$tag" "https://github.com/nuomiiiii/$name.git" "$src"
  (
    cd "$src"
    if [[ "$(git rev-parse HEAD)" != "$revision" ]]; then
      echo "Unexpected $name revision for $tag" >&2
      exit 1
    fi
    git apply --whitespace=error "$root/patches/$name.patch"
    npm ci
    npm test
    if [[ "$name" == Lite-web ]]; then
      VITE_SYSTEM_UI_BUILD=1 VITE_BASE_URL=/system-assets/ npm run build
      grep -Fq '/system-assets/' dist/index.html
    else
      npm run build
      test -f Lite-theme.json
      test -f preview.png
      test -f dist/index.html
      grep -Fq '/favicon.png' dist/index.html
      grep -Fq '/assets/index.' dist/index.html
      node -e "if(require('./Lite-theme.json').version !== '1.3.1') process.exit(1)"
    fi
    grep -Fq 'vanillastatus-visibility' dist/index.html
  )
}

build_frontend Lite-web 2.4.0 7c9e26ac34a4760d41a85e575164440b227abab1
build_frontend Lite-theme v1.3.1 05b8a4baf9f540c268c4d3a9032d65c594ec8a71

# Replace only generated outputs after both applications have passed.
rm -rf -- web/public/systemUI/dist web/public/bundledThemes/Lite-theme
mkdir -p web/public/systemUI web/public/bundledThemes/Lite-theme
cp -R "$work/Lite-web/dist" web/public/systemUI/
cp -R "$work/Lite-theme/"{dist,Lite-theme.json,preview.png} web/public/bundledThemes/Lite-theme/
