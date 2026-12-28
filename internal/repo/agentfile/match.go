package agentfile

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// snippetContext is how many bytes of text a snippet has on either side.
const snippetContext = 80

// Match looks for query, which must be lower-case, in content whatever its
// case. It returns the first occurrence with the text around it.
func Match(content, query string) (snippet string, ok bool) {
	at := strings.Index(strings.ToLower(content), query)
	if at < 0 {
		return "", false
	}
	start := max(0, original(content, at)-snippetContext)
	end := min(len(content), original(content, at+len(query))+snippetContext)
	for start > 0 && !utf8.RuneStart(content[start]) {
		start--
	}
	for end < len(content) && !utf8.RuneStart(content[end]) {
		end++
	}
	return content[start:end], true
}

// original returns where in content the character is that has the given offset
// in the lower-cased content. Some characters change length with their case.
func original(content string, lowered int) int {
	n := 0
	for i, r := range content {
		if n >= lowered {
			return i
		}
		n += utf8.RuneLen(unicode.ToLower(r))
	}
	return len(content)
}
