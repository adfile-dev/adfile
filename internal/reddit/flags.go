package reddit

import "flag"

// DefinePlatformFlags defines the flags that set the platform's credentials
// and, for a server that stands in for Reddit's, where the platform is.
func DefinePlatformFlags(p *Platform, fs *flag.FlagSet) {
	fs.StringVar(&p.Endpoint,
		"endpoint", p.Endpoint,
		"base `url` of the reddit ads api, for a server that stands in"+
			" for it",
	)
	fs.StringVar(&p.TokenEndpoint,
		"token-endpoint", p.TokenEndpoint,
		"`url` the reddit refresh token is exchanged at, for a server"+
			" that stands in for it",
	)
	fs.StringVar(&p.AuthEndpoint,
		"auth-endpoint", p.AuthEndpoint,
		"`url` of the page a user grants access to reddit on, for a"+
			" server that stands in for it",
	)
	fs.StringVar(&p.ClientID,
		"client-id", p.ClientID,
		"reddit ads developer application's client id",
	)
	fs.StringVar(&p.ClientSecret,
		"client-secret", p.ClientSecret,
		"reddit ads developer application's client secret",
	)
	fs.StringVar(&p.RedirectURI,
		"redirect-uri", p.RedirectURI,
		"redirect `url` the reddit ads developer application was"+
			" registered with",
	)
	fs.StringVar(&p.RefreshToken,
		"refresh-token", p.RefreshToken,
		"reddit ads oauth refresh token of the user to act as",
	)
}
