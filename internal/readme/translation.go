package readme

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	sentenceStops    = ".!?。！？"
	batchCount       = 16
	batchSize        = 4000
	maxBatches       = 32
	translateTimeout = 90 * time.Second
	queryField       = "q"
	targetCode       = "zh-Hans"
)

var ErrTranslation = errors.New("invalid translation")

type Progress func(done, total int)
type Translation map[string]string

func encode(engine network.Translator, items []string) ([]byte, error) {
	if engine == network.Google {
		return []byte(url.Values{queryField: items}.Encode()), nil
	}
	escaped := make([]string, len(items))
	for i, v := range items {
		escaped[i] = html.EscapeString(v)
	}
	return json.Marshal(escaped)
}

func decode(engine network.Translator, data []byte, n int) ([]string, error) {
	var rows []json.RawMessage
	if json.Unmarshal(data, &rows) != nil || len(rows) != n {
		return nil, ErrTranslation
	}
	out := make([]string, n)
	for i, row := range rows {
		var value string
		switch engine {
		case network.Google:
			if json.Unmarshal(row, &value) != nil {
				var fields []json.RawMessage
				if json.Unmarshal(row, &fields) != nil || len(fields) == first || json.Unmarshal(fields[first], &value) != nil {
					return nil, ErrTranslation
				}
			}
		case network.Microsoft:
			var item struct{ Translations []struct{ Text, To string } }
			if json.Unmarshal(row, &item) != nil || len(item.Translations) != one || !strings.EqualFold(item.Translations[first].To, targetCode) {
				return nil, ErrTranslation
			}
			value = html.UnescapeString(item.Translations[first].Text)
		}
		if strings.TrimSpace(value) == empty {
			return nil, ErrTranslation
		}
		out[i] = value
	}
	return out, nil
}

func batches(text []string) ([][]string, error) {
	var groups [][]string
	seen := make(map[string]bool)
	used := first
	for _, v := range text {
		if seen[v] || v == empty {
			continue
		}
		seen[v] = true
		n := utf8.RuneCountInString(v)
		if n > batchSize {
			return nil, ErrLarge
		}
		if len(groups) == first || len(groups[len(groups)-one]) == batchCount || used+n > batchSize {
			if len(groups) == maxBatches {
				return nil, ErrLarge
			}
			groups = append(groups, nil)
			used = first
		}
		idx := len(groups) - one
		groups[idx] = append(groups[idx], v)
		used += n
	}
	return groups, nil
}

// SplitText bounds long paragraphs at sentence or word boundaries.
func SplitText(text string) []string {
	if len(text) <= batchSize {
		return []string{text}
	}
	var out []string
	runes := []rune(text)
	for len(runes) > batchSize {
		n := batchSize
		for n > batchSize/pair && !unicode.IsSpace(runes[n-one]) && !strings.ContainsRune(sentenceStops, runes[n-one]) {
			n--
		}
		if n == batchSize/pair {
			n = batchSize
		}
		out = append(out, string(runes[:n]))
		runes = runes[n:]
	}
	return append(out, string(runes))
}

func (s *Service) Translate(ctx context.Context, b Book, engine network.Translator, text []string, progress Progress) (Translation, error) {
	gate := s.gates[engine]
	if gate == nil || len(text) == first {
		return nil, ErrTranslation
	}
	if !s.Valid(b) {
		return nil, ErrRevoked
	}
	groups, e := batches(text)
	if e != nil {
		return nil, e
	}
	file := s.file(b.ID, translationKey, b.Repo, b.Ref, b.Path, b.Digest, targetCode, string(engine))
	result := make(Translation)
	if readCache(file, &result) && len(result) > first {
		valid := true
		for _, t := range text {
			if result[t] == empty {
				valid = false
				break
			}
		}
		if valid && s.Valid(b) {
			return result, nil
		}
	}
	result = make(Translation)
	if b.Stale || time.Since(b.Checked) >= fresh {
		return nil, ErrStale
	}
	ctx, cancel := context.WithTimeout(ctx, translateTimeout)
	defer cancel()
	if err := s.check(ctx, b); err != nil {
		return nil, err
	}
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	s.mu.Lock()
	until := s.cooldown[engine]
	s.mu.Unlock()
	if time.Now().Before(until) {
		return nil, ErrLimited
	}
	for i, group := range groups {
		if progress != nil {
			progress(i, len(groups))
		}
		body, err := encode(engine, group)
		if err != nil {
			return nil, err
		}
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if !s.Valid(b) {
			return nil, ErrRevoked
		}
		data, until, err := s.net.Translate(ctx, engine, body)
		if err != nil {
			if !until.IsZero() {
				s.mu.Lock()
				s.cooldown[engine] = until
				s.mu.Unlock()
				return nil, ErrLimited
			}
			return nil, err
		}
		output, err := decode(engine, data, len(group))
		if err != nil {
			return nil, err
		}
		for j, v := range group {
			result[v] = output[j]
		}
	}
	if !s.Valid(b) {
		return nil, ErrRevoked
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.put(ctx, b.ID, b.stamp, file, result)
	return result, nil
}
