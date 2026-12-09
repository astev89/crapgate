#!/bin/bash
# Branch coverage for crapgate -branches. gobco instruments one package per
# run, so this runs it for every package and keeps one -stats file each.
# Run from the module root. gobco instruments the default build only, so a
# build that needs tags is refused rather than measured partly.
set -euo pipefail
out="${1:-branch-coverage}"
for flag in $(go env GOFLAGS); do
	case "$flag" in
	-tags=* | --tags=* | \"-tags=* | \'-tags=* | -race | -race=* | --race | --race=*)
		echo "gobco instruments default-build files only; remove $flag from GOFLAGS or skip branch coverage" >&2
		exit 2
		;;
	esac
done
packages=$(go list -f '{{.Dir}}' ./...)
if [ -z "$packages" ]; then
	echo "go list found no packages" >&2
	exit 2
fi
rm -rf "$out"
mkdir -p "$out"
n=0
while IFS= read -r dir; do
	n=$((n + 1))
	rel="${dir#"$PWD"}"
	rel="${rel#/}"
	status=0
	gobco -stats "$out/$n.json" "./$rel" >"$out/$n.log" 2>&1 || status=$?
	if [ ! -e "$out/$n.json" ] || grep -q '^go test .*: exit status' "$out/$n.log"; then
		echo "gobco failed for ./$rel (exit $status); see $out/$n.log" >&2
		exit 2
	fi
done <<<"$packages"
echo "branch coverage for $n packages in $out/"
