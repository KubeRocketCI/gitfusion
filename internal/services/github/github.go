package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/go-github/v72/github"

	gferrors "github.com/KubeRocketCI/gitfusion/internal/errors"
	"github.com/KubeRocketCI/gitfusion/internal/models"
	"github.com/KubeRocketCI/gitfusion/internal/services/krci"
	gfgithub "github.com/KubeRocketCI/gitfusion/pkg/github"
)

// classifyGitHubError maps a GitHub API error to a domain sentinel error:
// 404 to ErrNotFound, 401 and 403 to ErrUnauthorized.
// Returns nil for any other error, including *github.RateLimitError and *github.AbuseRateLimitError:
// go-github returns rate-limited 403 responses as these types, not as *github.ErrorResponse.
func classifyGitHubError(err error) error {
	ghErr := &github.ErrorResponse{}
	if !errors.As(err, &ghErr) {
		return nil
	}

	switch ghErr.Response.StatusCode {
	case http.StatusNotFound:
		return gferrors.ErrNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return gferrors.ErrUnauthorized
	default:
		return nil
	}
}

// wrapGitHubError prefixes err with msg; a status classifyGitHubError recognizes also wraps its sentinel.
func wrapGitHubError(msg string, err error) error {
	if sentinel := classifyGitHubError(err); sentinel != nil {
		return fmt.Errorf("%s: %w: %w", msg, sentinel, err)
	}

	return fmt.Errorf("%s: %w", msg, err)
}

const (
	stateOpen   = "open"
	stateClosed = "closed"
	stateMerged = "merged"
)

type GitHubProvider struct {
	httpClient *http.Client
}

func NewGitHubProvider() *GitHubProvider {
	return &GitHubProvider{httpClient: &http.Client{CheckRedirect: refuseUnsafeRedirect}}
}

const maxRedirects = 10

// refuseUnsafeRedirect keeps the token on the host and port of the GitServer and refuses https to http: go-github
// sets Authorization in the transport, so net/http cannot remove it on a redirect.
func refuseUnsafeRedirect(req *http.Request, via []*http.Request) error {
	from := via[0].URL

	if from.Scheme == "https" && req.URL.Scheme == "http" {
		return fmt.Errorf("%s answered with a redirect from https to http", from.Host)
	}

	if !strings.EqualFold(req.URL.Hostname(), from.Hostname()) || effectivePort(req.URL) != effectivePort(from) {
		return fmt.Errorf("%s answered with a redirect to another host or port: %s://%s",
			from.Host, req.URL.Scheme, req.URL.Host)
	}

	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}

	return nil
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}

	if u.Scheme == "https" {
		return "443"
	}

	return "80"
}

func (g *GitHubProvider) newClient(settings krci.GitServerSettings) (*github.Client, error) {
	baseURL, err := url.Parse(strings.TrimRight(settings.Url, "/") + "/")
	if err != nil {
		return nil, fmt.Errorf("invalid GitHub API URL: %w", err)
	}

	client := github.NewClient(g.httpClient).WithAuthToken(settings.Token)
	client.BaseURL = baseURL

	return client, nil
}

func (g *GitHubProvider) GetRepository(
	ctx context.Context,
	owner, repo string,
	settings krci.GitServerSettings,
) (*models.Repository, error) {
	client, err := g.newClient(settings)
	if err != nil {
		return nil, err
	}

	repository, _, err := client.Repositories.Get(ctx, owner, repo)
	if err != nil {
		return nil, wrapGitHubError(fmt.Sprintf("failed to get repository %s/%s", owner, repo), err)
	}

	return convertGitHubRepoToRepository(repository), nil
}

func (g *GitHubProvider) ListInstallationRepositories(
	ctx context.Context,
	settings krci.GitServerSettings,
) ([]models.Repository, error) {
	client, err := g.newClient(settings)
	if err != nil {
		return nil, err
	}

	it := gfgithub.ScanGitHubList(
		func(opt github.ListOptions) ([]*github.Repository, *github.Response, error) {
			list, resp, err := client.Apps.ListRepos(ctx, &opt)
			if err != nil {
				return nil, resp, err
			}

			return list.Repositories, resp, nil
		},
	)

	result := make([]models.Repository, 0)

	for repo, err := range it {
		if err != nil {
			return nil, wrapGitHubError("failed to list installation repositories", err)
		}

		result = append(result, *convertGitHubRepoToRepository(repo))
	}

	return result, nil
}

func convertGitHubRepoToRepository(repo *github.Repository) *models.Repository {
	owner := repo.GetOwner().GetLogin()
	htmlURL := repo.GetHTMLURL()

	return &models.Repository{
		DefaultBranch: repo.DefaultBranch,
		Description:   repo.Description,
		Id:            strconv.FormatInt(repo.GetID(), 10),
		Name:          repo.GetName(),
		Owner:         &owner,
		Url:           &htmlURL,
		Visibility:    convertVisibility(repo.GetPrivate()),
	}
}

func convertVisibility(isPrivate bool) *models.RepositoryVisibility {
	if isPrivate {
		visibility := models.RepositoryVisibilityPrivate

		return &visibility
	}

	visibility := models.RepositoryVisibilityPublic

	return &visibility
}

// ListUserOrganizations returns the account of the GitHub App installation, read from its first repository:
// an installation token gets 403 on the user endpoints.
func (g *GitHubProvider) ListUserOrganizations(
	ctx context.Context,
	settings krci.GitServerSettings,
) ([]models.Organization, error) {
	client, err := g.newClient(settings)
	if err != nil {
		return nil, err
	}

	repositories, _, err := client.Apps.ListRepos(ctx, &github.ListOptions{PerPage: 1})
	if err != nil {
		return nil, wrapGitHubError("failed to list installation repositories", err)
	}

	if len(repositories.Repositories) == 0 {
		return []models.Organization{}, nil
	}

	owner := repositories.Repositories[0].GetOwner()

	return []models.Organization{{
		Id:        strconv.FormatInt(owner.GetID(), 10),
		Name:      owner.GetLogin(),
		AvatarUrl: owner.AvatarURL,
	}}, nil
}

// ListBranches implements BranchesProvider for GitHubService.
// Returns all branches for the given repository. Pagination fields in the response reflect the full result.
func (g *GitHubProvider) ListBranches(
	ctx context.Context,
	owner, repo string,
	settings krci.GitServerSettings,
	_ models.ListOptions,
) ([]models.Branch, error) {
	client, err := g.newClient(settings)
	if err != nil {
		return nil, err
	}

	it := gfgithub.ScanGitHubList(
		func(opt github.ListOptions) ([]*github.Branch, *github.Response, error) {
			branchOpts := &github.BranchListOptions{
				ListOptions: opt,
			}

			return client.Repositories.ListBranches(ctx, owner, repo, branchOpts)
		},
	)

	branches := make([]models.Branch, 0)

	for b, err := range it {
		if err != nil {
			return nil, wrapGitHubError("failed to list branches", err)
		}

		branches = append(branches, models.Branch{
			Name: b.GetName(),
		})
	}

	return branches, nil
}

// ListPullRequests returns pull requests for the given repository with filtering and pagination.
// For "open" and "all" states, GitHub API handles filtering natively.
// For "merged" and "closed" states, post-filtering is required because GitHub API
// only supports state=closed (which includes both merged and truly-closed PRs).
func (g *GitHubProvider) ListPullRequests(
	ctx context.Context,
	owner, repo string,
	settings krci.GitServerSettings,
	opts models.PullRequestListOptions,
) (*models.PullRequestsResponse, error) {
	client, err := g.newClient(settings)
	if err != nil {
		return nil, err
	}

	ghState := mapPullRequestStateToGitHub(opts.State)

	if opts.State == stateMerged || opts.State == stateClosed {
		return g.listPullRequestsWithPostFilter(ctx, client, owner, repo, opts, ghState)
	}

	return g.listPullRequestsDirect(ctx, client, owner, repo, opts, ghState)
}

// listPullRequestsDirect handles states that GitHub API supports natively (open, all).
func (g *GitHubProvider) listPullRequestsDirect(
	ctx context.Context,
	client *github.Client,
	owner, repo string,
	opts models.PullRequestListOptions,
	ghState string,
) (*models.PullRequestsResponse, error) {
	ghPRs, resp, err := client.PullRequests.List(ctx, owner, repo, &github.PullRequestListOptions{
		State: ghState,
		ListOptions: github.ListOptions{
			Page:    opts.Page,
			PerPage: opts.PerPage,
		},
	})
	if err != nil {
		return nil, wrapGitHubError(fmt.Sprintf("failed to list pull requests for %s/%s", owner, repo), err)
	}

	result := make([]models.PullRequest, 0, len(ghPRs))
	for _, pr := range ghPRs {
		result = append(result, convertGitHubPullRequest(pr))
	}

	var total int

	switch {
	case resp.LastPage > 0:
		total = resp.LastPage * opts.PerPage
	case len(ghPRs) < opts.PerPage:
		total = (opts.Page-1)*opts.PerPage + len(result)
	default:
		total = opts.Page * opts.PerPage
	}

	return &models.PullRequestsResponse{
		Data: result,
		Pagination: models.Pagination{
			Total:   total,
			Page:    &opts.Page,
			PerPage: &opts.PerPage,
		},
	}, nil
}

// ghPostFilterPageSize is the page size used when fetching from GitHub for post-filtered states.
// Using the maximum (100) reduces the number of API round-trips needed.
const ghPostFilterPageSize = 100

// ghPostFilterMaxPages is the maximum number of GitHub API pages to fetch
// when post-filtering (merged/closed). This prevents unbounded API calls
// in pathological cases (e.g., repos with many closed PRs).
const ghPostFilterMaxPages = 50

// listPullRequestsWithPostFilter fetches closed PRs from GitHub page by page,
// applies post-filtering (merged vs truly-closed), and accumulates results
// until PerPage items are collected or all GitHub pages are exhausted.
func (g *GitHubProvider) listPullRequestsWithPostFilter(
	ctx context.Context,
	client *github.Client,
	owner, repo string,
	opts models.PullRequestListOptions,
	ghState string,
) (*models.PullRequestsResponse, error) {
	needed := opts.PerPage
	skip := (opts.Page - 1) * opts.PerPage

	result := make([]models.PullRequest, 0, needed)

	ghPage := 1
	pagesQueried := 0

	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("failed to list pull requests for %s/%s: %w", owner, repo, err)
		}

		if pagesQueried >= ghPostFilterMaxPages {
			break
		}

		ghPRs, resp, err := client.PullRequests.List(ctx, owner, repo, &github.PullRequestListOptions{
			State: ghState,
			ListOptions: github.ListOptions{
				Page:    ghPage,
				PerPage: ghPostFilterPageSize,
			},
		})

		pagesQueried++

		if err != nil {
			return nil, wrapGitHubError(fmt.Sprintf("failed to list pull requests for %s/%s", owner, repo), err)
		}

		for _, pr := range ghPRs {
			if !matchesPullRequestStateFilter(pr, opts.State) {
				continue
			}

			if skip > 0 {
				skip--

				continue
			}

			result = append(result, convertGitHubPullRequest(pr))

			if len(result) >= needed {
				// We filled the page before exhausting GitHub results.
				// Use a lower-bound estimate: at least one more page may exist.
				total := opts.Page*opts.PerPage + 1

				return &models.PullRequestsResponse{
					Data: result,
					Pagination: models.Pagination{
						Total:   total,
						Page:    &opts.Page,
						PerPage: &opts.PerPage,
					},
				}, nil
			}
		}

		if resp.NextPage == 0 {
			break
		}

		ghPage = resp.NextPage
	}

	return &models.PullRequestsResponse{
		Data: result,
		Pagination: models.Pagination{
			Total:   (opts.Page-1)*opts.PerPage + len(result),
			Page:    &opts.Page,
			PerPage: &opts.PerPage,
		},
	}, nil
}

func mapPullRequestStateToGitHub(state string) string {
	switch state {
	case stateMerged, stateClosed:
		return stateClosed
	case stateOpen:
		return stateOpen
	default:
		return "all"
	}
}

// matchesPullRequestStateFilter returns true if the GitHub PR matches the requested state filter.
func matchesPullRequestStateFilter(pr *github.PullRequest, state string) bool {
	switch state {
	case stateMerged:
		return pr.MergedAt != nil
	case stateClosed:
		// "closed" in our model means closed-but-not-merged.
		return pr.MergedAt == nil
	default:
		return true
	}
}

// convertGitHubPullRequest converts a GitHub PR to the internal model.
func convertGitHubPullRequest(pr *github.PullRequest) models.PullRequest {
	var state models.PullRequestState

	switch {
	case pr.MergedAt != nil:
		state = models.PullRequestStateMerged
	case pr.GetState() == stateClosed:
		state = models.PullRequestStateClosed
	default:
		state = models.PullRequestStateOpen
	}

	prModel := models.PullRequest{
		Id:           strconv.FormatInt(pr.GetID(), 10),
		Number:       pr.GetNumber(),
		Title:        pr.GetTitle(),
		State:        state,
		SourceBranch: pr.Head.GetRef(),
		TargetBranch: pr.Base.GetRef(),
		Url:          pr.GetHTMLURL(),
		CreatedAt:    pr.GetCreatedAt().Time,
		UpdatedAt:    pr.GetUpdatedAt().Time,
		Draft:        pr.Draft,
	}

	if pr.GetBody() != "" {
		prModel.Description = pr.Body
	}

	if pr.Head != nil && pr.Head.GetSHA() != "" {
		prModel.CommitSha = pr.Head.SHA
	}

	if pr.User != nil {
		prModel.Author = &models.Owner{
			Id:        strconv.FormatInt(pr.User.GetID(), 10),
			Name:      pr.User.GetLogin(),
			AvatarUrl: pr.User.AvatarURL,
		}
	}

	return prModel
}
