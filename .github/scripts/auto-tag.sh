#!/usr/bin/env bash
set -euo pipefail

# Computes the next semantic version from conventional commits since the last
# tag and pushes an annotated tag when the result is release-worthy.
# Runs after CI succeeds on the latest commit of main.

git fetch origin --tags --force
git fetch origin main

HEAD_SHA=$(git rev-parse HEAD)
MAIN_SHA=$(git rev-parse origin/main)
if [ "$HEAD_SHA" != "$MAIN_SHA" ]; then
  echo "HEAD ($HEAD_SHA) is behind main ($MAIN_SHA); skipping tagging."
  exit 0
fi

LAST_TAG=$(git tag --list 'v*' --sort=-v:refname | head -n1 || true)
if [ -z "$LAST_TAG" ]; then
  echo "No existing version tag found; starting from v0.0.0."
  RANGE="HEAD"
  LAST_TAG="v0.0.0"
else
  echo "Last tag: $LAST_TAG"
  RANGE="${LAST_TAG}..HEAD"
fi

BUMP=""
if git log --format=%B "$RANGE" | grep -qE 'BREAKING[ -]CHANGE|^[A-Za-z]+(\([^)]*\))?!:'; then
  BUMP="major"
elif git log --format=%s "$RANGE" | grep -qE '^feat(\([^)]*\))?:'; then
  BUMP="minor"
elif git log --format=%s "$RANGE" | grep -qE '^(fix|perf|revert)(\([^)]*\))?:'; then
  BUMP="patch"
fi

if [ -z "$BUMP" ]; then
  echo "No release-worthy commits since $LAST_TAG; nothing to tag."
  exit 0
fi

VERSION="${LAST_TAG#v}"
IFS='.' read -r MAJOR MINOR PATCH <<< "${VERSION%%-*}"
case "$BUMP" in
  major)
    MAJOR=$((MAJOR + 1))
    MINOR=0
    PATCH=0
    ;;
  minor)
    MINOR=$((MINOR + 1))
    PATCH=0
    ;;
  patch)
    PATCH=$((PATCH + 1))
    ;;
esac
NEW_TAG="v${MAJOR}.${MINOR}.${PATCH}"

if git rev-parse -q --verify "refs/tags/$NEW_TAG" >/dev/null; then
  echo "Tag $NEW_TAG already exists; nothing to do."
  exit 0
fi

echo "Creating tag $NEW_TAG ($BUMP bump from $LAST_TAG)"
git config user.name "github-actions[bot]"
git config user.email "41898282+github-actions[bot]@users.noreply.github.com"
git tag -a "$NEW_TAG" -m "Release $NEW_TAG"
git push origin "$NEW_TAG"

if [ -n "${GITHUB_OUTPUT:-}" ]; then
  echo "tag=$NEW_TAG" >> "$GITHUB_OUTPUT"
fi
