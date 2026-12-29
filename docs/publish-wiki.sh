#!/usr/bin/env bash
# Copies the documentation from this folder to the wiki of the repository.
#
#   docs/publish-wiki.sh             publish to the wiki of "origin"
#   docs/publish-wiki.sh <git-url>   publish to another wiki repository
#
# The wiki has to exist: create its first page on GitHub once (tab "Wiki").
# The wiki becomes a copy of this folder, so pages edited only there are lost.
set -euo pipefail

docs=$(cd "$(dirname "$0")" && pwd)
if [ $# -gt 0 ]; then
  url=$1
else
  url=$(git -C "$docs" remote get-url origin)
  url=${url%/}
  url=${url%.git}.wiki.git
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

git clone --quiet "$url" "$tmp/wiki" || {
  echo "Cannot open $url. Create the first page of the wiki on GitHub, then try again." >&2
  exit 1
}
cd "$tmp/wiki"
git rm -rq --ignore-unmatch .
mkdir -p images
cp "$docs"/*.md .
cp "$docs"/images/* images/

# In a wiki a link to a page has no ".md": [Library](Library.md#x) -> [Library](Library#x)
sed -E -i.bak 's/\]\(([A-Za-z0-9_-]+)\.md(#[^)]*)?\)/](\1\2)/g' ./*.md
rm -f ./*.bak

git add -A
if git diff --cached --quiet; then
  echo "The wiki is up to date."
  exit 0
fi
name=$(git -C "$docs" config user.name || true)
mail=$(git -C "$docs" config user.email || true)
git -c user.name="${name:-docs}" -c user.email="${mail:-docs@localhost}" \
  commit --quiet -m "Update from docs ($(git -C "$docs" rev-parse --short HEAD))"
git push --quiet origin HEAD
echo "The wiki is published."
