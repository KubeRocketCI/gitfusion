package bitbucket

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gferrors "github.com/KubeRocketCI/gitfusion/internal/errors"
	"github.com/KubeRocketCI/gitfusion/internal/services/krci"
)

func TestBitbucketServiceCallsSendTokenAsBearer(t *testing.T) {
	for _, c := range allBitbucketCalls(t) {
		t.Run(c.name, func(t *testing.T) {
			var requests int

			mux := http.NewServeMux()
			mux.HandleFunc("GET /2.0/", func(w http.ResponseWriter, r *http.Request) {
				requests++

				assertBitbucketTestAuth(t, r)
				writeBitbucketJSON(t, w, http.StatusOK, map[string]any{"values": []any{}})
			})

			_, err := c.call(newBitbucketTestService(t, mux), bitbucketTestSettings())

			require.NoError(t, err)
			assert.Equal(t, 1, requests)
		})
	}
}

func TestBitbucketServiceCallsReportRefusedToken(t *testing.T) {
	for _, c := range allBitbucketCalls(t) {
		t.Run(c.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /2.0/", bitbucketErrorHandler(t, http.StatusUnauthorized))

			_, err := c.call(newBitbucketTestService(t, mux), bitbucketTestSettings())

			require.ErrorIs(t, err, gferrors.ErrUnauthorized)
			assert.NotContains(t, err.Error(), testBitbucketToken())
		})
	}
}

func TestBitbucketServiceCallsIgnoreWhitespaceAroundToken(t *testing.T) {
	tests := map[string]string{
		"space at the start":   " " + testBitbucketToken(),
		"newline at the start": "\n" + testBitbucketToken(),
		"space at the end":     testBitbucketToken() + " ",
		"newline at the end":   testBitbucketToken() + "\n",
		"CRLF at both ends":    "\r\n" + testBitbucketToken() + "\r\n",
	}

	for _, c := range allBitbucketCalls(t) {
		for name, token := range tests {
			t.Run(c.name+"/"+name, func(t *testing.T) {
				var requests int

				mux := http.NewServeMux()
				mux.HandleFunc("GET /2.0/", func(w http.ResponseWriter, r *http.Request) {
					requests++

					assertBitbucketTestAuth(t, r)
					writeBitbucketJSON(t, w, http.StatusOK, map[string]any{"values": []any{}})
				})

				_, err := c.call(newBitbucketTestService(t, mux), krci.GitServerSettings{Token: token})

				require.NoError(t, err)
				assert.Equal(t, 1, requests)
			})
		}
	}
}

func TestBitbucketServiceCallsRefuseBlankToken(t *testing.T) {
	for _, c := range allBitbucketCalls(t) {
		for name, token := range map[string]string{"empty": "", "space": " ", "newline": "\n", "mixed": " \t\r\n"} {
			t.Run(c.name+"/"+name, func(t *testing.T) {
				var requests int

				mux := http.NewServeMux()
				mux.HandleFunc("GET /2.0/", func(w http.ResponseWriter, _ *http.Request) {
					requests++

					writeBitbucketJSON(t, w, http.StatusOK, map[string]any{"values": []any{}})
				})

				got, err := c.call(newBitbucketTestService(t, mux), krci.GitServerSettings{Token: token})

				assert.Zero(t, requests, "requests that left the service")
				assert.Nil(t, got)
				assert.EqualError(t, err, "bitbucket token is empty")
			})
		}
	}
}
