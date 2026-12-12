package downloader

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// EnqueueIn uses a single untrusted filename under the user's chosen directory.
// Pending tasks reserve names even before publication creates the final file.
func (e *Engine) EnqueueIn(ctx context.Context, r Resource, dir, name string) (Task, error) {
	if !filepath.IsAbs(dir) || !filepath.IsLocal(name) || strings.ContainsAny(name, invalidFilenameChars) ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.TrimRight(name, trailingNameChars) != name {
		return Task{}, errors.New(errMsgInvalidDownloadDestination)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return Task{}, err
	}
	e.enqueueMu.Lock()
	defer e.enqueueMu.Unlock()
	reserved := make(map[string]bool)
	for _, t := range e.Tasks() {
		if t.State != StateCompleted && t.State != StateCanceled {
			reserved[strings.ToLower(t.Path)] = true
		}
	}
	ext := filepath.Ext(name)
	if strings.HasSuffix(strings.ToLower(name), extTarGz) {
		ext = name[len(name)-7:]
	}
	for n := 0; ; n++ {
		if err := ctx.Err(); err != nil {
			return Task{}, err
		}
		file := name
		if n > 0 {
			file = fmt.Sprintf(numberedNameFormat, strings.TrimSuffix(name, ext), n, ext)
		}
		dest := filepath.Join(dir, file)
		if reserved[strings.ToLower(dest)] {
			continue
		}
		if _, err := os.Lstat(dest); errors.Is(err, os.ErrNotExist) {
			return e.enqueue(ctx, r, dest, true)
		} else if err != nil {
			return Task{}, err
		}
	}
}
