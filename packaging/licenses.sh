#!/bin/sh
# Prints the licenses of everything webb's program holds: Go, the modules it is built
# from, and the PDFium inside one of them.
set -eu
cd "$(dirname "$0")/.."

show() {
	printf '\n%s\n----------------------------------------\n\n' "$1"
	cat "$2"
	echo
}

show Go "$(go env GOROOT)/LICENSE"
modules=$(go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/webb | sort -u)
echo "$modules" | while read -r module directory; do
	found=
	for file in "$directory"/LICENSE* "$directory"/LICENCE* "$directory"/COPYING* "$directory"/NOTICE*; do
		[ -f "$file" ] || continue
		show "$module" "$file"
		found=yes
	done
	[ "$found" ] || { echo "$module has no license file" >&2; exit 1; }
done
cat packaging/licenses/pdfium.txt
