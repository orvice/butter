package modelgroup

import "strings"

const RefPrefix = "group:"

// ParseRef reports whether s is a model group reference and returns the group ID.
func ParseRef(s string) (id string, ok bool) {
	if !strings.HasPrefix(s, RefPrefix) {
		return "", false
	}
	id = strings.TrimPrefix(s, RefPrefix)
	if id == "" {
		return "", false
	}
	return id, true
}

// Ref returns the model reference string for a group ID.
func Ref(id string) string {
	return RefPrefix + id
}
