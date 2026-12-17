package github

import "strings"

const versionPrefix = "v"

// ComparableTag preserves the library's semver input, never the display value.
func ComparableTag(tag string) string { return versionPrefix + strings.TrimPrefix(tag, versionPrefix) }

// FirstPublished preserves GitHub's order within a release page.
func FirstPublished(rows []Release) Release {
	for _, r := range rows {
		if !r.Draft && r.ID > previewUnknownID && !r.PublishedAt.IsZero() {
			return r
		}
	}
	return Release{}
}
