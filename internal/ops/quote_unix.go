//go:build unix

package ops

import (
	"strconv"
	"strings"
)

// quoteArg quotes a for a POSIX shell where it needs it.
func quoteArg(a string) string {
	if strings.ContainsAny(a, "$`\\!") {
		return "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	if a == "" || strings.ContainsAny(a, " \t\"';&|<>*?()[]{}#~") {
		return strconv.Quote(a)
	}
	return a
}
