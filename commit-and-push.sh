#!/usr/bin/env bash
set -euo pipefail

# Ensure we are inside a git repository
if ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  echo "Error: not inside a git repository." >&2
  exit 1
fi

# Check for changes
if [ -z "$(git status --porcelain)" ]; then
  echo "No changes to commit."
  exit 0
fi

echo "Current changes:"
git status -s
echo

# Select commit type
types=("feat" "fix" "chore" "docs" "refactor" "test" "style" "perf" "ci" "build")
echo "Select type of change:"
select type in "${types[@]}"; do
  if [ -n "${type:-}" ]; then
    break
  fi
  echo "Invalid choice. Please enter a number from 1 to ${#types[@]}."
done

# Optional scope
read -r -p "Scope (optional, press Enter to skip): " scope
scope="$(echo "$scope" | xargs)"

# Commit message
message=""
while [ -z "$message" ]; do
  read -r -p "Commit message: " message
  message="$(echo "$message" | xargs)"
  if [ -z "$message" ]; then
    echo "Commit message cannot be empty."
  fi
done

if [ -n "$scope" ]; then
  full_message="${type}(${scope}): ${message}"
else
  full_message="${type}: ${message}"
fi

branch="$(git branch --show-current)"
echo
echo "Branch:  $branch"
echo "Message: $full_message"
read -r -p "Stage all changes, commit, and push? [y/N]: " confirm

case "$confirm" in
  [yY]|[yY][eE][sS])
    git add -A
    git commit -m "$full_message"
    git push origin "$branch"
    echo "Done!"
    ;;
  *)
    echo "Aborted."
    exit 0
    ;;
esac
