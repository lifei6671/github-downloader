package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSubscriptionRejectsStaleRedownload(t *testing.T) {
	s := openLibrary(t, filepath.Join(t.TempDir(), sampleTestDb))
	ctx := t.Context()
	c := Authorization{
		RepositoryID: sampleID12, ReleaseID: sampleID3, AssetID: sampleID8,
		Job: sampleBatch, Kind: sampleHistorical, Revision: sampleRevision1, RuleRevision: sampleRevision1,
		Resource: []byte(sampleEmptyObject), Tag: oneText, State: AuthorizationApproved,
		Fingerprint: testA, Directory: sampleOneSubscriptions,
	}
	requireOK(t, s.RecordCandidate(ctx, c))
	requireOK(t, s.CommitDispatch(ctx, c, testA, testA, DispatchLinked, sampleEmptyObject))
	c.Fingerprint = testB
	requireOK(t, s.RecordCandidate(ctx, c))
	// The cancellation lands after candidate validation, before the insert.
	requireOK(t, s.SaveTerminalTask(ctx, testA, sampleEmptyObject, DispatchCanceled))
	if err := s.CommitDispatch(ctx, c, testB, testB, DispatchLinked, sampleEmptyObject); !errors.Is(err, ErrStaleSubscription) {
		t.Fatal(err)
	}
	tasks, err := s.Tasks(ctx)
	requireOK(t, err)
	if len(tasks) != wantCount1 || tasks[firstIndex].ID != testA {
		t.Fatal(tasks)
	}
	c.RedownloadTaskID = testA
	requireOK(t, s.CommitDispatch(ctx, c, testB, testB, DispatchLinked, sampleEmptyObject))
}

func TestCandidateOwnership(t *testing.T) {
	s := openLibrary(t, filepath.Join(t.TempDir(), sampleTestDb))
	ctx := t.Context()
	c := Authorization{RepositoryID: sampleID12, ReleaseID: sampleID3, AssetID: sampleID8, Job: sampleWatch, Kind: sampleRecurring, Revision: sampleRevision1, RuleRevision: sampleRevision2, Tag: oneText, Resource: []byte(sampleEmptyObject), Rules: []string{sampleAndroid}, State: AuthorizationEligible, Fingerprint: testA, Directory: sampleOneSubscriptions}
	requireOK(t, s.RecordCandidate(ctx, c))
	requireOK(t, s.RecordCandidate(ctx, c))
	c.Job = sampleBatch
	c.Kind = sampleHistorical
	c.Directory = sampleTwoSubscriptions
	requireOK(t, s.RecordCandidate(ctx, c))
	requireOK(t, s.StopSubscriptionJob(ctx, c.Job, sampleCount1))
	if !errors.Is(s.RecordCandidate(ctx, c), ErrStaleSubscription) {
		t.Fatal(msgRevived)
	}
	var assets, owners int
	var active, stopped string
	requireOK(t, s.db.QueryRow(sqlTestSELECTSELECTCountFROMSubscription).Scan(&assets, &owners, &active, &stopped))
	if assets != wantCount1 || owners != wantCount2 || active != sampleOneSubscriptions || stopped != sampleTwoSubscriptions {
		t.Fatal(assets, owners, active, stopped)
	}
}

const (
	msgRevived    = "revived"
	sampleAndroid = "android"
	sampleBatch   = "batch"

	sampleEmptyObject                        = "{}"
	sampleHistorical                         = "historical"
	sampleOneSubscriptions                   = "one"
	sampleRecurring                          = "recurring"
	sampleRevision1                          = 1
	sampleRevision2                          = 2
	sampleTestDb                             = "test.db"
	sampleTwoSubscriptions                   = "two"
	sampleWatch                              = "watch"
	sqlTestSELECTSELECTCountFROMSubscription = `SELECT (SELECT count(*) FROM subscription_assets),count(*),
 max(CASE WHEN state='eligible' THEN directory END), max(CASE WHEN state='revoked' THEN directory END)
 FROM subscription_job_assets`
)
