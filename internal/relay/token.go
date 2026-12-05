package relay

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"time"

	"adfile.dev/adfile/internal/tunnel"
)

// ErrToken is the error of a token that is not this relay's, was changed,
// or has expired. Which of them is not said to who sent it.
var ErrToken = errors.New("relay: the token is not good")

const (
	// macSize is the bytes of the HMAC a token ends with.
	macSize = 16

	// maxGrantLen is the most bytes the id of a grant may have.
	maxGrantLen = 255

	// tokenContext keeps the HMAC of a token from being one of anything
	// else the key signs.
	tokenContext = "adfile relay token v1\n"

	// endpointSize is the bytes of an endpoint's id in a token.
	endpointSize = 16
)

// Token is what an access token says: the endpoint an agent may reach,
// and the grant the machine that serves it gave the agent. Only the relay
// reads one, so it has no standard's format: the number of the key, when
// it expires, the endpoint's id, the grant, and an HMAC of them and of
// the relay's host, in base64.
type Token struct {
	// Endpoint is the endpoint's id, as [tunnel.EndpointID] makes it.
	Endpoint string

	// Grant is the id of the grant.
	Grant string

	// Expires is when the token is no longer taken, to the second.
	Expires time.Time
}

// Sign returns a token for a relay at a host, signed with the signing
// key. A token made for one host is not good at another.
func (s *Signing) Sign(host string, t Token) (string, error) {
	endpoint, ok := tunnel.DecodeEndpointID(t.Endpoint)
	if !ok || len(endpoint) != endpointSize {
		return "", errors.New("relay: malformed endpoint id")
	}
	if len(t.Grant) == 0 || len(t.Grant) > maxGrantLen {
		return "", errors.New("relay: a grant's id is of 1 to 255 bytes")
	}
	secret, has := s.Keys[s.Key]
	if !has {
		return "", errors.New("relay: no signing key")
	}
	b := make([]byte, 0, 1+8+len(endpoint)+1+len(t.Grant)+macSize)
	b = append(b, s.Key)
	b = binary.BigEndian.AppendUint64(b, uint64(t.Expires.Unix()))
	b = append(b, endpoint...)
	b = append(b, byte(len(t.Grant)))
	b = append(b, t.Grant...)
	b = append(b, mac(secret, host, b)...)
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Verify returns what a token says, if it was signed by one of the keys
// for the relay at host and has not expired at now. The error is
// [ErrToken] otherwise.
func (s *Signing) Verify(host, token string, now time.Time) (Token, error) {
	// A token is no longer than its longest grant makes it.
	const (
		minSize = 1 + 8 + endpointSize + 1 + 1 + macSize
		maxSize = minSize - 1 + maxGrantLen
	)
	if len(token) > base64.RawURLEncoding.EncodedLen(maxSize) {
		return Token{}, ErrToken
	}
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) < minSize {
		return Token{}, ErrToken
	}
	body, sum := b[:len(b)-macSize], b[len(b)-macSize:]
	secret, has := s.Keys[body[0]]
	if !has || !hmac.Equal(sum, mac(secret, host, body)) {
		return Token{}, ErrToken
	}
	// What follows was written by this relay, and is as Sign made it.
	var (
		expires  = time.Unix(int64(binary.BigEndian.Uint64(body[1:9])), 0)
		endpoint = body[9 : 9+endpointSize]
		grant    = body[9+endpointSize+1:]
	)
	if !now.Before(expires) {
		return Token{}, ErrToken
	}
	return Token{
		Endpoint: tunnel.EncodeEndpointID(endpoint),
		Grant:    string(grant),
		Expires:  expires,
	}, nil
}

// mac returns the HMAC of a token's body for a host.
func mac(secret []byte, host string, body []byte) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(tokenContext))
	h.Write([]byte(host))
	h.Write([]byte{'\n'})
	h.Write(body)
	return h.Sum(nil)[:macSize]
}
