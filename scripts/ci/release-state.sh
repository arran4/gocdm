#!/usr/bin/env bash
# Read-only lookup includes drafts, even before a draft has a remote tag.
# Fail closed on API/JSON errors or duplicate release records.
set -euo pipefail
tag=${1:?tag required}
: "${GITHUB_REPOSITORY:?repository required}"
gh api --paginate "repos/$GITHUB_REPOSITORY/releases?per_page=100" |
  jq -ers --arg tag "$tag" '
    if length == 0 or any(.[]; type != "array") then error("Invalid releases response")
    elif any(.[][]; type != "object" or (.tag_name | type != "string") or (.draft | type != "boolean")) then error("Invalid release record")
    else [.[][] | select(.tag_name == $tag)] |
      if length == 0 then "absent"
      elif length != 1 then error("Ambiguous release")
      elif .[0].draft == true then "draft"
      elif .[0].draft == false then "published"
      else error("Missing release draft state")
      end
    end'
