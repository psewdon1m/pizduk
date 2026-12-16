#!/bin/sh
set -eu

go=${1:?Go executable is required}
destination=${2:?Copyright destination is required}

modules=$(CGO_ENABLED=0 GOOS=linux GOARCH=amd64 "$go" list -deps \
    -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/pizduk)
goroot=$("$go" env GOROOT)
go_release=${goroot##*/}
debian_go_copyright="/usr/share/doc/golang-${go_release#go-}-go/copyright"

emit_licenses() {
    label=$1
    directory=$2
    found=false
    for file in "$directory"/LICENSE* "$directory"/COPYING*; do
        if [ -f "$file" ]; then
            printf '\n%s (%s)\n\n' "$label" "${file##*/}"
            cat "$file"
            printf '\n'
            found=true
        fi
    done
    if [ "$found" = false ]; then
        printf 'License file missing for %s\n' "$label" >&2
        return 1
    fi
    for file in "$directory"/NOTICE* "$directory"/PATENTS; do
        if [ -f "$file" ]; then
            printf '\n%s (%s)\n\n' "$label" "${file##*/}"
            cat "$file"
            printf '\n'
        fi
    done
}

{
    emit_licenses Pizduk .
    if [ ! -f "$goroot/LICENSE" ] && [ -f "$debian_go_copyright" ]; then
        printf '\nGo runtime and standard library (Debian package copyright)\n\n'
        cat "$debian_go_copyright"
    else
        emit_licenses "Go runtime and standard library" "$goroot"
    fi
    printf '%s\n' "$modules" | LC_ALL=C sort -u |
        while IFS="$(printf '\t')" read -r module directory; do
            if [ -n "$module" ]; then
                emit_licenses "$module" "$directory" || exit 1
            fi
        done
} > "$destination"
