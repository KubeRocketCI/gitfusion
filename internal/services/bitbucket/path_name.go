package bitbucket

import (
	"cmp"
	"errors"
	"strings"
	"unicode"

	gferrors "github.com/KubeRocketCI/gitfusion/internal/errors"
)

const (
	paramOwner    = "owner"
	paramRepoName = "repoName"
	paramProject  = "project"
)

var errUnsafePathName = errors.New("not a valid Bitbucket name")

// go-bitbucket does not escape the names in the request path, and url.PathEscape keeps "." and "..".
func checkPathName(param, name string) error {
	if name == "" || name == "." || name == ".." ||
		strings.ContainsAny(name, `/\?#%`) || strings.ContainsFunc(name, unicode.IsControl) {
		return &gferrors.InvalidParamError{Param: param, Err: errUnsafePathName}
	}

	return nil
}

func checkRepositoryPath(owner, repo string) error {
	return cmp.Or(checkPathName(paramOwner, owner), checkPathName(paramRepoName, repo))
}
