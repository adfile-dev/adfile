package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"
)

// maxClientDocument is the most bytes a client's document is read for.
const maxClientDocument = 64 << 10

// fetcher reads a client's document from the network. The address is one
// an agent gave, so it is dialed only where it is public, no redirect is
// followed, and neither the time nor the size is the other end's to say.
var fetcher = &http.Client{
	Timeout: 5 * time.Second,
	Transport: &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: 3 * time.Second,
			Control: publicOnly,
		}).DialContext,
		TLSHandshakeTimeout:   3 * time.Second,
		ResponseHeaderTimeout: 3 * time.Second,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// publicOnly refuses a connection to an address that is not of the
// public internet, after the name was resolved: what a name resolves to
// is the name's owner's to say.
func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	private := ip == nil ||
		ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast()
	if private {
		return fmt.Errorf(
			"relay: %s is not a public address",
			host,
		)
	}
	return nil
}

// FetchClient reads the document at a client id, which is an https
// address, from the network.
func FetchClient(ctx context.Context, id string) (*Client, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, id, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := fetcher.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"relay: the client's document: status %d",
			res.StatusCode,
		)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxClientDocument+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxClientDocument {
		return nil, errors.New("relay: the client's document is too large")
	}
	c := new(Client)
	if err := json.Unmarshal(body, c); err != nil {
		return nil, err
	}
	return c, nil
}
