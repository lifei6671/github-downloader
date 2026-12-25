package app

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/lifei6671/github-downloader/internal/catalog"
	"github.com/lifei6671/github-downloader/internal/store"
	"github.com/lifei6671/github-downloader/locales"
)

//go:embed market_dictionary.json
var dictionaryBytes []byte

// MarketClass contains local resources only. The source cannot supply asset paths.
type MarketClass struct {
	Zh, En, Icon, Color string
}

var marketDictionary struct {
	Categories      map[string]MarketClass
	Purposes, Forms map[string][]string
}

func init() {
	if err := json.Unmarshal(dictionaryBytes, &marketDictionary); err != nil {
		panic(err)
	}
}

// The official dictionary includes categories with no current listings.
const marketCategoryOrder = "ai development editors cli system files transfer downloads network remote security audio video capture design documents productivity education games"
const MarketClassPrefix = "market_class_"

func DefaultCategories(lang string) []store.Category {
	ids := strings.Fields(marketCategoryOrder)
	list := make([]store.Category, len(ids))
	for n, id := range ids {
		x := marketDictionary.Categories[id]
		list[n] = store.Category{Name: locales.T(lang, MarketClassPrefix+id), Icon: x.Icon, Color: x.Color}
	}
	return list
}

// OfficialMarket requires both the repository binding and the expected catalog.
func (v *CatalogView) OfficialMarket() bool {
	return v != nil && v.Binding.IsMarket() && v.Source.ID == v.Binding.UUID
}

// MarketClass preserves the original meaning of reused IDs in old snapshots.
func (v *CatalogView) MarketClass(c catalog.Category) (MarketClass, bool) {
	if !v.OfficialMarket() {
		return MarketClass{}, false
	}
	return officialMarketClass(c)
}

func officialMarketClass(c catalog.Category) (MarketClass, bool) {
	x, ok := marketDictionary.Categories[c.ID]
	return x, ok && (x.Zh == c.Name || x.En == c.Name)
}

// A user's saved names survive language changes. A reused ID without
// its original label must only match the actual name in that snapshot.
func (s selectedCatalog) bookmarkCategory(id, lang string) store.MarketCategory {
	for _, c := range s.categories {
		if c.ID != id {
			continue
		}
		x, ok := officialMarketClass(c)
		if !ok {
			return store.MarketCategory{Name: c.Name}
		}
		if lang == languageEnglish {
			return store.MarketCategory{Name: x.En, Alternate: x.Zh}
		}
		return store.MarketCategory{Name: x.Zh, Alternate: x.En}
	}
	return store.MarketCategory{}
}

// MarketSearch builds a bilingual, offline index once per snapshot.
// Both languages remain searchable when the display language changes.
func (v *CatalogView) MarketSearch() map[string][]string {
	if !v.OfficialMarket() {
		return nil
	}
	names := map[string][]string{}
	for _, c := range v.Source.Categories {
		names[c.ID] = []string{strings.ToLower(c.Name)}
		if x, ok := v.MarketClass(c); ok {
			names[c.ID] = []string{strings.ToLower(x.Zh), strings.ToLower(x.En)}
		}
	}
	terms := make(map[string][]string, len(v.Items))
	for _, item := range v.Items {
		p := item.Package
		words := append([]string(nil), names[p.Category]...)
		for _, tag := range p.Tags {
			words = append(words, marketDictionary.Purposes[tag]...)
			words = append(words, marketDictionary.Forms[tag]...)
		}
		terms[p.ID] = words
	}
	return terms
}

// MatchesMarket keeps ordinary catalog queries independent of official aliases.
func (i CatalogItem) MatchesMarket(query string, terms map[string][]string) bool {
	if i.Matches(query, emptyString, catalog.AnyOS) {
		return true
	}
	q := strings.ToLower(strings.TrimSpace(query))
	for _, term := range terms[i.Package.ID] {
		if strings.Contains(term, q) {
			return true
		}
	}
	return false
}
