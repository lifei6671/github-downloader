package locales

import "testing"

func TestCatalogsHaveMatchingKeys(t *testing.T) {
	for language, messages := range catalogs {
		for key := range catalogs["en"] {
			if messages[key] == "" {
				t.Errorf("%s missing %s", language, key)
			}
		}
		for key := range messages {
			if catalogs["en"][key] == "" {
				t.Errorf("extra key %s/%s", language, key)
			}
		}
	}
}
