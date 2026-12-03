package commandline

import (
	"fmt"
	"strings"
)

// Split tokenizes a quoted session command without invoking a shell.
func Split(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	started := false
	flush := func() {
		if started {
			out = append(out, cur.String())
			cur.Reset()
			started = false
		}
	}
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		switch r {
		case '\\':
			if inSingle {
				cur.WriteRune(r)
			} else {
				escaped = true
			}
			started = true
		case '\'':
			started = true
			if !inDouble {
				inSingle = !inSingle
			} else {
				cur.WriteRune(r)
			}
		case '"':
			started = true
			if !inSingle {
				inDouble = !inDouble
			} else {
				cur.WriteRune(r)
			}
		case ' ', '\t':
			if inSingle || inDouble {
				cur.WriteRune(r)
			} else {
				flush()
			}
		default:
			started = true
			cur.WriteRune(r)
		}
	}
	if escaped || inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote or escape in array")
	}
	flush()
	return out, nil
}
