#!/bin/sh
# Raccoglie le licenze delle librerie comprese nel binario, che vanno
# distribuite insieme a esso.
set -e

section() { printf '\n\n===== %s =====\n\n' "$1"; }

echo "ScribIdea includes the following components."
section "Go standard library"
cat "$(go env GOROOT)/LICENSE"
GOOS=linux go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/scribidea |
	sort -u | while IFS='|' read -r path version dir; do
	section "$path $version"
	found=
	for f in "$dir"/LICENSE* "$dir"/COPYING* "$dir"/NOTICE*; do
		[ -f "$f" ] || continue
		found=1
		cat "$f"
	done
	[ -n "$found" ] || { echo "licenza non trovata: $path" >&2; exit 1; }
done
