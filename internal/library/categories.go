package library

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/lifei6671/github-downloader/internal/store"
)

const MaxCategoryNameLength = 32

var (
	ErrCategoryName   = errors.New(errMsgCategoryName)
	ErrCategoryExists = errors.New(errMsgDuplicateCategory)
)

// CategoryNameTooLong counts user-perceived characters, including joined emoji.
func CategoryNameTooLong(name string) bool {
	if !utf8.ValidString(name) {
		return true
	}
	it := graphemes.FromString(name)
	for n := firstIndex; it.Next(); n++ {
		if n >= MaxCategoryNameLength {
			return true
		}
	}
	return false
}

func (l *Library) Categories(ctx context.Context) ([]store.Category, error) {
	return l.db.Categories(ctx)
}

func (l *Library) SaveCategory(ctx context.Context, c store.Category) (store.Category, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == emptyString || CategoryNameTooLong(c.Name) || strings.ContainsAny(c.Name, invalidCategoryChars) {
		return store.Category{}, ErrCategoryName
	}
	list, err := l.db.Categories(ctx)
	if err != nil {
		return store.Category{}, err
	}
	for _, other := range list {
		if other.ID != c.ID && strings.EqualFold(other.Name, c.Name) {
			return store.Category{}, ErrCategoryExists
		}
	}
	return l.db.SaveCategory(ctx, c)
}

func (l *Library) OrderCategories(ctx context.Context, list []store.Category) error {
	return l.db.OrderCategories(ctx, list)
}

func (l *Library) DeleteCategory(ctx context.Context, id int64) (store.CategoryDeletion, error) {
	deleted, err := l.db.DeleteCategory(ctx, id)
	if err == nil {
		l.Notify()
	}
	return deleted, err
}

func (l *Library) RestoreCategory(ctx context.Context, deleted store.CategoryDeletion) ([]store.CategoryMove, error) {
	list, err := l.db.Categories(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if strings.EqualFold(c.Name, deleted.Category.Name) {
			return nil, ErrCategoryExists
		}
	}
	moves, err := l.db.RestoreCategory(ctx, deleted)
	if err == nil {
		l.Notify()
	}
	return moves, err
}

func (l *Library) MoveApps(ctx context.Context, moves []store.CategoryMove) error {
	err := l.db.MoveApps(ctx, moves)
	if err == nil {
		l.Notify()
	}
	return err
}

const (
	errMsgCategoryName      = "invalid category name"
	errMsgDuplicateCategory = "category already exists"
	invalidCategoryChars    = "\r\n\x00"
)
