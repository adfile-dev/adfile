package google

import "flag"

// DefinePlatformFlags defines the flags that set the platform's credentials
// and, for a server that stands in for Google's, where the platform is.
func DefinePlatformFlags(p *Platform, fs *flag.FlagSet) {
	fs.StringVar(&p.Endpoint,
		"endpoint", p.Endpoint,
		"base `url` of the google ads api, for a server that stands in"+
			" for it",
	)
	fs.StringVar(&p.TokenEndpoint,
		"token-endpoint", p.TokenEndpoint,
		"`url` the google refresh token is exchanged at, for a server"+
			" that stands in for it",
	)
	fs.StringVar(&p.AuthEndpoint,
		"auth-endpoint", p.AuthEndpoint,
		"`url` of the page a user signs in to google on, for a server"+
			" that stands in for it",
	)
	fs.StringVar(&p.ClientID,
		"client-id", p.ClientID,
		"google ads oauth client id",
	)
	fs.StringVar(&p.ClientSecret,
		"client-secret", p.ClientSecret,
		"google ads oauth client secret",
	)
	fs.StringVar(&p.RefreshToken,
		"refresh-token", p.RefreshToken,
		"google ads oauth refresh token of the user to act as",
	)
}
