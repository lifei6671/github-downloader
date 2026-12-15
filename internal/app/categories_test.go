package app

import (
	"path/filepath"
	"testing"

	"github.com/lifei6671/github-downloader/internal/store"
)

func TestCategoryDefaultsOnUpgrade(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.Open(filepath.Join(dir, databaseFilename))
	must(err)
	prefs := Defaults()
	prefs.Language = languageEnglish
	must(db.Put(ctx, preferencesKey, prefs))
	custom, err := db.SaveCategory(ctx, store.Category{Name: "Personal"})
	must(err)
	existing, err := db.SaveCategory(ctx, store.Category{Name: "development"})
	must(err)
	_, err = db.AddRepository(ctx, "o/r", 12, existing.ID, nil)
	must(err)
	must(db.Close())

	a, err := Open(ctx, dir, false)
	must(err)
	list, err := a.Library.Categories(ctx)
	must(err)
	if len(list) != 7 || list[0] != custom || list[1] != existing || list[2].Name != "Networking" {
		t.Fatal(list)
	}
	entries, err := a.Store.Library(ctx)
	must(err)
	if len(entries) != 1 || entries[0].CategoryID != existing.ID {
		t.Fatal(entries)
	}
	for _, c := range list {
		_, err := a.Library.DeleteCategory(ctx, c.ID)
		must(err)
	}
	prefs.Language = languageChinese
	must(a.Save(ctx, prefs))
	must(a.Close())
	a, err = Open(ctx, dir, false)
	must(err)
	defer a.Close()
	list, err = a.Library.Categories(ctx)
	must(err)
	if len(list) != 0 {
		t.Fatal("deleted categories were recreated", list)
	}
}

func TestCategoryDefaultsNewLibrary(t *testing.T) {
	a, err := Open(t.Context(), t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	list, err := a.Library.Categories(t.Context())
	defaults := DefaultCategories(languageChinese)
	if err != nil || len(list) != 6 || len(list) != len(defaults) {
		t.Fatal(err, list)
	}
	seen := map[string]bool{}
	for i, c := range list {
		if c.Icon == "" || c.Icon == "folder" || seen[c.Icon] {
			t.Fatal("expected distinct preset icons", list)
		}
		seen[c.Icon] = true
		if c.Name != defaults[i].Name || c.Color != defaults[i].Color || c.Icon != defaults[i].Icon || c.SortOrder != i || c.ID <= 0 {
			t.Fatal(c)
		}
	}
}

func TestCategoryUpgradeLegacyIconsOnce(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.Open(filepath.Join(dir, databaseFilename))
	must(err)
	must(db.Put(ctx, "library_categories_seeded", true))
	defaults := DefaultCategories(languageEnglish)
	for i, c := range defaults {
		before := store.Category{Name: c.Name}
		switch i {
		case 1:
			before.Icon = "terminal"
		case 2:
			before.Color = "purple"
		case 3:
			before.Name = "Custom tools"
		case 4:
			continue
		}
		_, err = db.SaveCategory(ctx, before)
		must(err)
	}
	must(db.Close())
	a, err := Open(ctx, dir, false)
	must(err)
	cats, err := a.Library.Categories(ctx)
	must(err)
	if len(cats) != 5 || cats[0].Icon != defaults[0].Icon || cats[0].Color != defaults[0].Color || cats[1].Icon != "terminal" || cats[2].Icon != "folder" || cats[2].Color != "purple" || cats[3].Name != "Custom tools" || cats[3].Icon != "folder" || cats[4].Icon != defaults[5].Icon {
		t.Fatal(cats)
	}
	cats[0].Icon, cats[0].Color = "folder", ""
	_, err = a.Library.SaveCategory(ctx, cats[0])
	must(err)
	must(a.Close())
	a, err = Open(ctx, dir, false)
	must(err)
	defer a.Close()
	after, err := a.Library.Categories(ctx)
	must(err)
	if len(after) != len(cats) || after[0] != cats[0] {
		t.Fatal(after)
	}
}
