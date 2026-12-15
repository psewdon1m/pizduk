package terminalconfig

import (
	"fmt"
	"strings"
)

func bashBlock(feature string) (string, error) {
	switch feature {
	case "editor":
		return "if [ -n \"${BASH_VERSION:-}\" ]; then\n    export EDITOR=micro VISUAL=micro\nfi\n", nil
	case "prompt":
		return `if [ -n "${BASH_VERSION:-}" ]; then
    case $- in
        *i*)
            if [ "$EUID" -eq 0 ]; then
                PS1='\[\e[34m\]┌──(\[\e[1;31m\]\u㉿\h\[\e[0;34m\])-[\[\e[1;39m\]\w\[\e[0;34m\]]\n└─\[\e[1;31m\]\$\[\e[0m\] '
            else
                PS1='\[\e[32m\]┌──(\[\e[1;34m\]\u㉿\h\[\e[0;32m\])-[\[\e[1;39m\]\w\[\e[0;32m\]]\n└─\[\e[1;34m\]\$\[\e[0m\] '
            fi
            ;;
    esac
fi
`, nil
	default:
		return "", fmt.Errorf("unknown terminal feature %q", feature)
	}
}

func updateBlock(before fileState, feature, block string, enable bool) (fileState, error) {
	startMarker, endMarker := "# >>> pizduk "+feature, "# <<< pizduk "+feature
	source := string(before.Body)
	start, end, offset := -1, -1, 0
	var variant string
	for _, row := range strings.SplitAfter(source, "\n") {
		line := strings.TrimSuffix(row, "\n")
		switch line {
		case startMarker, startMarker + " (new file)", startMarker + " (added newline)":
			if start != -1 {
				return before, fmt.Errorf("duplicate managed %s block", feature)
			}
			start, variant = offset, strings.TrimPrefix(line, startMarker)
		case endMarker:
			if start == -1 || end != -1 {
				return before, fmt.Errorf("unmatched managed %s marker", feature)
			}
			end = offset + len(row)
		}
		offset += len(row)
	}
	if start != -1 && end == -1 {
		return before, fmt.Errorf("incomplete managed %s block", feature)
	}
	if start == -1 && !enable {
		return before, nil
	}
	after := before
	if start == -1 {
		if !before.Exists {
			variant = " (new file)"
		} else if source != "" && !strings.HasSuffix(source, "\n") {
			source += "\n"
			variant = " (added newline)"
		}
		start, end = len(source), len(source)
	}
	prefix, suffix := source[:start], source[end:]
	if enable {
		after.Exists = true
		after.Body = []byte(prefix + startMarker + variant + "\n" + block + endMarker + "\n" + suffix)
		return after, nil
	}
	if variant == " (added newline)" && suffix == "" {
		prefix = strings.TrimSuffix(prefix, "\n")
	}
	after.Exists = variant != " (new file)" || prefix != "" || suffix != ""
	after.Body = []byte(prefix + suffix)
	return after, nil
}
