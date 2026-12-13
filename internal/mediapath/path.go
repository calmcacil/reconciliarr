package mediapath

import (
	"path"
	"strings"
	"unicode"
)

func Valid(s string) bool {
	if s == "" || strings.Contains(s, `\`) || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return false
	}
	for part := range strings.SplitSeq(s, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

func Clean(s string) (string, bool) {
	if !path.IsAbs(s) || !Valid(s) {
		return "", false
	}
	return path.Clean(s), true
}

func Under(s, root string) bool {
	return root == "/" || s == root || strings.HasPrefix(s, root+"/")
}
