#!/usr/bin/env bash
# release-notes.sh <tag>: prints Markdown release notes for <tag>, every
# change in its changelog-*.json files that the previous v* tag's lack, under
# a heading per platform when there is more than one file. A date lists no
# more changes than it gained, so one reworded since is not listed again.
set -euo pipefail
tag="${1:?usage: release-notes.sh <tag>}"
prev="$(git describe --tags --abbrev=0 --match 'v[0-9]*' "$tag^" 2>/dev/null || true)"
files=()
while IFS= read -r f; do files+=("$f"); done < <(git ls-tree --name-only "$tag" | grep -E '^changelog-.+\.json$')
[ "${#files[@]}" -gt 0 ] || { echo "$tag has no changelog-*.json" >&2; exit 1; }

title() {
    case "$1" in
        ios) echo iOS ;; macos) echo macOS ;; tvos) echo tvOS ;;
        *) echo "$(tr '[:lower:]' '[:upper:]' <<< "${1:0:1}")${1:1}" ;;
    esac
}

any=
for f in "${files[@]}"; do
    old='[]'
    if [ -n "$prev" ]; then old="$(git show "$prev:$f" 2>/dev/null || echo '[]')"; fi
    lines="$(git show "$tag:$f" | jq -r --argjson old "$old" \
        '($old | map({key: .date, value: (.changes | length)}) | from_entries) as $had
        | .[] | (.changes - [$old[].changes[]])[:[(.changes | length) - ($had[.date] // 0), 0] | max]
        | .[] | "- " + .')"
    [ -n "$lines" ] || continue
    if [ "${#files[@]}" -gt 1 ]; then
        p="${f#changelog-}"
        printf '%s### %s\n' "${any:+$'\n'}" "$(title "${p%.json}")"
    fi
    printf '%s\n' "$lines"
    any=1
done
[ -n "$any" ] || echo "No user-facing changes."
if [ -n "$prev" ]; then printf '\nSince %s.\n' "$prev"; fi
