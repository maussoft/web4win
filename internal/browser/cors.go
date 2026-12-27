package browser

import (
	"context"
	"fmt"
	"net/http"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
)

// getResource loads a resource that a document at referer asks for, by
// its key (see engine.SplitRequest), as the Fetch standard does for its
// kind: an image or style sheet is a no-cors request unless its element
// or url() has CORS settings, a font is always a CORS request. A load
// that CORS does not allow fails.
func getResource(ctx context.Context, c *fetch.Client, key, referer, accept string, font bool, limit int64) (*fetch.Response, []byte, error) {
	u, cors := engine.SplitRequest(key)
	req := fetch.Request{URL: u, Referer: referer, Accept: accept, Origin: fetch.Origin(referer), Mode: fetch.ModeNoCORS, Credentials: fetch.CredentialsSameOrigin}
	if cors != "" || font {
		req.Mode = fetch.ModeCORS
	}
	if cors == "use-credentials" {
		req.Credentials = fetch.CredentialsInclude
	}
	r, err := c.Fetch(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	data, err := fetch.ReadAll(r, limit)
	status := r.Status
	if r.Type == fetch.TypeOpaque {
		status = r.InternalStatus
	}
	if err == nil && status >= 400 {
		err = fmt.Errorf("%d %s", status, http.StatusText(status))
	}
	return r, data, err
}
