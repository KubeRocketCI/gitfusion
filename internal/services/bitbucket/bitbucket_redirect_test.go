package bitbucket

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/KubeRocketCI/gitfusion/internal/models"
	"github.com/KubeRocketCI/gitfusion/internal/services/krci"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// serveDefaultTransport answers the requests of http.DefaultTransport with handler, so the production provider can
// call https://api.bitbucket.org.
func serveDefaultTransport(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	t.Setenv("BITBUCKET_API_BASE_URL", "")

	original := http.DefaultTransport

	t.Cleanup(func() { http.DefaultTransport = original })

	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler(w, r)

		resp := w.Result()
		resp.Request = r

		return resp, nil
	})
}

func redirectedBitbucketCalls(t *testing.T) []bitbucketClientCall {
	t.Helper()

	return append(bitbucketClientCalls(),
		bitbucketClientCall{
			name: "ListUserOrganizations",
			call: func(svc *BitbucketService, settings krci.GitServerSettings) (any, error) {
				return svc.ListUserOrganizations(t.Context(), settings)
			},
		},
		bitbucketClientCall{
			name: "ListPullRequests",
			call: func(svc *BitbucketService, settings krci.GitServerSettings) (any, error) {
				return svc.ListPullRequests(
					t.Context(), "owner", "repo", settings, models.PullRequestListOptions{State: "open", Page: 1, PerPage: 10},
				)
			},
		},
		bitbucketClientCall{
			name: "ListPipelines",
			call: func(svc *BitbucketService, settings krci.GitServerSettings) (any, error) {
				return svc.ListPipelines(
					t.Context(), "owner/repo", settings, models.PipelineListOptions{Page: 1, PerPage: 10},
				)
			},
		},
	)
}

func TestBitbucketServiceCallsRedirect(t *testing.T) {
	tests := []struct {
		name     string
		location string
		refusal  string
	}{
		{name: "same host and port", location: "https://api.bitbucket.org:443/moved"},
		{
			name: "http on the same host", location: "http://usr:s3cret@api.bitbucket.org/moved?sig=s3cret",
			refusal: "redirect from https to http",
		},
		{
			name: "http on another host", location: "http://usr:s3cret@other.example.com/moved?sig=s3cret",
			refusal: "redirect from https to http",
		},
		{
			name: "https on another host", location: "https://usr:s3cret@other.example.com/moved?sig=s3cret",
			refusal: "redirect to another host or port: https://other.example.com",
		},
		{
			name: "another port", location: "https://usr:s3cret@api.bitbucket.org:8443/moved?sig=s3cret",
			refusal: "redirect to another host or port: https://api.bitbucket.org:8443",
		},
	}

	for _, c := range redirectedBitbucketCalls(t) {
		for _, tt := range tests {
			t.Run(c.name+"/"+tt.name, func(t *testing.T) {
				var moved int

				serveDefaultTransport(t, func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/moved" {
						w.Header().Set("Location", tt.location)
						w.WriteHeader(http.StatusFound)

						return
					}

					moved++

					assertBitbucketTestAuth(t, r)
					writeBitbucketJSON(t, w, http.StatusOK, map[string]any{"values": []any{}})
				})

				_, err := c.call(NewBitbucketProvider(), bitbucketTestSettings())

				if tt.refusal == "" {
					require.NoError(t, err)
					assert.Equal(t, 1, moved, "requests that reached the new address")

					return
				}

				assert.Zero(t, moved, "requests that reached the new address")
				require.ErrorContains(t, err, tt.refusal)
				assert.NotContains(t, err.Error(), "s3cret")
				assert.NotContains(t, err.Error(), testBitbucketPass)
				assert.NotContains(t, err.Error(), testBitbucketToken())
			})
		}
	}
}
