// Package identity resolves the four renamed members, never CLI synonyms.
package identity

import (
	"slices"
	"strings"
)

type rename struct {
	old, current string
	historical   []string
}

// Publication names are part of the image reference. These are the exact
// pre-rename release pins in Rynaro/eidolons at 7877f158d.
var renamed = []rename{
	{"atlas", "locke", strings.Fields("1.3.0 1.2.2 1.4.0 1.4.1 1.4.2 1.5.0 1.5.1 1.5.2 1.5.3 1.6.0 1.6.1 1.7.0 1.7.1 1.7.2 1.8.0 1.9.0 1.9.1 1.10.0 1.11.0 1.12.0 1.12.1 1.13.0 1.14.0")},
	{"idg", "orran", strings.Fields("1.1.5 1.2.0 1.2.1 1.2.2 1.2.3 1.3.0 1.3.1 1.4.0 1.4.1 1.4.2 1.5.0 1.6.0 1.7.0 1.8.0 1.8.1 1.9.0 1.10.0 1.11.0")},
	{"forge", "ignis", strings.Fields("1.2.1 1.3.0 1.3.1 1.3.2 1.3.3 1.4.0 1.4.1 1.5.0 1.5.1 1.5.2 1.6.0 1.7.0 1.8.0 1.9.0 1.9.1 1.10.0 1.11.0")},
	{"vigil", "nashu", strings.Fields("1.0.3 1.1.0 1.1.1 1.1.2 1.1.3 1.2.0 1.2.1 1.3.0 1.3.1 1.3.2 1.4.0 1.4.1 1.5.0 1.6.0 1.6.1 1.7.0 1.8.0 1.9.0")},
}

// Canonical supplies a comparison key and never alters stored evidence.
func Canonical(id string) string {
	for _, pair := range renamed {
		if id == pair.old {
			return pair.current
		}
	}
	return id
}

// Names returns the only valid installed spellings for a logical member.
func Names(id string) []string {
	for _, pair := range renamed {
		if id == pair.old || id == pair.current {
			return []string{pair.current, pair.old}
		}
	}
	return []string{id}
}

// ImageName preserves published image refs independently of the invocation ID.
func ImageName(id, version string) string {
	for _, pair := range renamed {
		if id == pair.old || id == pair.current {
			if slices.Contains(pair.historical, strings.TrimPrefix(version, "v")) {
				return pair.old
			}
			return pair.current
		}
	}
	return id
}
