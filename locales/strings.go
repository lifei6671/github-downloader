// Package locales embeds the user-visible strings used by the native interface.
package locales

import (
	"embed"
	"encoding/json"
)

//go:embed *.json
var files embed.FS
var catalogs = load()

func load() map[string]map[string]string {
	result := map[string]map[string]string{}
	for _, language := range []string{languageChinese, languageEnglish} {
		data, err := files.ReadFile(language + extJson)
		if err != nil {
			panic(err)
		}
		var messages map[string]string
		if err := json.Unmarshal(data, &messages); err != nil {
			panic(err)
		}
		result[language] = messages
	}
	return result
}
func T(language, key string) string {
	if message := catalogs[language][key]; message != emptyString {
		return message
	}
	if message := catalogs[languageEnglish][key]; message != emptyString {
		return message
	}
	return key
}
