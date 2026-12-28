#!/usr/bin/env bash
# Decide whether a merge to main should publish a versioned release and
# calculate the next version.
#
# Rules:
#   - Only feature PRs create a new version automatically.
#   - A PR is a feature when it has the "feature" or "enhancement" label,
#     its title starts with a conventional feat prefix (feat: or feat(scope):),
#     or one of its commits starts with that prefix.
#   - Feature releases bump the minor version: 0.4.0 -> 0.5.0.
#   - Other merges (docs, fixes, chores, refactors) do not publish a release.
#   - workflow_dispatch can force patch, minor, major, or skip a release.
set -euo pipefail

bump="${BUMP:-auto}"
repo="${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is required}"
sha="${GITHUB_SHA:?GITHUB_SHA is required}"
feature_re='^feat(\([^)]*\))?!?:'

is_feature_merge() {
  local prs number labels title
  prs="$(gh api -H "Accept: application/vnd.github+json" \
    "repos/${repo}/commits/${sha}/pulls" \
    --jq '.[] | [.number, ((.labels // []) | map(.name | ascii_downcase) | join(",")), (.title // "")] | @tsv')"
  if [ -z "$prs" ]; then
    return 1
  fi

  while IFS=$'\t' read -r number labels title; do
    case ",${labels}," in
      *,feature,*|*,enhancement,*) return 0 ;;
    esac
    if printf '%s\n' "$title" | grep -Eiq "$feature_re"; then
      return 0
    fi
    if gh api "repos/${repo}/pulls/${number}/commits?per_page=100" \
      --jq '.[].commit.message' | grep -Eiq "$feature_re"; then
      return 0
    fi
  done <<< "$prs"
  return 1
}

write_output() {
  local release="$1" version="${2:-}" tag="${3:-}"
  if [ -n "${GITHUB_OUTPUT:-}" ]; then
    {
      printf 'release=%s\n' "$release"
      printf 'version=%s\n' "$version"
      printf 'tag=%s\n' "$tag"
    } >> "$GITHUB_OUTPUT"
  else
    printf 'release=%s\nversion=%s\ntag=%s\n' "$release" "$version" "$tag"
  fi
}

if [ "$bump" = "skip" ]; then
  echo "Release skipped by workflow_dispatch input."
  write_output false
  exit 0
fi

if [ "$bump" = "auto" ]; then
  if ! is_feature_merge; then
    echo "No feature PR detected for ${sha}; no new version will be published."
    write_output false
    exit 0
  fi
  bump="minor"
  echo "Feature PR detected for ${sha}; releasing next minor version."
fi

case "$bump" in
  patch|minor|major) ;;
  *)
    echo "release-version: unsupported bump '$bump' (use auto, patch, minor, major, or skip)" >&2
    exit 1
    ;;
esac

major=0
minor=0
patch=0
latest=""
while IFS= read -r tag; do
  if [[ "$tag" =~ ^v([0-9]+)\.([0-9]+)\.([0-9]+)$ ]]; then
    latest="$tag"
    major="${BASH_REMATCH[1]}"
    minor="${BASH_REMATCH[2]}"
    patch="${BASH_REMATCH[3]}"
    break
  fi
done < <(git tag --list 'v*' --sort=-v:refname)

case "$bump" in
  patch) patch=$((patch + 1)) ;;
  minor) minor=$((minor + 1)); patch=0 ;;
  major) major=$((major + 1)); minor=0; patch=0 ;;
esac

version="${major}.${minor}.${patch}"
tag="v${version}"
if git rev-parse -q --verify "refs/tags/${tag}" >/dev/null; then
  echo "release-version: tag ${tag} already exists" >&2
  exit 1
fi

echo "Next release: ${tag} (previous: ${latest:-none})"
write_output true "$version" "$tag"
