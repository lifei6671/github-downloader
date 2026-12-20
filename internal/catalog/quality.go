package catalog

import "encoding/json"

// QualityObservation is paired with a replay by numeric identity, never by filename.
type QualityObservation struct {
	ID       string           `json:"repository_id"`
	Created  string           `json:"created_at,omitempty"`
	Observed string           `json:"observed_at"`
	Releases []QualityRelease `json:"releases,omitempty"`
}

// QualityRelease groups counters from a complete release page set.
type QualityRelease struct {
	ID     string         `json:"release_id"`
	Assets []QualityAsset `json:"assets,omitempty"`
}

// QualityAsset distinguishes a missing count from a real zero.
type QualityAsset struct {
	ID        string `json:"asset_id"`
	Downloads *int64 `json:"download_count,omitempty"`
}

// QualityInput returns an independent sidecar only for requested, complete observations.
func (r DiscoveryReport) QualityInput(replay DiscoveryInput) ([]byte, error) {
	if len(r.Quality) == zero {
		return nil, nil
	}
	samples := make(map[string]RepositorySample)
	for _, s := range replay.Samples {
		samples[s.Repository.ID] = s
	}
	for _, q := range r.Quality {
		s, ok := samples[q.ID]
		if !ok || s.Partial || q.Observed != s.Observed || len(s.Releases) != len(q.Releases) {
			return nil, ErrInvalid
		}
		delete(samples, q.ID)
		for i, rel := range q.Releases {
			v := s.Releases[i]
			if !v.Complete || v.ID != rel.ID || len(v.Assets) != len(rel.Assets) {
				return nil, ErrInvalid
			}
			ids := make(map[string]bool)
			for _, a := range v.Assets {
				ids[a.ID] = true
			}
			for _, a := range rel.Assets {
				if !ids[a.ID] || a.Downloads != nil && *a.Downloads < zero {
					return nil, ErrInvalid
				}
				delete(ids, a.ID)
			}
		}
	}
	b, err := json.Marshal(struct {
		Version int                  `json:"version"`
		Rows    []QualityObservation `json:"rows"`
	}{DiscoveryVersion, r.Quality})
	if err != nil || len(b) > MaxBytes {
		return nil, ErrInvalid
	}
	return b, nil
}
