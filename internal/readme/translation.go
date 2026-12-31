package readme

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/github"
	"github.com/lifei6671/github-downloader/internal/network"
)

const (
	sentenceStops         = ".!?。！？"
	batchCount            = 16
	batchSize             = 4000
	maxBatches            = 32
	translateTimeout      = 90 * time.Second
	microsoftMinInterval  = 500 * time.Millisecond
	microsoftSlowInterval = 2 * time.Second
	queryField            = "q"
	targetCode            = "zh-Hans"
	releaseTranslationKey = "release-translation"
)

var ErrTranslation = errors.New("invalid translation")

// Progress reports completed batches and newly available text, including
// a cached prefix on resume. The service never mutates delivered maps.
type Progress func(done, total int, confirmed Translation)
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

func (s *Service) translationFile(b Book, engine network.Translator) string {
	return s.file(b.ID, translationKey, b.Repo, b.Ref, b.Path, b.Digest, targetCode, string(engine))
}

func readTranslation(file string, text []string) (Translation, bool) {
	var result Translation
	if !readCache(file, &result) || len(result) == first {
		return nil, false
	}
	found, complete := false, true
	for _, t := range text {
		if t == empty {
			continue
		}
		if strings.TrimSpace(result[t]) == empty {
			delete(result, t)
			complete = false
		} else {
			found = true
		}
	}
	if !found {
		return nil, false
	}
	return result, complete
}

func cachedTranslation(file string, text []string) Translation {
	result, complete := readTranslation(file, text)
	if !complete {
		return nil
	}
	return result
}

// CachedTranslation never starts a translation or checks the network. An
// incomplete result can be displayed while the reader decides whether to resume.
func (s *Service) CachedTranslation(b Book, engine network.Translator, text []string) (Translation, bool) {
	if s.gates[engine] == nil || !s.Valid(b) {
		return nil, false
	}
	result, complete := readTranslation(s.translationFile(b, engine), text)
	if !s.Valid(b) {
		return nil, false
	}
	return result, complete
}

func (s *Service) Translate(ctx context.Context, b Book, engine network.Translator, text []string, progress Progress) (Translation, error) {
	if s.gates[engine] == nil || len(text) == first {
		return nil, ErrTranslation
	}
	if !s.Valid(b) {
		return nil, ErrRevoked
	}
	groups, err := batches(text)
	if err != nil {
		return nil, err
	}
	file := s.translationFile(b, engine)
	if result := cachedTranslation(file, text); result != nil && s.Valid(b) {
		return result, nil
	}
	run := readmeTranslation{book: b, engine: engine, groups: groups, result: make(Translation), progress: progress}
	// Renew the deadline and yield the engine between bounded windows.
	for run.done < len(groups) {
		if err := run.window(ctx, s); err != nil {
			return nil, err
		}
	}
	return run.result, nil
}

type readmeTranslation struct {
	book     Book
	engine   network.Translator
	groups   [][]string
	result   Translation
	progress Progress
	done     int
}

// Recheck the cache after acquiring the engine. Another reader may have
// advanced this document while we waited. Only report newly recovered text.
func (r *readmeTranslation) restore(file string) {
	var cached Translation
	if !readCache(file, &cached) {
		return
	}
	for word, value := range cached {
		if r.result[word] != empty || strings.TrimSpace(value) == empty {
			delete(cached, word)
		}
	}
	maps.Copy(r.result, cached)
	for r.done < len(r.groups) {
		if slices.ContainsFunc(r.groups[r.done], func(word string) bool { return r.result[word] == empty }) {
			break
		}
		r.done++
	}
	if r.progress != nil && len(cached) > first {
		r.progress(r.done, len(r.groups), cached)
	}
}

func (r *readmeTranslation) window(parent context.Context, s *Service) error {
	ctx, cancel := context.WithTimeout(parent, translateTimeout)
	defer cancel()
	gate := s.gates[r.engine]
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	b := r.book
	file := s.translationFile(b, r.engine)
	if err := s.checkResult(ctx, b.ID, b.stamp, file); err != nil {
		return err
	}
	r.restore(file)
	if r.done == len(r.groups) {
		return s.checkResult(ctx, b.ID, b.stamp, file)
	}
	validate := func() error {
		if !s.Valid(b) {
			return ErrRevoked
		}
		if b.Stale || time.Since(b.Checked) >= fresh {
			return ErrStale
		}
		return ctx.Err()
	}
	if err := validate(); err != nil {
		return err
	}
	if err := s.check(ctx, b); err != nil {
		return err
	}
	start := r.done
	defer func() {
		if r.done > start {
			// A failed or canceled request never enters result. Keep earlier
			// batches, subject to put's account and cache generation checks.
			s.put(context.WithoutCancel(ctx), b.ID, b.stamp, file, r.result)
		}
	}()
	end := min(start+maxBatches, len(r.groups))
	for r.done < end {
		group := r.groups[r.done]
		pending := make([]string, first, len(group))
		for _, word := range group {
			if r.result[word] == empty {
				pending = append(pending, word)
			}
		}
		if len(pending) == first {
			r.done++
			continue
		}
		batch, err := s.translateBatch(ctx, r.engine, pending, validate)
		if err != nil {
			return err
		}
		if err := validate(); err != nil {
			return err
		}
		maps.Copy(r.result, batch)
		r.done++
		if r.progress != nil {
			r.progress(r.done, len(r.groups), batch)
		}
	}
	return validate()
}

// TranslateRelease verifies the public repository even for an exact URL without
// a known ID. Its cache holds only the requested prose, not the rendered Markdown.
func (s *Service) TranslateRelease(ctx context.Context, target Target, release github.Release, engine network.Translator, text []string) (Translation, error) {
	if s.gates[engine] == nil || len(text) == first || target.ID < first {
		return nil, ErrTranslation
	}
	groups, err := batches(text)
	if err != nil {
		return nil, err
	}
	if len(groups) > maxBatches {
		return nil, ErrLarge
	}
	ctx, cancel := context.WithTimeout(ctx, translateTimeout)
	defer cancel()
	stamp := s.start(target.ID)
	parent, err := s.parent(ctx, target, stamp)
	if err != nil {
		return nil, err
	}
	if target.ID == first {
		target.ID = parent.ID
		stamp.Repo = s.start(target.ID).Repo
	}
	valid := func() bool { return s.valid(target.ID, stamp) }
	if !valid() {
		return nil, ErrRevoked
	}
	file := s.file(target.ID, releaseTranslationKey, target.Repo, key(text...), targetCode, string(engine))
	if result := cachedTranslation(file, text); result != nil && valid() {
		return result, nil
	}
	// A public parent does not establish that an old release body is current.
	// Check again after waiting for the engine and before each outgoing batch.
	owner, repo, _ := strings.Cut(target.Repo, slash)
	release.RepositoryID, release.Owner, release.Repo = target.ID, owner, repo
	result, err := s.translateReleaseGroups(ctx, engine, groups, func() error {
		if !valid() {
			return ErrRevoked
		}
		if err := s.git.CheckRepositoryRelease(ctx, release, release.Tag, false); err != nil {
			if errors.Is(err, github.ErrReleaseWithdrawn) || errors.Is(err, github.ErrSubscriptionIdentity) {
				return ErrStale
			}
			return err
		}
		if !release.FreshForUse() || !s.git.PreviewFresh(ctx, owner, repo, release.FetchedAt) {
			return ErrStale
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.put(ctx, target.ID, stamp, file, result)
	return result, nil
}

func (s *Service) translateReleaseGroups(ctx context.Context, engine network.Translator, groups [][]string, validate func() error) (Translation, error) {
	gate := s.gates[engine]
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	result := make(Translation)
	for _, group := range groups {
		batch, err := s.translateBatch(ctx, engine, group, validate)
		if err != nil {
			return nil, err
		}
		maps.Copy(result, batch)
	}
	if err := validate(); err != nil {
		return nil, err
	}
	return result, nil
}

// README and release notes share this state under the Microsoft engine gate.
// Measure from the request start so slow responses already cover the interval.
type microsoftPacing struct {
	next     time.Time
	interval time.Duration
}

func (s *Service) waitForTranslation(ctx context.Context, engine network.Translator) error {
	s.mu.Lock()
	until := s.cooldown[engine]
	s.mu.Unlock()
	// A server cooldown requires a new user attempt, never a queued retry.
	if time.Now().Before(until) {
		return ErrLimited
	}
	if engine != network.Microsoft {
		return ctx.Err()
	}
	if delay := time.Until(s.microsoft.next); delay > first {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	return ctx.Err()
}

func (s *Service) translateBatch(ctx context.Context, engine network.Translator, group []string, validate func() error) (Translation, error) {
	if err := s.waitForTranslation(ctx, engine); err != nil {
		return nil, err
	}
	body, err := encode(engine, group)
	if err != nil {
		return nil, err
	}
	if err = validate(); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if engine == network.Microsoft {
		s.microsoft.next = time.Now().Add(max(microsoftMinInterval, s.microsoft.interval))
	}
	data, until, err := s.net.Translate(ctx, engine, body)
	if err != nil {
		if !until.IsZero() {
			if engine == network.Microsoft {
				s.microsoft.interval = microsoftSlowInterval
			}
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
	if engine == network.Microsoft {
		s.microsoft.interval = max(microsoftMinInterval, s.microsoft.interval/pair)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	result := make(Translation, len(group))
	for j, v := range group {
		result[v] = output[j]
	}
	return result, nil
}
