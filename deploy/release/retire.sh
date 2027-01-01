#!/usr/bin/env bash
# Takes the downloads away from all builds before the newest one, so that
# nobody installs an old build by mistake. Their pages and notes stay.
# Usage: retire.sh N, where N is the build that was just published.
# DRY_RUN=1 only says what it would do. Needs gh.
set -euo pipefail

new="${1:?which build is the newest?}"
[[ "$new" =~ ^[1-9][0-9]*$ ]] || { echo "not a build number: $new"; exit 1; }

# Never take the old files away before the new ones are known to be good.
dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT
gh release download "build-$new" --dir "$dir"
for file in "trapcat-setup_build-${new}_windows.exe" "trapcat_build-${new}_linux_amd64.tar.gz" "trapcat_build-${new}_windows_amd64.zip"; do
	test -s "$dir/$file" || { echo "build-$new has no $file"; exit 1; }
done
(cd "$dir" && sha256sum --check --quiet checksums.txt)
echo "build-$new is complete"

mark="**This is an old build, without downloads.**"
for tag in $(gh release list --limit 1000 --json tagName --jq '.[].tagName'); do
	n="${tag#build-}"
	[[ "$n" =~ ^[1-9][0-9]*$ ]] && ((n < new)) || continue
	# GitHub sometimes answers with an error, so look again what is left.
	for try in 1 2 3 4 5; do
		names="$(gh release view "$tag" --json assets --jq '.assets[].name')" || { names=unknown; sleep 5; continue; }
		[ "$try" != 1 ] || echo "$tag: $(grep -c . <<< "$names" || true) files"
		[ -n "$names" ] && [ -z "${DRY_RUN:-}" ] || break
		while read -r file; do
			gh release delete-asset "$tag" "$file" --yes < /dev/null || sleep 5
		done <<< "$names"
		names="left"
	done
	[ -z "${DRY_RUN:-}" ] || continue
	[ -z "$names" ] || { echo "$tag still has files. Run this again."; exit 1; }
	gh release view "$tag" --json body --jq .body > "$dir/notes.md"
	if ! grep -qF "$mark" "$dir/notes.md"; then
		{
			echo "> $mark Get the [latest build](https://github.com/${GITHUB_REPOSITORY:-trapcat-net/trapcat}/releases/latest) instead: it has all fixes."
			echo
			cat "$dir/notes.md"
		} > "$dir/new.md"
		gh release edit "$tag" --notes-file "$dir/new.md" > /dev/null
	fi
done
