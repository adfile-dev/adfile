package openai

import "flag"

// DefinePlatformFlags defines the flags that set the platform's credentials
// and, for a server that stands in for OpenAI's, where the platform is.
func DefinePlatformFlags(p *Platform, fs *flag.FlagSet) {
	fs.StringVar(&p.Endpoint,
		"endpoint", p.Endpoint,
		"base `url` of the openai advertiser api, for a server that"+
			" stands in for it",
	)
	fs.StringVar(&p.APIKey,
		"api-key", p.APIKey,
		"openai ads advertiser api key, which is of one ad account",
	)
}
