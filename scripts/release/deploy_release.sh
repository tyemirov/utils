#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat <<'USAGE'
Usage:
  deploy_release.sh --proxy <url> [options]

Releases the current default-branch commit end to end. The command prepares the
release, publishes it to GitHub, and activates it through the Go module proxy.

When HEAD is already a prepared release, the command continues that release
without another CI run or version. Run it again after a failed publication.

Options:
  --proxy <url>               Go module proxy that serves the published version
  --bump <patch|minor|major>  SemVer bump when no exact version is supplied. Default: patch
  --version <value>           Exact release version
  --dry-run                   Validate and report the plan without a release
  --help                      Show this help text
USAGE
}

proxy=""
version=""
dry_run="false"
release_args=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --proxy)
      [[ $# -ge 2 ]] || { echo "error: --proxy requires a value" >&2; exit 1; }
      proxy="$2"
      shift 2
      ;;
    --bump)
      [[ $# -ge 2 ]] || { echo "error: --bump requires a value" >&2; exit 1; }
      release_args+=("$1" "$2")
      shift 2
      ;;
    --version)
      [[ $# -ge 2 ]] || { echo "error: --version requires a value" >&2; exit 1; }
      version="$2"
      release_args+=("$1" "$2")
      shift 2
      ;;
    --dry-run)
      dry_run="true"
      release_args+=("$1")
      shift
      ;;
    --help|-h)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown argument: $1" >&2
      usage
      exit 1
      ;;
  esac
done
[[ -n "${proxy}" ]] || { echo "error: --proxy is required" >&2; exit 1; }

script_directory="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$(git rev-parse --show-toplevel)"
manifest="$(git rev-parse --git-path mprlab-release)/manifest.json"

manifest_value() {
  python3 -c 'import json, sys; print(json.load(open(sys.argv[1], encoding="utf-8"))[sys.argv[2]])' "${manifest}" "$1"
}

head_commit="$(git rev-parse HEAD)"
if [[ -f "${manifest}" ]] && [[ "$(manifest_value release_commit)" == "${head_commit}" ]]; then
  prepared_version="$(manifest_value version)"
  if [[ -n "${version}" ]] && [[ "${version}" != "${prepared_version}" ]]; then
    echo "error: prepared release is ${prepared_version}; requested ${version}" >&2
    exit 1
  fi
  echo "==> [deploy] Continuing prepared release ${prepared_version}"
else
  default_ref="$(git symbolic-ref --short refs/remotes/origin/HEAD)"
  echo "==> [deploy] Checking HEAD against ${default_ref}"
  git fetch --tags origin
  released_version="$(git tag --points-at HEAD --list 'v*' --sort=-version:refname | sed -n '1p')"
  if [[ -n "${released_version}" ]]; then
    echo "error: HEAD is already released as ${released_version} and has no prepared artifact in this checkout" >&2
    exit 1
  fi
  if [[ "${head_commit}" != "$(git rev-parse "${default_ref}")" ]]; then
    echo "error: HEAD must match ${default_ref}; merge the change and update the local default branch" >&2
    exit 1
  fi
  "${script_directory}/prepare_release.sh" "${release_args[@]}"
  if [[ "${dry_run}" == "true" ]]; then
    exit 0
  fi
  prepared_version="$(manifest_value version)"
fi

if [[ "${dry_run}" == "true" ]]; then
  "${script_directory}/publish_release.sh" --dry-run
  exit 0
fi
echo "==> [deploy] Publishing ${prepared_version}"
"${script_directory}/publish_release.sh"
echo "==> [deploy] Activating ${prepared_version} through ${proxy}"
"${script_directory}/deploy_go_module_artifact.sh" --proxy "${proxy}" --version "${prepared_version}"
