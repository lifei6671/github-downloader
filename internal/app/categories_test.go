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
	custom, err := db.SaveCategory(ctx, store.Category{Name: samplePersonal})
	must(err)
	existing, err := db.SaveCategory(ctx, store.Category{Name: sampleDevelopment})
	must(err)
	_, err = db.AddRepository(ctx, testOR, sampleCount12, existing.ID, nil)
	must(err)
	must(db.Close())

	a, err := Open(ctx, dir, false)
	must(err)
	list, err := a.Library.Categories(ctx)
	must(err)
	if len(list) != wantCount7 || list[firstIndex] != custom || list[secondIndex] != existing || list[thirdIndex].Name != sampleNetworking {
		t.Fatal(list)
	}
	entries, err := a.Store.Library(ctx)
	must(err)
	if len(entries) != singleItem || entries[firstIndex].CategoryID != existing.ID {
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
	if len(list) != emptyCount {
		t.Fatal(msgDeletedCategoriesWereRecreated, list)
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
	if err != nil || len(list) != wantCount6 || len(list) != len(defaults) {
		t.Fatal(err, list)
	}
	seen := map[string]bool{}
	for i, c := range list {
		if c.Icon == emptyString || c.Icon == sampleFolder || seen[c.Icon] {
			t.Fatal(msgExpectedDistinctPresetIcons, list)
		}
		seen[c.Icon] = true
		if c.Name != defaults[i].Name || c.Color != defaults[i].Color || c.Icon != defaults[i].Icon || c.SortOrder != i || c.ID <= unsetID {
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
	must(db.Put(ctx, sampleLibraryCategoriesSeeded, true))
	defaults := DefaultCategories(languageEnglish)
	for i, c := range defaults {
		before := store.Category{Name: c.Name}
		switch i {
		case sampleCount1:
			before.Icon = sampleTerminal
		case sampleCount2:
			before.Color = colorPurple
		case sampleCount3:
			before.Name = sampleCustomTools
		case sampleCount4:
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
	if len(cats) != wantCount5 || cats[firstIndex].Icon != defaults[firstIndex].Icon || cats[firstIndex].Color != defaults[firstIndex].Color || cats[secondIndex].Icon != sampleTerminal || cats[thirdIndex].Icon != sampleFolder || cats[thirdIndex].Color != colorPurple || cats[fourthIndex].Name != sampleCustomTools || cats[fourthIndex].Icon != sampleFolder || cats[fifthIndex].Icon != defaults[sixthIndex].Icon {
		t.Fatal(cats)
	}
	cats[firstIndex].Icon, cats[firstIndex].Color = sampleFolder, emptyString
	_, err = a.Library.SaveCategory(ctx, cats[firstIndex])
	must(err)
	must(a.Close())
	a, err = Open(ctx, dir, false)
	must(err)
	defer a.Close()
	after, err := a.Library.Categories(ctx)
	must(err)
	if len(after) != len(cats) || after[firstIndex] != cats[firstIndex] {
		t.Fatal(after)
	}
}

const (
	msgDeletedCategoriesWereRecreated = "deleted categories were recreated"
	msgExpectedDistinctPresetIcons    = "expected distinct preset icons"
	sampleCustomTools                 = "Custom tools"
	sampleDevelopment                 = "development"
	sampleFolder                      = "folder"
	sampleLibraryCategoriesSeeded     = "library_categories_seeded"
	sampleNetworking                  = "Networking"
	samplePersonal                    = "Personal"
	sampleTerminal                    = "terminal"
)
