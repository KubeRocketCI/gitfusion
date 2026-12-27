// Package redirect keeps a GitServer token on the host and port of the GitServer after an HTTP redirect.
package redirect

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const schemeHTTPS = "https"

// NewClient returns an HTTP client for requests that carry a GitServer token.
func NewClient() *http.Client {
	return &http.Client{Transport: guard{}}
}

// net/http sends PRIVATE-TOKEN (GitLab), and Authorization set by a transport (go-github), also to another host.
// An error from http.Client.CheckRedirect contains the raw Location header, with its user-info and query.
type guard struct{}

func (guard) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}

	if err := check(req, resp); err != nil {
		_ = resp.Body.Close()

		return nil, err
	}

	return resp, nil
}

// check errors name only the scheme, host and port of the new address: its other parts can hold a secret.
func check(req *http.Request, resp *http.Response) error {
	from := req.URL

	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther:
		if !isRead(req.Method) {
			return fmt.Errorf("%s answered with a redirect of a %s that changes it to a GET: status %d",
				from.Host, req.Method, resp.StatusCode)
		}
	case http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return nil
	}

	location := resp.Header.Get("Location")
	if location == "" {
		return nil
	}

	to, err := from.Parse(location)
	if err != nil {
		return fmt.Errorf("%s answered with a redirect to an invalid address", from.Host)
	}

	if from.Scheme == schemeHTTPS && to.Scheme != schemeHTTPS {
		return fmt.Errorf("%s answered with a redirect from https to %s", from.Host, to.Scheme)
	}

	if !SameHostAndPort(to, from) {
		return fmt.Errorf("%s answered with a redirect to another host or port: %s://%s", from.Host, to.Scheme, to.Host)
	}

	// net/http sends the user-info of a redirect as basic auth.
	if to.User != nil {
		to.User = nil
		resp.Header.Set("Location", to.String())
	}

	return nil
}

func SameHostAndPort(a, b *url.URL) bool {
	return strings.EqualFold(a.Hostname(), b.Hostname()) && effectivePort(a) == effectivePort(b)
}

func isRead(method string) bool {
	return method == "" || method == http.MethodGet || method == http.MethodHead
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}

	if u.Scheme == schemeHTTPS {
		return "443"
	}

	return "80"
}
