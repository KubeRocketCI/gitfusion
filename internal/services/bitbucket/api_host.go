package bitbucket

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"

	"github.com/KubeRocketCI/gitfusion/internal/redirect"
)

// go-bitbucket sends the credential to the next page address of an answer without a check of its host.
type apiHostTransport struct {
	api  *url.URL
	next http.RoundTripper
}

func (t apiHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != t.api.Scheme || !redirect.SameHostAndPort(req.URL, t.api) {
		if req.Body != nil {
			_ = req.Body.Close()
		}

		return nil, &refusedHostError{
			refused: req.URL.Scheme + "://" + req.URL.Host,
			api:     t.api.Scheme + "://" + t.api.Host,
		}
	}

	return t.next.RoundTrip(req)
}

type refusedHostError struct {
	refused, api string
}

func (e *refusedHostError) Error() string {
	return fmt.Sprintf("refused a request to %s: the Bitbucket API is at %s", e.refused, e.api)
}

// net/url quotes each part of the address that it puts into the cause of a parse error.
var quotedAddressPart = regexp.MustCompile(` ?"(?:[^"\\]|\\.)*"`)

// The url.Error of a refused or invalid address contains its user-info, path or query.
func withoutRefusedAddress(err error) error {
	var refused *refusedHostError
	if errors.As(err, &refused) {
		return refused
	}

	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Op == "parse" {
		return fmt.Errorf("invalid request address: %s", quotedAddressPart.ReplaceAllString(urlErr.Err.Error(), ""))
	}

	return err
}
