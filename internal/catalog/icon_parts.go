package catalog

import "encoding/hex"

const (
	iconIndexVersion = 1
	minIconParts     = 2
)

type iconIndex struct {
	Version  int      `json:"version"`
	ID       string   `json:"catalog_id"`
	Snapshot string   `json:"snapshot_hash"`
	Size     int      `json:"size"`
	SHA      string   `json:"sha256"`
	Parts    []string `json:"parts"`
}

// JoinIconParts accepts only the canonical partition of one snapshot. Every
// part except the last has a fixed length, including for multibyte JSON.
func JoinIconParts(data []byte, id, snapshot string, cached []byte, read func(int, string) ([]byte, error)) ([]byte, error) {
	var index iconIndex
	if len(data) > IconPartBytes || decode(data, &index) != nil ||
		index.Version != iconIndexVersion || index.ID != id || index.Snapshot != snapshot ||
		index.Size <= IconPartBytes || index.Size > MaxIconsBytes ||
		len(index.Parts) < minIconParts || len(index.Parts) != (index.Size-one)/IconPartBytes+one {
		return nil, ErrInvalid
	}
	for _, sha := range append(index.Parts, index.SHA) {
		if len(sha) != maxDigest {
			return nil, ErrInvalid
		}
		if _, err := hex.DecodeString(sha); err != nil {
			return nil, ErrInvalid
		}
	}
	var result []byte
	for n, hash := range index.Parts {
		start := len(result)
		end := min(start+IconPartBytes, index.Size)
		if end <= len(cached) && Digest(cached[start:end]) == hash {
			result = append(result, cached[start:end]...)
			continue
		}
		part, err := read(n, hash)
		if err != nil {
			return nil, err
		}
		if len(part) != end-start || Digest(part) != hash {
			return nil, ErrChanged
		}
		result = append(result, part...)
	}
	if Digest(result) != index.SHA {
		return nil, ErrChanged
	}
	return result, nil
}
