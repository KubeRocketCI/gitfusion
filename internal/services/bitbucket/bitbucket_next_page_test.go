package bitbucket

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/KubeRocketCI/gitfusion/internal/models"
)

const nextPagePath = "/2.0/next"

func nextPageHandler(t *testing.T, next func() string) (handler http.HandlerFunc, nextPageRequests *int) {
	t.Helper()

	nextPageRequests = new(int)

	return func(w http.ResponseWriter, r *http.Request) {
		assertBitbucketTestAuth(t, r)

		if r.URL.Path == nextPagePath {
			*nextPageRequests++

			writeBitbucketJSON(t, w, http.StatusOK, map[string]any{"values": []any{bitbucketRepoJSON("second", "team")}})

			return
		}

		writeBitbucketJSON(t, w, http.StatusOK, map[string]any{
			"values": []any{bitbucketRepoJSON("first", "team")},
			"next":   next(),
		})
	}, nextPageRequests
}

func TestBitbucketServiceListRepositoriesKeepsTokenFromAnotherServer(t *testing.T) {
	handler, requests := nextPageHandler(t, func() string { return "" })
	other := httptest.NewServer(handler)
	t.Cleanup(other.Close)

	apiHandler, _ := nextPageHandler(t, func() string { return other.URL + nextPagePath + "?sig=s3cret" })
	api := httptest.NewServer(apiHandler)
	t.Cleanup(api.Close)

	t.Setenv("BITBUCKET_API_BASE_URL", api.URL+"/2.0")

	got, err := NewBitbucketProvider().ListRepositories(
		t.Context(), "team", bitbucketTestSettings(), models.ListOptions{},
	)

	assert.Zero(t, *requests, "requests that reached the other server")
	assert.Nil(t, got)
	assert.EqualError(t, err, "failed to list repositories for account team: "+
		"refused a request to "+other.URL+": the Bitbucket API is at "+api.URL)
}

func TestBitbucketServiceListRepositoriesReadsNextPageOfConfiguredAPI(t *testing.T) {
	var api *httptest.Server

	handler, requests := nextPageHandler(t, func() string { return api.URL + nextPagePath })
	api = httptest.NewServer(handler)
	t.Cleanup(api.Close)

	t.Setenv("BITBUCKET_API_BASE_URL", api.URL+"/2.0")

	got, err := NewBitbucketProvider().ListRepositories(
		t.Context(), "team", bitbucketTestSettings(), models.ListOptions{},
	)

	require.NoError(t, err)
	assert.Equal(t, 1, *requests)
	assert.Equal(t, []models.Repository{wantRepository("first", "team"), wantRepository("second", "team")}, got)
}

func TestBitbucketServiceListRepositoriesNextPageAddress(t *testing.T) {
	tests := []struct {
		name    string
		next    string
		refused string
	}{
		{name: "same host", next: "https://api.bitbucket.org" + nextPagePath},
		{name: "default port and upper case", next: "HTTPS://API.bitbucket.org:443" + nextPagePath},
		{
			name: "another host", next: "https://usr:s3cret@other.example.com" + nextPagePath + "?sig=s3cret",
			refused: "https://other.example.com",
		},
		{
			name: "another port", next: "https://usr:s3cret@api.bitbucket.org:8443" + nextPagePath + "?sig=s3cret",
			refused: "https://api.bitbucket.org:8443",
		},
		{
			name: "http", next: "http://usr:s3cret@api.bitbucket.org" + nextPagePath + "?sig=s3cret",
			refused: "http://api.bitbucket.org",
		},
		{
			name: "http on the https port", next: "http://usr:s3cret@api.bitbucket.org:443" + nextPagePath + "?sig=s3cret",
			refused: "http://api.bitbucket.org:443",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler, requests := nextPageHandler(t, func() string { return tt.next })
			serveDefaultTransport(t, handler)

			got, err := NewBitbucketProvider().ListRepositories(
				t.Context(), "team", bitbucketTestSettings(), models.ListOptions{},
			)

			if tt.refused == "" {
				require.NoError(t, err)
				assert.Equal(t, 1, *requests)
				assert.Len(t, got, 2)

				return
			}

			assert.Zero(t, *requests, "requests that reached the next page")
			assert.Nil(t, got)
			assert.EqualError(t, err, "failed to list repositories for account team: "+
				"refused a request to "+tt.refused+": the Bitbucket API is at https://api.bitbucket.org")
		})
	}
}

func TestBitbucketServiceListRepositoriesInvalidNextPageAddress(t *testing.T) {
	tests := []struct {
		name  string
		next  string
		cause string
	}{
		{
			name:  "port",
			next:  "https://usr:s3cret@other.example.com:port" + nextPagePath + "?sig=s3cret",
			cause: "invalid port after host",
		},
		{
			name:  "credential in place of the port",
			next:  "https://usr:s3cret" + nextPagePath,
			cause: "invalid port after host",
		},
		{
			name:  "quote in the credential",
			next:  `https://usr:s3"cret\` + nextPagePath,
			cause: "invalid port after host",
		},
		{
			name:  "character in the host",
			next:  "https://other example.com" + nextPagePath + "?sig=s3cret",
			cause: "invalid character in host name",
		},
		{
			name:  "escape in the path",
			next:  "https://api.bitbucket.org/2.0/s3cret%zz?sig=s3cret",
			cause: "invalid URL escape",
		},
		{
			name:  "escape in the password",
			next:  "https://usr:s3cret%zz@api.bitbucket.org" + nextPagePath,
			cause: "invalid URL escape",
		},
		{
			name:  "IP address",
			next:  "https://[s3cret]" + nextPagePath,
			cause: "invalid host: ParseAddr(): unable to parse IP",
		},
		{
			name:  "scheme",
			next:  "://s3cret",
			cause: "missing protocol scheme",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler, requests := nextPageHandler(t, func() string { return tt.next })
			serveDefaultTransport(t, handler)

			got, err := NewBitbucketProvider().ListRepositories(
				t.Context(), "team", bitbucketTestSettings(), models.ListOptions{},
			)

			assert.Zero(t, *requests, "requests that reached the next page")
			assert.Nil(t, got)
			assert.EqualError(t, err, "failed to list repositories for account team: invalid request address: "+tt.cause)
		})
	}
}

func TestBitbucketServiceClientCallsHideRefusedRedirectAddress(t *testing.T) {
	for _, c := range bitbucketClientCalls() {
		t.Run(c.name, func(t *testing.T) {
			var (
				api   *httptest.Server
				moved string
			)

			api = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", moved+"/moved?sig=s3cret")
				w.WriteHeader(http.StatusFound)
			}))
			t.Cleanup(api.Close)

			moved = "https://" + api.Listener.Addr().String()

			t.Setenv("BITBUCKET_API_BASE_URL", api.URL+"/2.0")

			got, err := c.call(NewBitbucketProvider(), bitbucketTestSettings())

			assert.Nil(t, got)
			assert.EqualError(t, err, c.genericMsg+": refused a request to "+moved+": the Bitbucket API is at "+api.URL)
		})
	}
}

type closeRecorder struct {
	io.Reader

	closed bool
}

func (c *closeRecorder) Close() error {
	c.closed = true

	return nil
}

func TestAPIHostTransportClosesBodyOfRefusedRequest(t *testing.T) {
	api, err := url.Parse("https://api.bitbucket.org/2.0")
	require.NoError(t, err)

	body := &closeRecorder{Reader: strings.NewReader("body")}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://other.example.com", body)
	require.NoError(t, err)

	resp, err := apiHostTransport{api: api, next: http.DefaultTransport}.RoundTrip(req)
	if resp != nil {
		_ = resp.Body.Close()
	}

	require.ErrorContains(t, err, "refused a request to https://other.example.com")
	assert.True(t, body.closed)
}

func TestBitbucketServiceListBranchesDoesNotUseNextPageAddress(t *testing.T) {
	var foreign int

	serveDefaultTransport(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != "api.bitbucket.org" {
			foreign++
		}

		page := map[string]any{
			"page":   1,
			"values": []any{map[string]any{"name": "main"}},
			"next":   "https://other.example.com/",
		}
		if r.URL.Query().Get("page") == "2" {
			page = map[string]any{"page": 2, "values": []any{map[string]any{"name": "develop"}}}
		}

		writeBitbucketJSON(t, w, http.StatusOK, page)
	})

	got, err := NewBitbucketProvider().ListBranches(
		t.Context(), "owner", "repo", bitbucketTestSettings(), models.ListOptions{},
	)

	require.NoError(t, err)
	assert.Zero(t, foreign, "requests that reached another host")
	assert.Equal(t, []models.Branch{{Name: "main"}, {Name: "develop"}}, got)
}
