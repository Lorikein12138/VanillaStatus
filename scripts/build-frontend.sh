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
      node -e "if(require('./Lite-theme.json').version !== '1.3.2') process.exit(1)"
    fi
    grep -Fq 'vanillastatus-visibility' dist/index.html
  )
}

build_frontend Lite-web 2.4.1 66ef556c209538a3620f5bd25574c45ae7136ed1
build_frontend Lite-theme v1.3.2 10063b7ddcffe463df992b372997bdc73ecc6436

node scripts/compress-frontend-assets.mjs "$work/Lite-web/dist" "$work/Lite-theme/dist"

# Replace only generated outputs after both applications have passed.
rm -rf -- web/public/systemUI/dist web/public/bundledThemes/Lite-theme
mkdir -p web/public/systemUI web/public/bundledThemes/Lite-theme
cp -R "$work/Lite-web/dist" web/public/systemUI/
cp -R "$work/Lite-theme/"{dist,Lite-theme.json,preview.png} web/public/bundledThemes/Lite-theme/
