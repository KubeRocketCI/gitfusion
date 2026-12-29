package common

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gferrors "github.com/KubeRocketCI/gitfusion/internal/errors"
)

const usualName = "My-org_1.x"

func unsafeNames() map[string]string {
	return map[string]string{
		"slash":             "a/b",
		"backslash":         `a\b`,
		"question mark":     "a?b",
		"hash":              "a#b",
		"percent":           "a%2Fb",
		"line feed":         "a\nb",
		"delete character":  "a\x7fb",
		"C1 control":        "a\u0085b",
		"current directory": ".",
		"parent directory":  "..",
	}
}

func assertNameRefused(t *testing.T, err error, param string) {
	t.Helper()

	var invalid *gferrors.InvalidParamError

	require.ErrorAs(t, err, &invalid)
	assert.Equal(t, param, invalid.Param)
	assert.EqualError(t, err, "invalid parameter "+param+": not a valid Forge name")
}

func TestPathNameChecks(t *testing.T) {
	checks := []struct {
		name  string
		param string
		check func(value string) error
	}{
		{"CheckOwner", "owner", func(v string) error { return CheckOwner("Forge", v) }},
		{"CheckRepository owner", "owner", func(v string) error { return CheckRepository("Forge", v, usualName) }},
		{"CheckRepository name", "repoName", func(v string) error { return CheckRepository("Forge", usualName, v) }},
	}

	refused := unsafeNames()
	refused["empty"] = ""

	for _, c := range checks {
		for name, value := range refused {
			t.Run(c.name+"/"+name, func(t *testing.T) {
				assertNameRefused(t, c.check(value), c.param)
			})
		}

		for _, value := range []string{usualName, ".github", "a..b", "{0b1c2d3e}"} {
			t.Run(c.name+"/accepts "+value, func(t *testing.T) {
				assert.NoError(t, c.check(value))
			})
		}
	}
}

func TestProjectNames(t *testing.T) {
	owner, repo, err := ProjectNames("Forge", usualName+"/.github")

	require.NoError(t, err)
	assert.Equal(t, usualName, owner)
	assert.Equal(t, ".github", repo)

	for name, value := range unsafeNames() {
		for part, project := range map[string]string{"owner": value + "/repo", "repository": "acme/" + value} {
			t.Run(part+"/"+name, func(t *testing.T) {
				owner, repo, err := ProjectNames("Forge", project)

				assertNameRefused(t, err, "project")
				assert.Empty(t, owner)
				assert.Empty(t, repo)
			})
		}
	}

	for _, project := range []string{"", "acme", "/repo", "acme/"} {
		t.Run("format "+project, func(t *testing.T) {
			_, _, err := ProjectNames("Forge", project)

			var invalid *gferrors.InvalidParamError

			require.ErrorAs(t, err, &invalid)
			assert.Equal(t, "project", invalid.Param)
		})
	}
}
