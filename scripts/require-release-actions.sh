#!/usr/bin/env bash
# Source before any release build, key lookup or remote write. A generic CI
# flag or a workflow in a fork must not enable the production release path.
if [[ ${GITHUB_ACTIONS:-} != true || ${GITHUB_REPOSITORY:-} != jiusheng6/MyDouyin ]]; then
  echo 'Release builds and uploads require GitHub Actions in jiusheng6/MyDouyin.' >&2
  exit 1
fi
if [[ ${GH_REPO:-$GITHUB_REPOSITORY} != "$GITHUB_REPOSITORY" ]]; then
  echo 'GitHub Actions release target must be jiusheng6/MyDouyin.' >&2
  exit 1
fi
