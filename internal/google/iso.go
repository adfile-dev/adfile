package google

import (
	"strings"

	"adfile.dev/adfile/iso"
)

// Google Ads has a country as its two letters of ISO 3166-1, and a
// language as its two of ISO 639-1 but for the ones below, as the table of
// language codes in the API's reference has them.

// ownLanguageCodes is the languages Google Ads has another code for than
// ISO 639-1: Hebrew by the code the standard took back.
var ownLanguageCodes = map[iso.Language]string{
	iso.Hebrew: "iw",
}

// languageCode is the code Google Ads has a language by.
func languageCode(l iso.Language) string {
	if code, has := ownLanguageCodes[l]; has {
		return code
	}
	return l.Format(iso.Alpha2)
}

// languageOf is the language Google Ads has by a code. ok is false for a
// code that is no one language of ISO 639-1: Google has Chinese as two,
// "zh_CN" and "zh_TW", by how it is written.
func languageOf(code string) (l iso.Language, ok bool) {
	for l, own := range ownLanguageCodes {
		if strings.EqualFold(own, code) {
			return l, true
		}
	}
	l, err := iso.ParseLanguage(iso.Alpha2, code)
	return l, err == nil
}
