package store

import (
	"strings"
	"testing"
	"time"
)

const (
	repoLookup  = "known_repository (repository_id=?)"
	pathLookup  = "repository_path (repo=?"
	historyScan = "SCAN h"
)

func TestRepositoryLookupPlans(t *testing.T) {
	s, _ := QueryFixture(t, nil)
	for _, test := range []struct {
		query   string
		args    []any
		indexes []string
	}{
		{sqlCheckEntries + sqlCheckPath + sqlEntryOrder, []any{sampleID1}, []string{pathLookup, sampleHistoryRecent}},
		{sqlOtherReleaseTag, []any{sampleID1, sampleCount2, testV1}, []string{repoLookup, sampleHistoryAsset}},
		{sqlMarketIdentity, []any{repositoryKey, testOR, sampleID1, noTimestamp, emptyString}, []string{repoLookup, pathLookup}},
		{sqlResolveRemovedConflict, []any{emptyString, repositoryKey, emptyString, sampleID1, noTimestamp}, []string{repoLookup}},
	} {
		rows, err := s.db.Query(sampleEXPLAINQUERYPLAN+test.query, test.args...)
		requireOK(t, err)
		var plan strings.Builder
		for rows.Next() {
			var a, b, c int
			var text string
			requireOK(t, rows.Scan(&a, &b, &c, &text))
			plan.WriteString(text)
		}
		requireOK(t, rows.Err())
		requireOK(t, rows.Close())
		for _, index := range test.indexes {
			if !strings.Contains(plan.String(), index) || strings.Contains(plan.String(), historyScan) {
				t.Error(index, plan.String())
			}
		}
	}
}

func TestCheckEntriesPreservePathAndLatestHistory(t *testing.T) {
	s, _ := QueryFixture(t, nil)
	ctx := t.Context()
	now := time.Now()
	for _, h := range []History{
		{TaskID: testOld, CatalogOrigin: testOld, CompletedAt: now.Add(-time.Hour)},
		{TaskID: testB, CatalogOrigin: testB, CompletedAt: now},
		{TaskID: testA, CatalogOrigin: testA, CompletedAt: now, Tag: testV1, ReleaseID: sampleID1},
	} {
		requireOK(t, s.RecordDownload(ctx, testOR, sampleID1, h))
	}
	other, err := s.AddRepository(ctx, testOR2, sampleID2, unsetID, nil)
	requireOK(t, err)
	unrelated, err := s.AddRepository(ctx, testAB, sampleID3, unsetID, nil)
	requireOK(t, err)
	requireOK(t, s.SaveRefresh(ctx, sampleID1, repositoryKey, RefreshState{LastSuccessAt: now}))
	states, err := s.RefreshStatesFor(ctx, other)
	requireOK(t, err)
	if len(states) != sampleCount2 || states[unrelated] != nil || !states[sampleID1][repositoryKey].LastSuccessAt.Equal(now) {
		t.Fatal(states)
	}
	got, err := s.CheckEntries(ctx, other)
	requireOK(t, err)
	if len(got) != sampleCount2 || !got[firstIndex].SharedPath || len(got[firstIndex].History) != oneRow || got[firstIndex].History[firstIndex].CatalogOrigin != testA || len(got[sampleCount1].History) != emptyCount {
		t.Fatal(got)
	}
	found, err := s.HasOtherReleaseTag(ctx, sampleID1, sampleID2, testV1)
	requireOK(t, err)
	if !found {
		t.Fatal(testV1)
	}
	found, err = s.HasOtherReleaseTag(ctx, sampleID1, sampleID1, testV1)
	requireOK(t, err)
	if found {
		t.Fatal(testV1)
	}
	requireOK(t, s.RemoveEntry(ctx, other))
	got, err = s.CheckEntries(ctx, other)
	requireOK(t, err)
	if len(got) != emptyCount {
		t.Fatal(got)
	}
}
