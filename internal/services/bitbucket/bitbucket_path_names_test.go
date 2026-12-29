package bitbucket

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gferrors "github.com/KubeRocketCI/gitfusion/internal/errors"
	"github.com/KubeRocketCI/gitfusion/internal/models"
)

const (
	paramOwner    = "owner"
	paramRepoName = "repoName"
	paramProject  = "project"
)

type bitbucketNamedCall struct {
	name       string
	path       string
	repoParam  string
	ownerParam string
	call       func(svc *BitbucketService, owner, repo string) (any, error)
}

func bitbucketNamedCalls(t *testing.T) []bitbucketNamedCall {
	t.Helper()

	settings := bitbucketTestSettings()

	return []bitbucketNamedCall{
		{
			name: "GetRepository", path: "/2.0/repositories/My-team_1/my.repo-2_x",
			ownerParam: paramOwner, repoParam: paramRepoName,
			call: func(svc *BitbucketService, owner, repo string) (any, error) {
				return svc.GetRepository(t.Context(), owner, repo, settings)
			},
		},
		{
			name: "ListRepositories", path: "/2.0/repositories/My-team_1", ownerParam: paramOwner,
			call: func(svc *BitbucketService, owner, _ string) (any, error) {
				return svc.ListRepositories(t.Context(), owner, settings, models.ListOptions{})
			},
		},
		{
			name: "ListBranches", path: "/2.0/repositories/My-team_1/my.repo-2_x/refs/branches",
			ownerParam: paramOwner, repoParam: paramRepoName,
			call: func(svc *BitbucketService, owner, repo string) (any, error) {
				return svc.ListBranches(t.Context(), owner, repo, settings, models.ListOptions{})
			},
		},
		{
			name: "ListPullRequests", path: "/2.0/repositories/My-team_1/my.repo-2_x/pullrequests",
			ownerParam: paramOwner, repoParam: paramRepoName,
			call: func(svc *BitbucketService, owner, repo string) (any, error) {
				return svc.ListPullRequests(
					t.Context(), owner, repo, settings, models.PullRequestListOptions{State: "open", Page: 1, PerPage: 10},
				)
			},
		},
	}
}

func unsafeBitbucketNames() map[string]string {
	return map[string]string{
		"path and query":    "team/repo/refs/tags?x=",
		"empty":             "",
		"slash":             "se/cret",
		"backslash":         `se\cret`,
		"question mark":     "se?cret",
		"hash":              "se#cret",
		"percent":           "se%2Fcret",
		"line feed":         "se\ncret",
		"delete character":  "se\x7fcret",
		"C1 control":        "se\u0085cret",
		"current directory": ".",
		"parent directory":  "..",
	}
}

func assertBitbucketNameRefused(t *testing.T, param string, call func(*BitbucketService) (any, error)) {
	t.Helper()

	var requested []string

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.RequestURI)

		writeBitbucketJSON(t, w, http.StatusOK, map[string]any{"values": []any{}})
	})

	got, err := call(newBitbucketTestService(t, handler))

	assert.Empty(t, requested, "requests that left the service")
	assert.Nil(t, got)

	var invalid *gferrors.InvalidParamError

	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, param, invalid.Param)
	assert.EqualError(t, err, "invalid parameter "+param+": not a valid Bitbucket name")
}

func TestBitbucketServiceCallsRefuseUnsafeNames(t *testing.T) {
	for _, c := range bitbucketNamedCalls(t) {
		for name, value := range unsafeBitbucketNames() {
			t.Run(c.name+"/owner/"+name, func(t *testing.T) {
				assertBitbucketNameRefused(t, c.ownerParam, func(svc *BitbucketService) (any, error) {
					return c.call(svc, value, "repo")
				})
			})

			if c.repoParam == "" {
				continue
			}

			t.Run(c.name+"/repository/"+name, func(t *testing.T) {
				assertBitbucketNameRefused(t, c.repoParam, func(svc *BitbucketService) (any, error) {
					return c.call(svc, "team", value)
				})
			})
		}
	}
}

func TestBitbucketServiceListPipelinesRefusesUnsafeNames(t *testing.T) {
	for name, value := range unsafeBitbucketNames() {
		// common.SplitProject refuses an empty name with its own text.
		if value == "" {
			continue
		}

		for part, project := range map[string]string{"owner": value + "/repo", "repository": "team/" + value} {
			t.Run(part+"/"+name, func(t *testing.T) {
				assertBitbucketNameRefused(t, paramProject, func(svc *BitbucketService) (any, error) {
					return svc.ListPipelines(
						t.Context(), project, bitbucketTestSettings(), models.PipelineListOptions{Page: 1, PerPage: 10},
					)
				})
			})
		}
	}
}

func TestBitbucketServiceCallsAcceptUsualNames(t *testing.T) {
	const owner, repo = "My-team_1", "my.repo-2_x"

	calls := append(bitbucketNamedCalls(t), bitbucketNamedCall{
		name: "ListPipelines", path: "/2.0/repositories/My-team_1/my.repo-2_x/pipelines/",
		call: func(svc *BitbucketService, owner, repo string) (any, error) {
			return svc.ListPipelines(
				t.Context(), owner+"/"+repo, bitbucketTestSettings(), models.PipelineListOptions{Page: 1, PerPage: 10},
			)
		},
	})

	for _, c := range calls {
		t.Run(c.name, func(t *testing.T) {
			var requested []string

			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requested = append(requested, r.URL.EscapedPath())

				writeBitbucketJSON(t, w, http.StatusOK, map[string]any{"values": []any{}})
			})

			_, err := c.call(newBitbucketTestService(t, handler), owner, repo)

			require.NoError(t, err)
			assert.Equal(t, []string{c.path}, requested)
		})
	}
}
