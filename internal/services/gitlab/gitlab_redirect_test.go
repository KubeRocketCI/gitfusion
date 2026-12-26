package gitlab

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/KubeRocketCI/gitfusion/internal/models"
	"github.com/KubeRocketCI/gitfusion/internal/services/krci"
)

func redirectedGitlabCalls() []gitlabCall {
	p := NewGitlabProvider()

	return append(gitlabCalls(),
		gitlabCall{
			name: "ListPipelines",
			call: func(ctx context.Context, settings krci.GitServerSettings) (any, error) {
				return p.ListPipelines(ctx, "acme/api", settings, models.PipelineListOptions{Page: 1, PerPage: 10})
			},
		},
		gitlabCall{
			name: "ListPullRequests",
			call: func(ctx context.Context, settings krci.GitServerSettings) (any, error) {
				return p.ListPullRequests(
					ctx, "acme", "api", settings, models.PullRequestListOptions{State: "open", Page: 1, PerPage: 10},
				)
			},
		},
		gitlabCall{
			name: "GetJobTrace",
			call: func(ctx context.Context, settings krci.GitServerSettings) (any, error) {
				trace, _, err := p.GetJobTrace(ctx, "acme/api", 42, settings)
				if err != nil {
					return nil, err
				}

				return trace, nil
			},
		},
	)
}

func TestGitLabProviderCallsRefuseRedirectToAnotherServer(t *testing.T) {
	for _, c := range redirectedGitlabCalls() {
		for _, host := range []string{"localhost", "127.0.0.1"} {
			t.Run(c.name+"/"+host, func(t *testing.T) {
				var tokens []string

				other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					tokens = append(tokens, r.Header.Get("PRIVATE-TOKEN"))

					w.WriteHeader(http.StatusOK)
				}))
				t.Cleanup(other.Close)

				target := strings.Replace(other.URL, "127.0.0.1", host, 1)
				gitServer := httptest.NewServer(http.RedirectHandler(target+"/moved", http.StatusTemporaryRedirect))
				t.Cleanup(gitServer.Close)

				got, err := c.call(gitlabTestContext(t), krci.GitServerSettings{Token: testGitlabToken, Url: gitServer.URL})

				assert.Nil(t, got)
				assert.ErrorContains(t, err, "redirect to another host or port: "+target)
				assert.Empty(t, tokens, "tokens that reached the other server")
			})
		}
	}
}

// net/http changes the POST to a GET. The answer 200 to that GET decodes as a pipeline with ID 0.
func TestGitLabProviderTriggerPipelineRefusesRedirectThatDropsTheWrite(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var moved []string

			mux := http.NewServeMux()
			mux.Handle("POST /api/v4/projects/acme%2Fapi/pipeline", http.RedirectHandler("/moved", status))
			mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
				moved = append(moved, r.Method)

				writeGitlabJSON(t, w, http.StatusOK, map[string]any{})
			})

			got, err := NewGitlabProvider().TriggerPipeline(
				gitlabTestContext(t), "acme/api", "main", nil, newGitlabTestSettings(t, mux),
			)

			assert.Nil(t, got)
			assert.ErrorContains(t, err, "redirect of a POST")
			assert.Empty(t, moved, "requests that reached the new address")
		})
	}
}

func TestGitLabProviderTriggerPipelineFollowsRedirectThatKeepsTheWrite(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("POST /api/v4/projects/acme%2Fapi/pipeline", http.RedirectHandler("/moved", http.StatusTemporaryRedirect))
	mux.HandleFunc("POST /moved", func(w http.ResponseWriter, r *http.Request) {
		assertGitlabTestAuth(t, r)
		writeGitlabJSON(t, w, http.StatusCreated, map[string]any{"id": 42})
	})

	got, err := NewGitlabProvider().TriggerPipeline(
		gitlabTestContext(t), "acme/api", "main", nil, newGitlabTestSettings(t, mux),
	)

	require.NoError(t, err)
	assert.Equal(t, 42, got.Id)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// serveDefaultTransport answers the requests of http.DefaultTransport with handler. Local test servers cannot have
// the host names of these tests, or share a host and port across http and https.
func serveDefaultTransport(t *testing.T, handler http.HandlerFunc) {
	t.Helper()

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

func TestGitLabProviderCallsRefuseUnsafeRedirectFromHTTPS(t *testing.T) {
	tests := []struct {
		name     string
		location string
		refusal  string
	}{
		{
			name: "http on the same host", location: "http://usr:s3cret@gitlab.example.com/moved?sig=s3cret",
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
			name: "another port", location: "https://usr:s3cret@gitlab.example.com:8443/moved?sig=s3cret",
			refusal: "redirect to another host or port: https://gitlab.example.com:8443",
		},
	}

	for _, c := range redirectedGitlabCalls() {
		for _, tt := range tests {
			t.Run(c.name+"/"+tt.name, func(t *testing.T) {
				var tokens []string

				serveDefaultTransport(t, func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/moved" {
						w.Header().Set("Location", tt.location)
						w.WriteHeader(http.StatusTemporaryRedirect)

						return
					}

					tokens = append(tokens, r.Header.Get("PRIVATE-TOKEN"))
				})

				got, err := c.call(
					gitlabTestContext(t), krci.GitServerSettings{Token: testGitlabToken, Url: "https://gitlab.example.com"},
				)

				assert.Nil(t, got)
				require.ErrorContains(t, err, tt.refusal)
				assert.NotContains(t, err.Error(), "s3cret")
				assert.NotContains(t, err.Error(), testGitlabToken)
				assert.Empty(t, tokens, "tokens that reached the new address")
			})
		}
	}
}

func TestGitLabProviderReadsFollowRedirectOnTheSameHostAndPort(t *testing.T) {
	serveDefaultTransport(t, func(w http.ResponseWriter, r *http.Request) {
		assertGitlabTestAuth(t, r)

		switch r.URL.Path {
		case "/api/v4/projects/acme/api":
			http.Redirect(w, r, "https://gitlab.example.com:443/project", http.StatusMovedPermanently)
		case "/api/v4/projects/acme/api/jobs/42/trace":
			http.Redirect(w, r, "https://gitlab.example.com:443/trace", http.StatusMovedPermanently)
		case "/project":
			writeGitlabJSON(t, w, http.StatusOK, map[string]any{"path": "api", "namespace": map[string]any{}})
		case "/trace":
			_, err := w.Write([]byte("build log"))
			assert.NoError(t, err)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	provider := NewGitlabProvider()
	settings := krci.GitServerSettings{Token: testGitlabToken, Url: "https://gitlab.example.com"}

	repository, err := provider.GetRepository(gitlabTestContext(t), "acme", "api", settings)

	require.NoError(t, err)
	assert.Equal(t, "api", repository.Name)

	trace, _, err := provider.GetJobTrace(gitlabTestContext(t), "acme/api", 42, settings)

	require.NoError(t, err)
	assert.Equal(t, "build log", trace)
}
