package common

import (
	"cmp"
	"fmt"
	"strings"
	"unicode"

	gferrors "github.com/KubeRocketCI/gitfusion/internal/errors"
)

const (
	paramOwner    = "owner"
	paramRepoName = "repoName"
	paramProject  = "project"
)

func CheckOwner(provider, owner string) error {
	return checkPathName(provider, paramOwner, owner)
}

func CheckRepository(provider, owner, repo string) error {
	return cmp.Or(checkPathName(provider, paramOwner, owner), checkPathName(provider, paramRepoName, repo))
}

func ProjectNames(provider, project string) (owner, repo string, err error) {
	owner, repo, err = SplitProject(project)
	if err != nil {
		return "", "", err
	}

	err = cmp.Or(checkPathName(provider, paramProject, owner), checkPathName(provider, paramProject, repo))
	if err != nil {
		return "", "", err
	}

	return owner, repo, nil
}

// go-bitbucket and go-github do not escape the names in the request path, and url.PathEscape keeps "." and "..".
func checkPathName(provider, param, name string) error {
	if name == "" || name == "." || name == ".." ||
		strings.ContainsAny(name, `/\?#%`) || strings.ContainsFunc(name, unicode.IsControl) {
		return &gferrors.InvalidParamError{Param: param, Err: fmt.Errorf("not a valid %s name", provider)}
	}

	return nil
}
