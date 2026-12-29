#!/usr/bin/env bash

# Builds the body for the automated skill-regeneration PR: notes what
# triggered the run, pings the review team, and links the requiemsapi.com
# doc page for each API that changed so reviewers can spot-check it.

set -euo pipefail

OUTPUT_FILE="${1:-pr-body.md}"

{
  echo "Skills regenerated from \`apps/dashboard/config/api_docs\` after a release."
  echo ""
  echo "Triggered by: ${GITHUB_EVENT_NAME:-unknown} ${RELEASE_TAG:-}"
  echo ""
  echo "cc @bobadilla-tech/requiems-api — please review."

  apis="$(git status --porcelain -- apps/skills/skills/ | awk '{print $2}' | cut -d/ -f4 | sed -E 's/-(get|post|put|patch|delete)-.*$//' | sort -u)"
  if [ -n "$apis" ]; then
    echo ""
    echo "<details>"
    echo "<summary>Changed API doc pages to spot-check</summary>"
    echo ""
    echo "Verify each endpoint below is still current — links are built from the API's \`api_id\`, which doesn't always match the source YAML filename 1:1."
    echo ""
    echo "$apis" | while read -r api; do
      echo "- [$api](https://requiemsapi.com/en/apis/$api)"
    done
    echo ""
    echo "</details>"
  fi
} > "$OUTPUT_FILE"
