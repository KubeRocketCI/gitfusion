package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/KubeRocketCI/gitfusion/internal/models"
	"github.com/KubeRocketCI/gitfusion/internal/services/krci"
)

type installationServer struct {
	url    string
	calls  atomic.Int32
	status atomic.Int32
	onCall func()
}

func newInstallationServer(t *testing.T, pages ...[]string) *installationServer {
	t.Helper()

	s := &installationServer{}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /installation/repositories", func(w http.ResponseWriter, r *http.Request) {
		s.calls.Add(1)

		if s.onCall != nil {
			s.onCall()
		}

		if status := int(s.status.Load()); status != 0 {
			w.WriteHeader(status)

			return
		}

		page := 1
		if p := r.URL.Query().Get("page"); p != "" {
			page, _ = strconv.Atoi(p)
		}

		if page < len(pages) {
			w.Header().Set("Link", fmt.Sprintf(`<%s?page=%d>; rel="next"`, r.URL.Path, page+1))
		}

		repos := make([]map[string]any, 0, len(pages[page-1]))
		for _, name := range pages[page-1] {
			repos = append(repos, map[string]any{"name": name, "owner": map[string]any{"login": "Acme"}})
		}

		assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"repositories": repos}))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s.url = server.URL

	return s
}

func (s *installationServer) settings(gitServerName string) krci.GitServerSettings {
	return krci.GitServerSettings{Url: s.url, Token: "t0ken", GitProvider: "github", GitServerName: gitServerName}
}

func repositoryNames(repositories []models.Repository) []string {
	names := make([]string, 0, len(repositories))
	for i := range repositories {
		names = append(names, repositories[i].Name)
	}

	return names
}

func TestListRepositories_ReadsInstallationOncePerGitServer(t *testing.T) {
	server := newInstallationServer(t, []string{"API", "web"}, []string{"api-docs"})
	service := NewMultiProviderRepositoryService()
	api := "api"

	for _, tt := range []struct {
		owner string
		name  *string
		want  []string
	}{
		{owner: "a", want: []string{}},
		{owner: "ac", want: []string{}},
		{owner: "acm", want: []string{}},
		{owner: "acme", want: []string{"API", "web", "api-docs"}},
		{owner: "ACME", want: []string{"API", "web", "api-docs"}},
		{owner: "Acme", name: &api, want: []string{"API", "api-docs"}},
		{owner: "acme", want: []string{"API", "web", "api-docs"}},
	} {
		got, err := service.ListRepositories(
			context.Background(), tt.owner, server.settings("github"), models.ListOptions{Name: tt.name},
		)

		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Equal(t, tt.want, repositoryNames(got), tt.owner)
	}

	assert.EqualValues(t, 2, server.calls.Load(), "one call per page")

	_, err := service.ListRepositories(
		context.Background(), "acme", server.settings("other"), models.ListOptions{},
	)

	require.NoError(t, err)
	assert.EqualValues(t, 4, server.calls.Load(), "another GitServer reads its own installation")
}

func TestListRepositories_CanceledRequestDoesNotFailOthers(t *testing.T) {
	server := newInstallationServer(t, []string{"api"})
	started, release := make(chan struct{}), make(chan struct{})
	server.onCall = func() {
		close(started)
		<-release
	}
	service := NewMultiProviderRepositoryService()

	list := func(ctx context.Context, owner string) <-chan error {
		done := make(chan error, 1)

		go func() {
			_, err := service.ListRepositories(ctx, owner, server.settings("github"), models.ListOptions{})
			done <- err
		}()

		return done
	}

	ctx, cancel := context.WithCancel(context.Background())
	first := list(ctx, "acm")

	<-started

	second := list(context.Background(), "acme")

	cancel()
	close(release)

	assert.NoError(t, <-first)
	assert.NoError(t, <-second)
	assert.EqualValues(t, 1, server.calls.Load())
}
