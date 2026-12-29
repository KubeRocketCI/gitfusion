package github

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gferrors "github.com/KubeRocketCI/gitfusion/internal/errors"
	"github.com/KubeRocketCI/gitfusion/internal/models"
	"github.com/KubeRocketCI/gitfusion/internal/services/krci"
)

const pathNamesTestToken = "test-token"

type gitHubNamedCall struct {
	name       string
	path       string
	answer     string
	ownerParam string
	repoParam  string
	call       func(settings krci.GitServerSettings, owner, repo string) (any, error)
}

func gitHubNamedCalls(t *testing.T) []gitHubNamedCall {
	t.Helper()

	provider := NewGitHubProvider()

	listPullRequests := func(state string) func(krci.GitServerSettings, string, string) (any, error) {
		return func(settings krci.GitServerSettings, owner, repo string) (any, error) {
			return provider.ListPullRequests(
				t.Context(), owner, repo, settings, models.PullRequestListOptions{State: state, Page: 1, PerPage: 10},
			)
		}
	}

	return []gitHubNamedCall{
		{
			name: "GetRepository", path: "/api/v3/repos/My-org_1/my.repo-2_x", answer: `{}`,
			ownerParam: "owner", repoParam: "repoName",
			call: func(settings krci.GitServerSettings, owner, repo string) (any, error) {
				return provider.GetRepository(t.Context(), owner, repo, settings)
			},
		},
		{
			name: "ListBranches", path: "/api/v3/repos/My-org_1/my.repo-2_x/branches", answer: `[]`,
			ownerParam: "owner", repoParam: "repoName",
			call: func(settings krci.GitServerSettings, owner, repo string) (any, error) {
				return provider.ListBranches(t.Context(), owner, repo, settings, models.ListOptions{})
			},
		},
		{
			name: "ListPullRequests open", path: "/api/v3/repos/My-org_1/my.repo-2_x/pulls", answer: `[]`,
			ownerParam: "owner", repoParam: "repoName",
			call: listPullRequests("open"),
		},
		{
			name: "ListPullRequests merged", path: "/api/v3/repos/My-org_1/my.repo-2_x/pulls", answer: `[]`,
			ownerParam: "owner", repoParam: "repoName",
			call: listPullRequests("merged"),
		},
		{
			name: "ListPipelines", path: "/api/v3/repos/My-org_1/my.repo-2_x/actions/runs", answer: `{}`,
			ownerParam: "project", repoParam: "project",
			call: func(settings krci.GitServerSettings, owner, repo string) (any, error) {
				return provider.ListPipelines(
					t.Context(), owner+"/"+repo, settings, models.PipelineListOptions{Page: 1, PerPage: 10},
				)
			},
		},
	}
}

func callGitHubNamed(t *testing.T, c gitHubNamedCall, owner, repo string) (got any, requested []string, err error) {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.RequestURI)

		w.Header().Set("Content-Type", "application/json")

		_, writeErr := w.Write([]byte(c.answer))
		assert.NoError(t, writeErr)
	}))
	t.Cleanup(server.Close)

	got, err = c.call(krci.GitServerSettings{Url: server.URL + "/api/v3", Token: pathNamesTestToken}, owner, repo)

	return got, requested, err
}

func TestGitHubProviderCallsRefuseUnsafeNames(t *testing.T) {
	tests := []struct {
		name      string
		owner     string
		repo      string
		wantOwner bool
	}{
		{name: "owner with a path and a query", owner: "../../user/repos?x=", repo: "repo", wantOwner: true},
		{name: "both names", owner: "..", repo: "installation/repositories", wantOwner: true},
		{name: "owner slash", owner: "se/cret", repo: "repo", wantOwner: true},
		{name: "owner backslash", owner: `se\cret`, repo: "repo", wantOwner: true},
		{name: "owner question mark", owner: "se?cret", repo: "repo", wantOwner: true},
		{name: "owner hash", owner: "se#cret", repo: "repo", wantOwner: true},
		{name: "owner percent", owner: "se%2Fcret", repo: "repo", wantOwner: true},
		{name: "owner line feed", owner: "se\ncret", repo: "repo", wantOwner: true},
		{name: "owner current directory", owner: ".", repo: "repo", wantOwner: true},
		{name: "owner parent directory", owner: "..", repo: "repo", wantOwner: true},
		{name: "repository slash", owner: "acme", repo: "se/cret"},
		{name: "repository backslash", owner: "acme", repo: `se\cret`},
		{name: "repository question mark", owner: "acme", repo: "se?cret"},
		{name: "repository hash", owner: "acme", repo: "se#cret"},
		{name: "repository percent", owner: "acme", repo: "se%2Fcret"},
		{name: "repository line feed", owner: "acme", repo: "se\ncret"},
		{name: "repository current directory", owner: "acme", repo: "."},
		{name: "repository parent directory", owner: "acme", repo: ".."},
	}

	for _, c := range gitHubNamedCalls(t) {
		for _, tt := range tests {
			t.Run(c.name+"/"+tt.name, func(t *testing.T) {
				wantParam := c.repoParam
				if tt.wantOwner {
					wantParam = c.ownerParam
				}

				got, requested, err := callGitHubNamed(t, c, tt.owner, tt.repo)

				assert.Empty(t, requested, "requests that left the service")
				assert.Nil(t, got)

				var invalid *gferrors.InvalidParamError

				require.ErrorAs(t, err, &invalid)
				assert.Equal(t, wantParam, invalid.Param)
				assert.EqualError(t, err, "invalid parameter "+wantParam+": not a valid GitHub name")
			})
		}
	}
}

func TestGitHubProviderCallsRefuseEmptyNames(t *testing.T) {
	for _, c := range gitHubNamedCalls(t) {
		for part, names := range map[string][2]string{"owner": {"", "repo"}, "repository": {"acme", ""}} {
			t.Run(c.name+"/"+part, func(t *testing.T) {
				wantParam := c.repoParam
				if part == "owner" {
					wantParam = c.ownerParam
				}

				_, requested, err := callGitHubNamed(t, c, names[0], names[1])

				assert.Empty(t, requested, "requests that left the service")

				var invalid *gferrors.InvalidParamError

				require.ErrorAs(t, err, &invalid)
				assert.Equal(t, wantParam, invalid.Param)
			})
		}
	}
}

func TestGitHubProviderCallsAcceptUsualNames(t *testing.T) {
	for _, c := range gitHubNamedCalls(t) {
		t.Run(c.name, func(t *testing.T) {
			_, requested, err := callGitHubNamed(t, c, "My-org_1", "my.repo-2_x")

			require.NoError(t, err)
			require.Len(t, requested, 1)

			path, _, _ := strings.Cut(requested[0], "?")
			assert.Equal(t, c.path, path)
		})
	}
}
