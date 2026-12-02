package google

import (
	"maps"

	"adfile.dev/adfile"
)

// Tag implements [adfile.Platform]. The parameters go to the ad's final
// URL suffix, as they are and none added, which leaves the URL itself as it
// is: an ad whose URL changes is reviewed again. An ad that has a suffix
// written in the configuration keeps it.
func (p *Platform) Tag(ad adfile.Ad, utm adfile.UTM) adfile.Ad {
	block := ad.Platforms[Name]
	if _, written := block["url_suffix"]; written {
		return ad
	}
	query := utm.Query()
	if query == "" {
		return ad
	}
	block = maps.Clone(block)
	if block == nil {
		block = make(adfile.Block)
	}
	block["url_suffix"] = query
	ad.Platforms = map[string]adfile.Block{
		Name: block,
	}
	return ad
}

// Untag implements [adfile.Platform]: the parameters are those of the
// ad's final URL suffix, where it is nothing but them.
func (p *Platform) Untag(ad adfile.Ad) (adfile.Ad, adfile.UTM) {
	return adfile.Untag(ad, Name, "url_suffix")
}
