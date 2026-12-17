<a name="unreleased"></a>
## [Unreleased]


<a name="v0.8.1"></a>
## v0.8.1 - 2026-11-16
### Features

- add CRAP quality gate to make test and move to Go 1.26
- Add GitLab pipeline jobs and job trace endpoints
- implement pipeline listing API across multiple git providers
- extend PullRequest model with description, draft, and commit_sha fields
- add pull/merge request listing API across GitHub, GitLab, and Bitbucket
- Enhance GithubProvider ListUserOrganizations to include current user ([#35](https://github.com/KubeRocketCI/gitfusion/issues/35))
- Implement cache invalidation endpoint ([#33](https://github.com/KubeRocketCI/gitfusion/issues/33))
- Add /branches endpoint and services structure refactoring ([#27](https://github.com/KubeRocketCI/gitfusion/issues/27))
- Implement caching for repositories and organizations ([#21](https://github.com/KubeRocketCI/gitfusion/issues/21))
- Add endpoint to list organizations ([#19](https://github.com/KubeRocketCI/gitfusion/issues/19))
- Unify repository endpoints and add multi-provider support ([#15](https://github.com/KubeRocketCI/gitfusion/issues/15))
- Add user repositories for GitHub endpoint ([#13](https://github.com/KubeRocketCI/gitfusion/issues/13))
- Add repository name filter to repository listing endpoints ([#11](https://github.com/KubeRocketCI/gitfusion/issues/11))
- Add Bitbucket repository endpoints ([#9](https://github.com/KubeRocketCI/gitfusion/issues/9))
- Add GitLab repository endpoints ([#8](https://github.com/KubeRocketCI/gitfusion/issues/8))
- Adds Copilot instructions and PR generation guidelines
- GitHub repository endpoints

### Bug Fixes

- Bump golang.org/x/net to v0.62.0
- check provider support before reading GitServer credentials
- list the token user's private GitHub repositories
- reject unknown state and status query values
- re-link oapi-codegen when its version changes
- fall back to the GitHub user listing only on a 404
- drop the namespace log tag that httplog never writes
- inject build info into the binary
- probe /healthz over HTTP and keep it out of the request log
- classify rejected provider tokens and missing GitServers
- hide error causes behind RFC 9457 problem responses
- return 400 for an unknown cache endpoint
- page through all projects of a GitLab group
- stop sharing Bitbucket cookies across git servers
- reduce gitfusion Role to the verbs it uses
- remove unused GitLab InsecureSkipVerify
- Return 400 for unsupported provider in pipeline dispatch
- Replace deprecated Bitbucket workspaces endpoint with direct HTTP call
- Add proper 404/401 error handling
- Use Path instead of Name for GitLab repository ([#50](https://github.com/KubeRocketCI/gitfusion/issues/50))
- Incomplete branch list for Bitbucket ([#41](https://github.com/KubeRocketCI/gitfusion/issues/41))

### Code Refactoring

- drop nil checks on GitHub repositories the API never returns
- split Bitbucket pipeline listing into query and conversion
- invalidate caches through an endpoint lookup table

### Testing

- cover GitLab job trace error statuses
- cover Bitbucket pipeline errors, filters and skipped status
- cover pipeline list caching
- cover listing git server settings
- cover cache invalidation per endpoint
- cover GitLab repository, branch, group and pipeline calls
- cover Bitbucket repository and branch calls
- cover GitHub repository, branch and organization calls

### Routine

- Bump Go to 1.27.3
- Update current development version
- bump Go to 1.26.9
- bump oapi-codegen to v2.6.0
- fail new functions at CRAP 30 and above
- Update current development version
- Update current development version
- Add caching for pipeline jobs/traces and git-server settings
- Update current development version
- support Jira-prefixed CHANGELOG format
- remove PR title length validation
- Update current development version
- Align Chart.yaml ([#58](https://github.com/KubeRocketCI/gitfusion/issues/58))
- Disable regcred usage by default ([#58](https://github.com/KubeRocketCI/gitfusion/issues/58))
- Update current development version ([#58](https://github.com/KubeRocketCI/gitfusion/issues/58))
- validate commit title length and format
- Update current development version ([#54](https://github.com/KubeRocketCI/gitfusion/issues/54))
- Update KubeRocketAI ([#44](https://github.com/KubeRocketCI/gitfusion/issues/44))
- Setup KubeRocketAI ([#44](https://github.com/KubeRocketCI/gitfusion/issues/44))
- Update current development version ([#37](https://github.com/KubeRocketCI/gitfusion/issues/37))
- Enable CHANGELOG.md generation([#37](https://github.com/KubeRocketCI/gitfusion/issues/37))
- Add multi-arch build support ([#31](https://github.com/KubeRocketCI/gitfusion/issues/31))
- Bump CodeQL version ([#26](https://github.com/KubeRocketCI/gitfusion/issues/26))
- Align github templates ([#26](https://github.com/KubeRocketCI/gitfusion/issues/26))
- Align github templates ([#26](https://github.com/KubeRocketCI/gitfusion/issues/26))
- Align README file to reflect proper changes ([#17](https://github.com/KubeRocketCI/gitfusion/issues/17))
- Update .gitignore, add VSCode settings
- Update repository community artifacts

### Documentation

- add CLAUDE.md with repository guidance
- Improve GitHub Copilot configuration ([#17](https://github.com/KubeRocketCI/gitfusion/issues/17))
- Add GitHub Copilot configuration and assistance tools ([#17](https://github.com/KubeRocketCI/gitfusion/issues/17))


[Unreleased]: https://github.com/KubeRocketCI/gitfusion/compare/v0.8.1...HEAD
