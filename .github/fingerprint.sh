#!/usr/bin/env bash
# Prints a fingerprint of everything a service is built from: ./.github/fingerprint.sh gateway
#
# Go says which files and library versions the service really uses, so it stays the same when something else changes,
# like a test, another service, or a library only another service needs. It compiles nothing.
set -euo pipefail

service="$1"
cd "$(dirname "$0")/.."
export GOOS=linux GOARCH=amd64 CGO_ENABLED=0
module="$(go list -m)"

# One line per library version and per file of this repository. The standard library has no module, the Go version in
# go.mod stands for it.
parts="$(go list -deps -f '{{with .Module}}{{if .Main}}{{range $.GoFiles}}file {{$.ImportPath}}/{{.}}
{{end}}{{range $.EmbedFiles}}file {{$.ImportPath}}/{{.}}
{{end}}{{else}}library {{.Path}} {{.Version}}{{end}}{{end}}' "./cmd/$service" | tr -d '\r' | sort -u)"

files="$(sed -n "s#^file $module/##p" <<< "$parts")"
files+=$'\n'"cmd/$service/Dockerfile"$'\n'".dockerignore"
if [ "$service" = backend ]; then
  # The website is built into the backend.
  files+=$'\n'"$(git ls-files service/backend/frontend | grep -v '_test\.go$')"
fi

# Git's hash of each file's content, so line endings on someone's machine don't matter.
contents="$(grep -v '^$' <<< "$files" | sort -u | xargs -d '\n' git ls-files -s -- | sort)"
libraries="$(grep '^library ' <<< "$parts")"
go_version="$(grep -E '^(go|toolchain) ' go.mod | tr -d '\r')"

printf '%s\n' "$go_version" "$libraries" "$contents" | sha256sum | cut -c 1-32
