package organizations

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/viccon/sturdyc"

	"github.com/KubeRocketCI/gitfusion/internal/cache"
	gferrors "github.com/KubeRocketCI/gitfusion/internal/errors"
	"github.com/KubeRocketCI/gitfusion/internal/models"
	"github.com/KubeRocketCI/gitfusion/internal/services/krci"
)

type stubProvider struct {
	organizations []models.Organization
	err           error
}

func (p *stubProvider) ListUserOrganizations(
	context.Context, krci.GitServerSettings,
) ([]models.Organization, error) {
	return p.organizations, p.err
}

func TestListUserOrganizations_ReadsProviderAgainAfter60Seconds(t *testing.T) {
	clock := sturdyc.NewTestClock(time.Now())
	provider := &stubProvider{organizations: []models.Organization{}}
	service := NewMultiProviderOrganizationsService()
	service.providers["github"] = provider
	service.githubCache = cache.NewGitHubOrganizationCache(
		sturdyc.WithClock(clock), sturdyc.WithNoContinuousEvictions(),
	)

	list := func() ([]models.Organization, error) {
		return service.ListUserOrganizations(
			context.Background(), krci.GitServerSettings{GitProvider: "github", GitServerName: "github"},
		)
	}

	got, err := list()
	require.NoError(t, err)
	require.Empty(t, got)

	acme := []models.Organization{{Id: "9", Name: "acme"}}
	provider.organizations = acme

	clock.Add(61 * time.Second)

	got, err = list()
	require.NoError(t, err)
	assert.Equal(t, acme, got)

	provider.err = gferrors.ErrUnauthorized

	clock.Add(61 * time.Second)

	_, err = list()
	assert.ErrorIs(t, err, gferrors.ErrUnauthorized)
}

func TestListUserOrganizations_GitLabDoesNotReadAllPagesAgainAfter60Seconds(t *testing.T) {
	var calls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)

		if r.URL.Query().Get("page") != "2" {
			w.Header().Set("X-Next-Page", "2")
		}

		_, _ = io.WriteString(w, `[{"id":1,"full_path":"acme"}]`)
	}))
	t.Cleanup(server.Close)

	clock := sturdyc.NewTestClock(time.Now())
	service := NewMultiProviderOrganizationsService()
	service.cache = cache.NewOrganizationCache(sturdyc.WithClock(clock), sturdyc.WithNoContinuousEvictions())

	list := func() {
		got, err := service.ListUserOrganizations(context.Background(), krci.GitServerSettings{
			Url: server.URL, Token: "t0ken", GitProvider: "gitlab", GitServerName: "gitlab",
		})
		require.NoError(t, err)
		require.Len(t, got, 2)
	}

	list()
	require.EqualValues(t, 2, calls.Load(), "one call per page")

	clock.Add(61 * time.Second)

	list()
	assert.EqualValues(t, 2, calls.Load())
}

func TestListUserOrganizations_GitHubReadsProviderAgainAfterInvalidate(t *testing.T) {
	provider := &stubProvider{organizations: []models.Organization{}}
	service := NewMultiProviderOrganizationsService()
	service.providers["github"] = provider
	manager := cache.NewManager(nil, service.GetCaches(), nil, nil, nil, nil, nil)

	list := func() []models.Organization {
		got, err := service.ListUserOrganizations(
			context.Background(), krci.GitServerSettings{GitProvider: "github", GitServerName: "github"},
		)
		require.NoError(t, err)

		return got
	}

	require.Empty(t, list())

	acme := []models.Organization{{Id: "9", Name: "acme"}}
	provider.organizations = acme

	require.Empty(t, list(), "served from the cache")
	require.NoError(t, manager.InvalidateCache(string(models.Organizations)))

	assert.Equal(t, acme, list())
}

type blockingProvider struct {
	calls   atomic.Int32
	release chan struct{}
}

func (p *blockingProvider) ListUserOrganizations(
	ctx context.Context, _ krci.GitServerSettings,
) ([]models.Organization, error) {
	p.calls.Add(1)

	select {
	case <-p.release:
		return []models.Organization{{Id: "9", Name: "acme"}}, ctx.Err()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestListUserOrganizations_CanceledRequestDoesNotFailOthers(t *testing.T) {
	service := NewMultiProviderOrganizationsService()

	synctest.Test(t, func(t *testing.T) {
		provider := &blockingProvider{release: make(chan struct{})}
		service.providers["github"] = provider
		service.githubCache = cache.NewGitHubOrganizationCache(sturdyc.WithNoContinuousEvictions())

		list := func(ctx context.Context) <-chan error {
			done := make(chan error, 1)

			go func() {
				_, err := service.ListUserOrganizations(
					ctx, krci.GitServerSettings{GitProvider: "github", GitServerName: "github"},
				)
				done <- err
			}()

			synctest.Wait()

			return done
		}

		ctx, cancel := context.WithCancel(context.Background())
		first := list(ctx)
		second := list(context.Background())

		cancel()
		synctest.Wait()
		close(provider.release)

		assert.NoError(t, <-first)
		assert.NoError(t, <-second)
		assert.EqualValues(t, 1, provider.calls.Load())
	})
}

func TestListUserOrganizations_GitHubFetchStopsAfter60Seconds(t *testing.T) {
	service := NewMultiProviderOrganizationsService()

	synctest.Test(t, func(t *testing.T) {
		service.providers["github"] = &blockingProvider{}
		service.githubCache = cache.NewGitHubOrganizationCache(sturdyc.WithNoContinuousEvictions())
		start := time.Now()

		_, err := service.ListUserOrganizations(
			context.Background(), krci.GitServerSettings{GitProvider: "github", GitServerName: "github"},
		)

		assert.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Equal(t, 60*time.Second, time.Since(start))
	})
}
