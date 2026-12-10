package meta

import (
	"maps"

	"adfile.dev/adfile"
)

// Tag implements [adfile.Platform]. The parameters go in the creative's
// url_tags, which Meta adds to the URL of a click. An ad with url_tags
// written in the configuration keeps them.
func (p *Platform) Tag(ad adfile.Ad, utm adfile.UTM) adfile.Ad {
	block := ad.Platforms[Name]
	if _, written := block["url_tags"]; written {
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
	block["url_tags"] = query
	ad.Platforms = map[string]adfile.Block{
		Name: block,
	}
	return ad
}

// Untag implements [adfile.Platform]: the parameters are the ad's
// url_tags, where they are nothing but them.
func (p *Platform) Untag(ad adfile.Ad) (adfile.Ad, adfile.UTM) {
	return adfile.Untag(ad, Name, "url_tags")
}
