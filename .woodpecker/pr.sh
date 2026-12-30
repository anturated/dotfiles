#!/usr/bin/env bash
set -euo pipefail

# needs: git curl jq

branch=pill-flake-update
base=$CI_REPO_DEFAULT_BRANCH

api() {
  local method=$1 path=$2
  shift 2
  curl -sSf -X "$method" \
    -H "Authorization: token $FORGEJO_TOKEN" \
    -H "Content-Type: application/json" \
    "https://git.anturated.dev/api/v1/repos/$CI_REPO$path" "$@"
}

open_pr() {
  api GET "/pulls?state=open&limit=50" |
    jq -r --arg branch "$branch" 'map(select(.head.ref == $branch)) | first | .number // empty'
}

comment() {
  jq -n --arg body "$2" '{body: $body}' | api POST "/issues/$1/comments" -d @- >/dev/null
}

# pipeline link + cache misses from the check step, if any
report() {
  printf '[CHECKS FAILED](%s)\n' "$CI_PIPELINE_URL"
  if [[ -s .ci-uncached-new ]]; then
    printf '\n%s\n' "$1"
    # shellcheck disable=SC2016
    sed -E 's/^([^ ]+) (.*)$/- \1: `\2`/' .ci-uncached-new
  fi
}

# push the branch, open the pr or comment on the one we have opened
fail() {
  # note: push ONLY if we failed and something changed.
  # otherwise it runs a check on the new branch and chokes the ongoing update
  if [[ $(git rev-list --count "$CI_COMMIT_SHA..$branch" 2>/dev/null || echo 0) == 0 ]]; then
    echo "no commit - no pr"
    return
  fi
  git push -f -u origin "$branch"

  local pr
  pr=$(open_pr)
  if [[ -n $pr ]]; then
    comment "$pr" "$(report "Still missing from cache:")"
    return
  fi

  jq -n \
    --arg head "$branch" \
    --arg base "$base" \
    --arg body "$(report "Not in the binary cache:")" \
    '{head: $head, base: $base, title: "flake: bump (auto)", body: $body}' |
    api POST /pulls -d @- >/dev/null
}

# merge through the open pr if there is one, otherwise push directly
merge() {
  local pr
  pr=$(open_pr)
  if [[ -n $pr ]]; then
    local sha
    sha=$(git rev-parse "$branch")
    git push -f origin "$branch"

    # note: forgejo updates the pr head asynchronously after a push
    for _ in $(seq 30); do
      [[ $(api GET "/pulls/$pr" | jq -r .head.sha) == "$sha" ]] && break
      sleep 2
    done

    comment "$pr" "[CHECKS PASSED]($CI_PIPELINE_URL)"
    if jq -n --arg sha "$sha" \
      '{Do: "fast-forward-only", head_commit_id: $sha, delete_branch_after_merge: true}' |
      api POST "/pulls/$pr/merge" -d @-; then
      return
    fi
    echo "merging pr #$pr failed, pushing directly"
  fi

  git checkout "$base"
  git merge --ff-only "$branch"
  git push -u origin "$base"
  git push origin --delete "$branch" || true
}

"$@"
