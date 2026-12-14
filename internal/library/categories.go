package library

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/lifei6671/github-downloader/internal/store"
)

const MaxCategoryNameLength = 32

var (
	ErrCategoryName   = errors.New("invalid category name")
	ErrCategoryExists = errors.New("category already exists")
)

func (l *Library) Categories(ctx context.Context) ([]store.Category, error) {
	return l.db.Categories(ctx)
}

func (l *Library) SaveCategory(ctx context.Context, c store.Category) (store.Category, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" || utf8.RuneCountInString(c.Name) > MaxCategoryNameLength || strings.ContainsAny(c.Name, "\r\n\x00") {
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

func (l *Library) DeleteCategory(ctx context.Context, id int64) error {
	err := l.db.DeleteCategory(ctx, id)
	if err == nil {
		l.Notify()
	}
	return err
}

func (l *Library) MoveApps(ctx context.Context, moves []store.CategoryMove) error {
	err := l.db.MoveApps(ctx, moves)
	if err == nil {
		l.Notify()
	}
	return err
}
