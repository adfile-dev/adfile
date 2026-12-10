package meta

import "flag"

// DefinePlatformFlags defines the flags that set the platform's credentials
// and, for a server that stands in for Meta's, where the platform is.
func DefinePlatformFlags(p *Platform, fs *flag.FlagSet) {
	fs.StringVar(&p.Endpoint,
		"endpoint", p.Endpoint,
		"base `url` of the meta graph api, for a server that stands in"+
			" for it",
	)
	fs.StringVar(&p.AccessToken,
		"access-token", p.AccessToken,
		"meta access token with ads_management, as a system user has one",
	)
}
