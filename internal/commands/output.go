package commands

import (
	"regexp"
	"strings"
)

var ansiRe = regexp.MustCompile("\x1B(?:\\[[0-9;?]*[A-Za-z]|\\][^\x07\x1B]*(?:\x07|\x1B\\\\))")

// ToMarkdownBlock wraps terminal-style command output in a fence whose length
// clears any backtick run in the text.
func ToMarkdownBlock(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	longest := 0
	for _, run := range regexp.MustCompile("`+").FindAllString(trimmed, -1) {
		if len(run) > longest {
			longest = len(run)
		}
	}
	n := 3
	if longest+1 > n {
		n = longest + 1
	}
	fence := strings.Repeat("`", n)
	return fence + "\n" + trimmed + "\n" + fence
}
