package redirect

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const gitServerURL = "https://git.example.com/api"

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func replaceDefaultTransport(t *testing.T, transport http.RoundTripper) {
	t.Helper()

	original := http.DefaultTransport

	t.Cleanup(func() { http.DefaultTransport = original })

	http.DefaultTransport = transport
}

// answerWithRedirect makes the Git server answer /api with status and location, and each other path with 200.
// It returns the addresses of the requests, without the first one.
func answerWithRedirect(t *testing.T, status int, location string) *[]string {
	t.Helper()

	var followed []string

	replaceDefaultTransport(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()

		if r.URL.Path == "/api" {
			if location != "" {
				w.Header().Set("Location", location)
			}

			w.WriteHeader(status)
		} else {
			followed = append(followed, r.Method+" "+r.URL.String())
		}

		return w.Result(), nil
	}))

	return &followed
}

func send(t *testing.T, method, url string) (int, error) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, url, nil)
	require.NoError(t, err)

	resp, err := NewClient().Do(req)
	if err != nil {
		return 0, err
	}

	require.NoError(t, resp.Body.Close())

	return resp.StatusCode, nil
}

func TestClientFollowsRedirect(t *testing.T) {
	tests := []struct {
		name     string
		method   string
		status   int
		url      string
		location string
		want     string
	}{
		{
			name: "relative address", method: http.MethodGet, status: http.StatusMovedPermanently,
			url: gitServerURL, location: "/moved", want: "GET https://git.example.com/moved",
		},
		{
			name: "user-info is removed", method: http.MethodGet, status: http.StatusPermanentRedirect,
			url: gitServerURL, location: "https://usr:s3cret@GIT.example.com:443/moved",
			want: "GET https://GIT.example.com:443/moved",
		},
		{
			name: "HEAD", method: http.MethodHead, status: http.StatusFound,
			url: gitServerURL, location: "/moved", want: "HEAD https://git.example.com/moved",
		},
		{
			name: "write that keeps its method", method: http.MethodPost, status: http.StatusPermanentRedirect,
			url: gitServerURL, location: "/moved", want: "POST https://git.example.com/moved",
		},
		{
			name: "http Git server", method: http.MethodGet, status: http.StatusFound,
			url: "http://git.example.com/api", location: "http://git.example.com:80/moved",
			want: "GET http://git.example.com:80/moved",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			followed := answerWithRedirect(t, tt.status, tt.location)

			status, err := send(t, tt.method, tt.url)

			require.NoError(t, err)
			assert.Equal(t, http.StatusOK, status)
			assert.Equal(t, []string{tt.want}, *followed)
		})
	}
}

func TestClientRefusesRedirect(t *testing.T) {
	const refused = `Get "https://git.example.com/api": git.example.com answered with a redirect `

	tests := []struct {
		name     string
		location string
		want     string
	}{
		{
			name: "http on the default port", location: "http://usr:s3cret@git.example.com/moved?sig=s3cret",
			want: refused + "from https to http",
		},
		{
			name: "http on the same port", location: "http://git.example.com:443/moved",
			want: refused + "from https to http",
		},
		{
			name: "another host", location: "https://usr:s3cret@other.example.com/moved?sig=s3cret",
			want: refused + "to another host or port: https://other.example.com",
		},
		{
			name: "another port", location: "https://git.example.com:8443/moved",
			want: refused + "to another host or port: https://git.example.com:8443",
		},
		{
			name: "invalid address", location: "https://usr:s3cret@git.example.com:port/moved",
			want: refused + "to an invalid address",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			followed := answerWithRedirect(t, http.StatusFound, tt.location)

			_, err := send(t, http.MethodGet, gitServerURL)

			assert.EqualError(t, err, tt.want)
			assert.Empty(t, *followed)
		})
	}
}

func TestClientRefusesRedirectThatChangesAWriteToAGet(t *testing.T) {
	tests := []struct {
		method   string
		status   int
		location string
	}{
		{method: http.MethodPost, status: http.StatusMovedPermanently, location: "/moved"},
		{method: http.MethodPut, status: http.StatusFound, location: "/moved"},
		{method: http.MethodDelete, status: http.StatusSeeOther, location: "/moved"},
		{method: http.MethodPost, status: http.StatusFound},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+http.StatusText(tt.status)+" "+tt.location, func(t *testing.T) {
			followed := answerWithRedirect(t, tt.status, tt.location)

			_, err := send(t, tt.method, gitServerURL)

			assert.ErrorContains(t, err, "git.example.com answered with a redirect of a "+tt.method+" that changes it to a GET")
			assert.Empty(t, *followed)
		})
	}
}

func TestClientReturnsRedirectWithoutAddress(t *testing.T) {
	answerWithRedirect(t, http.StatusFound, "")

	status, err := send(t, http.MethodGet, gitServerURL)

	require.NoError(t, err)
	assert.Equal(t, http.StatusFound, status)
}

func TestClientReturnsTransportError(t *testing.T) {
	errDial := errors.New("connection refused")

	replaceDefaultTransport(t, roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errDial }))

	_, err := send(t, http.MethodGet, gitServerURL)

	assert.ErrorIs(t, err, errDial)
}
