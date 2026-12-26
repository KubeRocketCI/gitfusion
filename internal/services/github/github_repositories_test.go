package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/go-github/v72/github"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gferrors "github.com/KubeRocketCI/gitfusion/internal/errors"
	"github.com/KubeRocketCI/gitfusion/internal/models"
	"github.com/KubeRocketCI/gitfusion/internal/services/krci"
)

func writeGitHubJSON(t *testing.T, w http.ResponseWriter, status int, body any) {
	t.Helper()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	assert.NoError(t, json.NewEncoder(w).Encode(body))
}

// pagedGitHubHandler serves pages[0] for a request without a page parameter and pages[n-1] for page=n,
// linking each page to the next one.
func pagedGitHubHandler(t *testing.T, pages ...any) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if p := r.URL.Query().Get("page"); p != "" {
			_, err := fmt.Sscanf(p, "%d", &page)
			assert.NoError(t, err)
		}

		if page < len(pages) {
			w.Header().Set("Link", fmt.Sprintf(`<%s?page=%d>; rel="next"`, r.URL.Path, page+1))
		}

		writeGitHubJSON(t, w, http.StatusOK, pages[page-1])
	}
}

func gitHubErrorHandler(t *testing.T, status int) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, _ *http.Request) {
		writeGitHubJSON(t, w, status, map[string]string{"message": http.StatusText(status)})
	}
}

type gitHubErrorCase struct {
	name      string
	status    int
	wantErrIs error
	wantErr   string
}

// gitHubErrorCases covers the statuses mapped to domain sentinels and one passed through as a generic error.
// msg is the prefix every case expects.
func gitHubErrorCases(msg string) []gitHubErrorCase {
	return []gitHubErrorCase{
		{name: "not found", status: http.StatusNotFound, wantErrIs: gferrors.ErrNotFound, wantErr: msg},
		{name: "unauthorized", status: http.StatusUnauthorized, wantErrIs: gferrors.ErrUnauthorized, wantErr: msg},
		{name: "forbidden", status: http.StatusForbidden, wantErrIs: gferrors.ErrUnauthorized, wantErr: msg},
		{name: "other API error", status: http.StatusInternalServerError, wantErr: msg},
	}
}

// assertGitHubError checks the wrapped message, the upstream error text, and that only the sentinel statuses
// map to a domain error.
func assertGitHubError(t *testing.T, err error, tc gitHubErrorCase) {
	t.Helper()

	require.Error(t, err)
	assert.Contains(t, err.Error(), tc.wantErr)
	assert.Contains(t, err.Error(), fmt.Sprintf("%d %s", tc.status, http.StatusText(tc.status)))

	if tc.wantErrIs != nil {
		assert.ErrorIs(t, err, tc.wantErrIs)

		return
	}

	assert.NotErrorIs(t, err, gferrors.ErrNotFound)
	assert.NotErrorIs(t, err, gferrors.ErrUnauthorized)
}

func newGitHubTestServer(t *testing.T, mux *http.ServeMux) *GitHubProvider {
	t.Helper()

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return newTestProvider(server.URL)
}

func gitHubRepo(id int64, name, owner string) map[string]any {
	return map[string]any{
		"id":       id,
		"name":     name,
		"owner":    map[string]any{"login": owner},
		"html_url": "https://github.com/" + owner + "/" + name,
	}
}

func publicRepository(id, name string) models.Repository {
	return models.Repository{
		Id:         id,
		Name:       name,
		Owner:      ptr("acme"),
		Url:        ptr("https://github.com/acme/" + name),
		Visibility: ptr(models.RepositoryVisibilityPublic),
	}
}

func TestGitHubProviderGetRepository(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
		writeGitHubJSON(t, w, http.StatusOK, map[string]any{
			"id":             int64(42),
			"name":           "repo",
			"owner":          map[string]any{"login": "owner"},
			"html_url":       "https://github.com/owner/repo",
			"default_branch": "main",
			"description":    "a repository",
			"private":        true,
		})
	})

	provider := newGitHubTestServer(t, mux)

	got, err := provider.GetRepository(
		context.Background(),
		"owner",
		"repo",
		krci.GitServerSettings{Token: "test-token"},
	)

	require.NoError(t, err)
	assert.Equal(t, &models.Repository{
		Id:            "42",
		Name:          "repo",
		Owner:         ptr("owner"),
		Url:           ptr("https://github.com/owner/repo"),
		DefaultBranch: ptr("main"),
		Description:   ptr("a repository"),
		Visibility:    ptr(models.RepositoryVisibilityPrivate),
	}, got)
}

func TestGitHubProviderGetRepositoryWithoutOptionalFields(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo", func(w http.ResponseWriter, _ *http.Request) {
		writeGitHubJSON(t, w, http.StatusOK, map[string]any{"id": int64(7)})
	})

	provider := newGitHubTestServer(t, mux)

	got, err := provider.GetRepository(context.Background(), "owner", "repo", krci.GitServerSettings{})

	require.NoError(t, err)
	assert.Equal(t, &models.Repository{
		Id:         "7",
		Owner:      ptr(""),
		Url:        ptr(""),
		Visibility: ptr(models.RepositoryVisibilityPublic),
	}, got)
}

func TestGitHubProviderGetRepositoryErrors(t *testing.T) {
	tests := gitHubErrorCases("failed to get repository owner/repo")

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /repos/owner/repo", gitHubErrorHandler(t, tt.status))

			provider := newGitHubTestServer(t, mux)

			got, err := provider.GetRepository(context.Background(), "owner", "repo", krci.GitServerSettings{})

			assert.Nil(t, got)
			assertGitHubError(t, err, tt)
		})
	}
}

func TestGitHubProviderGetRepositoryRateLimited(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Limit", "60")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
		writeGitHubJSON(t, w, http.StatusForbidden, map[string]string{"message": "API rate limit exceeded"})
	})

	provider := newGitHubTestServer(t, mux)

	got, err := provider.GetRepository(context.Background(), "owner", "repo", krci.GitServerSettings{})

	assert.Nil(t, got)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get repository owner/repo")
	assert.NotErrorIs(t, err, gferrors.ErrUnauthorized)
	assert.NotErrorIs(t, err, gferrors.ErrNotFound)

	var rateLimitErr *github.RateLimitError

	assert.ErrorAs(t, err, &rateLimitErr)
}

func TestGitHubProviderGetRepositorySecondaryRateLimited(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo", func(w http.ResponseWriter, _ *http.Request) {
		writeGitHubJSON(t, w, http.StatusForbidden, map[string]string{
			"message": "You have exceeded a secondary rate limit",
			"documentation_url": "https://docs.github.com/rest/overview/" +
				"rate-limits-for-the-rest-api#about-secondary-rate-limits",
		})
	})

	provider := newGitHubTestServer(t, mux)

	got, err := provider.GetRepository(context.Background(), "owner", "repo", krci.GitServerSettings{})

	assert.Nil(t, got)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to get repository owner/repo")
	assert.NotErrorIs(t, err, gferrors.ErrUnauthorized)
	assert.NotErrorIs(t, err, gferrors.ErrNotFound)

	var abuseErr *github.AbuseRateLimitError

	assert.ErrorAs(t, err, &abuseErr)
}

type requestRecorder struct {
	mu   sync.Mutex
	uris []string
}

func (r *requestRecorder) wrap(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.uris = append(r.uris, req.URL.RequestURI())
		r.mu.Unlock()

		next(w, req)
	}
}

func (r *requestRecorder) requests() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return slices.Clone(r.uris)
}

func privateGitHubRepo(id int64, name, owner string) map[string]any {
	repo := gitHubRepo(id, name, owner)
	repo["private"] = true

	return repo
}

func TestGitHubProviderListInstallationRepositories(t *testing.T) {
	var recorder requestRecorder

	mux := http.NewServeMux()
	mux.HandleFunc("GET /installation/repositories", recorder.wrap(pagedGitHubHandler(t,
		installationRepositories(gitHubRepo(1, "api", "acme")),
		installationRepositories(gitHubRepo(2, "web", "acme"), privateGitHubRepo(3, "docs", "acme")),
	)))

	provider := newGitHubTestServer(t, mux)

	got, err := provider.ListInstallationRepositories(context.Background(), krci.GitServerSettings{})

	require.NoError(t, err)
	assert.Equal(t, []models.Repository{
		publicRepository("1", "api"),
		publicRepository("2", "web"),
		{
			Id:         "3",
			Name:       "docs",
			Owner:      ptr("acme"),
			Url:        ptr("https://github.com/acme/docs"),
			Visibility: ptr(models.RepositoryVisibilityPrivate),
		},
	}, got)
	assert.Equal(t, []string{
		"/installation/repositories?per_page=100",
		"/installation/repositories?page=2&per_page=100",
	}, recorder.requests())
}

func TestGitHubProviderListInstallationRepositoriesErrors(t *testing.T) {
	for _, tt := range gitHubErrorCases("failed to list installation repositories") {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /installation/repositories", gitHubErrorHandler(t, tt.status))

			provider := newGitHubTestServer(t, mux)

			got, err := provider.ListInstallationRepositories(context.Background(), krci.GitServerSettings{})

			assert.Nil(t, got)
			assertGitHubError(t, err, tt)
		})
	}
}

func TestGitHubProviderCallsGitServerAPIURL(t *testing.T) {
	var recorder requestRecorder

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v3/installation/repositories", recorder.wrap(
		func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
			writeGitHubJSON(t, w, http.StatusOK, installationRepositories(gitHubRepo(1, "api", "acme")))
		},
	))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	got, err := NewGitHubProvider().ListInstallationRepositories(
		context.Background(),
		krci.GitServerSettings{Url: server.URL + "/api/v3", Token: "test-token"},
	)

	require.NoError(t, err)
	assert.Equal(t, []models.Repository{publicRepository("1", "api")}, got)
	assert.Equal(t, []string{"/api/v3/installation/repositories?per_page=100"}, recorder.requests())
}

func TestGitHubProviderRefusesRedirectToAnotherHost(t *testing.T) {
	var authorization []string

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization = append(authorization, r.Header.Get("Authorization"))

		writeGitHubJSON(t, w, http.StatusOK, installationRepositories())
	}))
	t.Cleanup(other.Close)

	gitServer := httptest.NewServer(http.RedirectHandler(other.URL+"/login", http.StatusFound))
	t.Cleanup(gitServer.Close)

	got, err := NewGitHubProvider().ListInstallationRepositories(
		context.Background(),
		krci.GitServerSettings{Url: gitServer.URL + "/api/v3", Token: "test-token"},
	)

	assert.Nil(t, got)
	assert.ErrorContains(t, err, "redirect to another host")
	assert.Empty(t, authorization, "requests that reached the other host")
}

func TestGitHubProviderFollowsRedirectOnTheSameHost(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("GET /repos/acme/old", http.RedirectHandler("/repositories/1", http.StatusMovedPermanently))
	mux.HandleFunc("GET /repositories/1", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
		writeGitHubJSON(t, w, http.StatusOK, gitHubRepo(1, "new", "acme"))
	})
	mux.Handle("GET /repos/acme/loop", http.RedirectHandler("/repos/acme/loop", http.StatusFound))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	provider := NewGitHubProvider()
	settings := krci.GitServerSettings{Url: server.URL, Token: "test-token"}

	got, err := provider.GetRepository(context.Background(), "acme", "old", settings)

	require.NoError(t, err)
	assert.Equal(t, "new", got.Name)

	_, err = provider.GetRepository(context.Background(), "acme", "loop", settings)

	assert.ErrorContains(t, err, "stopped after 10 redirects")
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The transport is a fake: local test servers cannot have these host names, or share a host and port across
// http and https.
func TestGitHubProviderRedirectSchemeAndPort(t *testing.T) {
	tests := []struct {
		name     string
		apiURL   string
		location string
		followed bool
		refusal  string
	}{
		{
			name:   "https to http",
			apiURL: "https://ghe.example.com", location: "http://ghe.example.com/x",
			refusal: "redirect from https to http",
		},
		{
			name:   "https to http on the same port",
			apiURL: "https://ghe.example.com:8443", location: "http://ghe.example.com:8443/x",
			refusal: "redirect from https to http",
		},
		{
			name:   "another host",
			apiURL: "https://ghe.example.com", location: "https://usr:s3cret@login.example.com/x?sig=s3cret",
			refusal: "redirect to another host or port: https://login.example.com",
		},
		{
			name:   "upper-case host",
			apiURL: "https://ghe.example.com", location: "https://GHE.example.com/x", followed: true,
		},
		{
			name:   "https default port added",
			apiURL: "https://ghe.example.com", location: "https://ghe.example.com:443/x", followed: true,
		},
		{
			name:   "https default port dropped",
			apiURL: "https://ghe.example.com:443", location: "https://ghe.example.com/x", followed: true,
		},
		{
			name:   "http default port added",
			apiURL: "http://ghe.example.com", location: "http://ghe.example.com:80/x", followed: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var requested []string

			original := http.DefaultTransport

			t.Cleanup(func() { http.DefaultTransport = original })

			http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				requested = append(requested, r.URL.String())

				w := httptest.NewRecorder()
				if len(requested) == 1 {
					http.Redirect(w, r, tt.location, http.StatusFound)
				} else {
					writeGitHubJSON(t, w, http.StatusOK, gitHubRepo(1, "api", "acme"))
				}

				return w.Result(), nil
			})

			_, err := NewGitHubProvider().GetRepository(
				context.Background(), "acme", "api", krci.GitServerSettings{Url: tt.apiURL, Token: "test-token"},
			)

			if tt.followed {
				require.NoError(t, err)
				assert.Len(t, requested, 2)

				return
			}

			require.ErrorContains(t, err, tt.refusal)
			assert.NotContains(t, err.Error(), "s3cret")
			assert.NotContains(t, err.Error(), "test-token")
			assert.Len(t, requested, 1, "the refused location gets no request")
		})
	}
}

func TestGitHubProviderInvalidAPIURL(t *testing.T) {
	ctx := context.Background()
	provider := NewGitHubProvider()
	settings := krci.GitServerSettings{Url: "://invalid"}

	calls := map[string]func() error{
		"get repository": func() error {
			_, err := provider.GetRepository(ctx, "acme", "api", settings)

			return err
		},
		"list repositories": func() error {
			_, err := provider.ListInstallationRepositories(ctx, settings)

			return err
		},
		"list organizations": func() error {
			_, err := provider.ListUserOrganizations(ctx, settings)

			return err
		},
		"list branches": func() error {
			_, err := provider.ListBranches(ctx, "acme", "api", settings, models.ListOptions{})

			return err
		},
		"list pull requests": func() error {
			_, err := provider.ListPullRequests(ctx, "acme", "api", settings, models.PullRequestListOptions{})

			return err
		},
		"list pipelines": func() error {
			_, err := provider.ListPipelines(ctx, "acme/api", settings, models.PipelineListOptions{})

			return err
		},
	}

	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			assert.ErrorContains(t, call(), "invalid GitHub API URL")
		})
	}
}

func TestGitHubProviderListBranches(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/owner/repo/branches", pagedGitHubHandler(t,
		[]any{map[string]any{"name": "main"}, map[string]any{"name": "develop"}},
		[]any{map[string]any{"name": "feature"}},
	))

	provider := newGitHubTestServer(t, mux)

	got, err := provider.ListBranches(
		context.Background(), "owner", "repo", krci.GitServerSettings{}, models.ListOptions{},
	)

	require.NoError(t, err)
	assert.Equal(t, []models.Branch{{Name: "main"}, {Name: "develop"}, {Name: "feature"}}, got)
}

func TestGitHubProviderListBranchesErrors(t *testing.T) {
	tests := gitHubErrorCases("failed to list branches")

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /repos/owner/repo/branches", gitHubErrorHandler(t, tt.status))

			provider := newGitHubTestServer(t, mux)

			got, err := provider.ListBranches(
				context.Background(), "owner", "repo", krci.GitServerSettings{}, models.ListOptions{},
			)

			assert.Nil(t, got)
			assertGitHubError(t, err, tt)
		})
	}
}

func installationRepositories(repos ...any) map[string]any {
	return map[string]any{"total_count": len(repos), "repositories": append([]any{}, repos...)}
}

func TestGitHubProviderListUserOrganizations(t *testing.T) {
	repo := gitHubRepo(1, "api", "acme")
	repo["owner"] = map[string]any{
		"id": int64(9), "login": "acme", "avatar_url": "https://avatars.example.com/acme",
	}

	var recorder requestRecorder

	mux := http.NewServeMux()
	mux.HandleFunc("GET /installation/repositories", recorder.wrap(pagedGitHubHandler(t,
		installationRepositories(repo),
		installationRepositories(gitHubRepo(2, "web", "acme")),
	)))

	provider := newGitHubTestServer(t, mux)

	got, err := provider.ListUserOrganizations(context.Background(), krci.GitServerSettings{})

	require.NoError(t, err)
	assert.Equal(t, []models.Organization{
		{Id: "9", Name: "acme", AvatarUrl: ptr("https://avatars.example.com/acme")},
	}, got)
	assert.Equal(t, []string{"/installation/repositories?per_page=1"}, recorder.requests())
}

func TestGitHubProviderListUserOrganizationsWithoutRepositories(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /installation/repositories", pagedGitHubHandler(t, installationRepositories()))

	provider := newGitHubTestServer(t, mux)

	got, err := provider.ListUserOrganizations(context.Background(), krci.GitServerSettings{})

	require.NoError(t, err)
	assert.Equal(t, []models.Organization{}, got)
}

func TestGitHubProviderListUserOrganizationsErrors(t *testing.T) {
	for _, tt := range gitHubErrorCases("failed to list installation repositories") {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /installation/repositories", gitHubErrorHandler(t, tt.status))

			provider := newGitHubTestServer(t, mux)

			got, err := provider.ListUserOrganizations(context.Background(), krci.GitServerSettings{})

			assert.Nil(t, got)
			assertGitHubError(t, err, tt)
		})
	}
}
