package repositories

import (
	"context"
	"fmt"
	"strings"

	"github.com/viccon/sturdyc"

	"github.com/KubeRocketCI/gitfusion/internal/cache"
	gferrors "github.com/KubeRocketCI/gitfusion/internal/errors"
	"github.com/KubeRocketCI/gitfusion/internal/models"
	"github.com/KubeRocketCI/gitfusion/internal/services/bitbucket"
	"github.com/KubeRocketCI/gitfusion/internal/services/github"
	"github.com/KubeRocketCI/gitfusion/internal/services/gitlab"
	"github.com/KubeRocketCI/gitfusion/internal/services/krci"
	"github.com/KubeRocketCI/gitfusion/pkg/pointer"
)

type RepositoriesProvider interface {
	GetRepository(
		ctx context.Context,
		owner, repo string,
		settings krci.GitServerSettings,
	) (*models.Repository, error)
}

type OwnerRepositoriesProvider interface {
	ListRepositories(
		ctx context.Context,
		owner string,
		settings krci.GitServerSettings,
		listOptions models.ListOptions,
	) ([]models.Repository, error)
}

// InstallationRepositoriesProvider is for a provider API that has no owner or name filter.
type InstallationRepositoriesProvider interface {
	ListInstallationRepositories(
		ctx context.Context,
		settings krci.GitServerSettings,
	) ([]models.Repository, error)
}

type listRepositoriesFunc func(
	ctx context.Context,
	owner string,
	settings krci.GitServerSettings,
	listOptions models.ListOptions,
) ([]models.Repository, error)

// MultiProviderRepositoryService dynamically dispatches to the correct provider implementation.
type MultiProviderRepositoryService struct {
	providers map[string]RepositoriesProvider
	cache     *sturdyc.Client[[]models.Repository]
}

func NewMultiProviderRepositoryService() *MultiProviderRepositoryService {
	return &MultiProviderRepositoryService{
		providers: map[string]RepositoriesProvider{
			"github":    github.NewGitHubProvider(),
			"gitlab":    gitlab.NewGitlabProvider(),
			"bitbucket": bitbucket.NewBitbucketProvider(),
		},
		cache: cache.NewRepositoryCache(),
	}
}

// CheckGetRepository reports whether the provider implements getRepository.
func (m *MultiProviderRepositoryService) CheckGetRepository(gitProvider string) error {
	_, err := m.getRepositoryProvider(gitProvider)

	return err
}

// CheckListRepositories reports whether the provider implements listRepositories.
func (m *MultiProviderRepositoryService) CheckListRepositories(gitProvider string) error {
	_, err := m.listRepositoriesProvider(gitProvider)

	return err
}

func (m *MultiProviderRepositoryService) getRepositoryProvider(gitProvider string) (RepositoriesProvider, error) {
	return m.lookup(gitProvider, "getRepository")
}

func (m *MultiProviderRepositoryService) listRepositoriesProvider(gitProvider string) (listRepositoriesFunc, error) {
	const operation = "listRepositories"

	provider, err := m.lookup(gitProvider, operation)
	if err != nil {
		return nil, err
	}

	switch p := provider.(type) {
	case InstallationRepositoriesProvider:
		return m.listFromInstallation(p), nil
	case OwnerRepositoriesProvider:
		return m.listFromOwner(p), nil
	default:
		return nil, gferrors.UnsupportedOperation(gitProvider, operation)
	}
}

func (m *MultiProviderRepositoryService) lookup(gitProvider, operation string) (RepositoriesProvider, error) {
	provider, ok := m.providers[gitProvider]
	if !ok {
		return nil, gferrors.UnsupportedOperation(gitProvider, operation)
	}

	return provider, nil
}

func (m *MultiProviderRepositoryService) GetRepository(
	ctx context.Context,
	owner, repo string,
	settings krci.GitServerSettings,
) (*models.Repository, error) {
	provider, err := m.getRepositoryProvider(settings.GitProvider)
	if err != nil {
		return nil, err
	}

	return provider.GetRepository(ctx, owner, repo, settings)
}

func (m *MultiProviderRepositoryService) ListRepositories(
	ctx context.Context,
	owner string,
	settings krci.GitServerSettings,
	listOptions models.ListOptions,
) ([]models.Repository, error) {
	list, err := m.listRepositoriesProvider(settings.GitProvider)
	if err != nil {
		return nil, err
	}

	return list(ctx, owner, settings, listOptions)
}

func (m *MultiProviderRepositoryService) listFromOwner(provider OwnerRepositoriesProvider) listRepositoriesFunc {
	return func(
		ctx context.Context, owner string, settings krci.GitServerSettings, listOptions models.ListOptions,
	) ([]models.Repository, error) {
		key := fmt.Sprintf("%s|%s|%s", settings.GitServerName, owner, pointer.ValueOrEmpty(listOptions.Name))

		return m.cache.GetOrFetch(ctx, key, func(ctx context.Context) ([]models.Repository, error) {
			return provider.ListRepositories(ctx, owner, settings, listOptions)
		})
	}
}

func (m *MultiProviderRepositoryService) listFromInstallation(
	provider InstallationRepositoriesProvider,
) listRepositoriesFunc {
	return func(
		ctx context.Context, owner string, settings krci.GitServerSettings, listOptions models.ListOptions,
	) ([]models.Repository, error) {
		all, err := m.cache.GetOrFetch(ctx, settings.GitServerName, cache.Detached(
			func(ctx context.Context) ([]models.Repository, error) {
				return provider.ListInstallationRepositories(ctx, settings)
			},
		))
		if err != nil {
			return nil, err
		}

		return filterRepositories(all, owner, pointer.ValueOrEmpty(listOptions.Name)), nil
	}
}

func filterRepositories(repositories []models.Repository, owner, name string) []models.Repository {
	name = strings.ToLower(name)
	result := make([]models.Repository, 0)

	for i := range repositories {
		if strings.EqualFold(pointer.ValueOrEmpty(repositories[i].Owner), owner) &&
			strings.Contains(strings.ToLower(repositories[i].Name), name) {
			result = append(result, repositories[i])
		}
	}

	return result
}

// GetCache returns the repository cache instance for cache management.
func (m *MultiProviderRepositoryService) GetCache() *sturdyc.Client[[]models.Repository] {
	return m.cache
}
