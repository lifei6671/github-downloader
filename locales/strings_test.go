package locales

import "testing"

func TestCatalogsHaveMatchingKeys(t *testing.T) {
	for language, messages := range catalogs {
		for key := range catalogs[languageEnglish] {
			if messages[key] == emptyString {
				t.Errorf(msgMissing, language, key)
			}
		}
		for key := range messages {
			if catalogs[languageEnglish][key] == emptyString {
				t.Errorf(msgExtraKey, language, key)
			}
		}
	}
}
