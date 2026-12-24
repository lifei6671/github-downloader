package library

import (
	"context"
	"net/url"
	"regexp"
	"strings"
)

// Match the source's icon_url file segments. A ref containing a slash
// cannot be represented unambiguously in a submission.
const (
	submissionSegmentPattern = "^[A-Za-z0-9_.-]+$"
	submissionIconLimit      = 1024
)

var submissionSegment = regexp.MustCompile(submissionSegmentPattern)

// SubmissionIcon returns only the original public file behind a verified
// cache hit. Local overrides and extracted images have no shareable URL.
func (i *Icons) SubmissionIcon(ctx context.Context, id int64, repo, branch string) (string, error) {
	local, err := i.local(ctx, id, repo)
	if err != nil || local != nil {
		return emptyString, err
	}
	rec, data, err := i.cached(ctx, id, repo)
	if err != nil || data == nil || rec.Embedded || rec.PendingImage || rec.Reason != emptyString ||
		!iconRepo.MatchString(repo) || rec.Ref != branch || !submissionSegment.MatchString(branch) ||
		rec.Path == emptyString || iconPath(repo, branch, rec.Path) != rec.Path {
		return emptyString, err
	}
	file := repo + slash + branch + slash + rec.Path
	for part := range strings.SplitSeq(file, slash) {
		if part == dot || part == parentDir || !submissionSegment.MatchString(part) {
			return emptyString, nil
		}
	}
	u := url.URL{Scheme: httpsScheme, Host: rawHost, Path: slash + file}
	address := u.String()
	if len(address) > submissionIconLimit {
		return emptyString, nil
	}
	return address, nil
}
