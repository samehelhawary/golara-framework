package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	stdhttp "net/http"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// ResumeRoute is the name of the route Routes registers.
const ResumeRoute = "workflow.resume"

// maxResumeBody is the largest JSON body the resume route takes.
const maxResumeBody = 1 << 20

// WithRouter sets the router whose ResumeRoute ResumeURL links to; the
// application sets its own.
func WithRouter(r *routing.Router) Option { return func(m *Manager) { m.router = r } }

// Routes registers ResumeRoute on r: POST {prefix}/resume/{token}
// ("/_workflow" when prefix is empty) resumes the token's wait with the
// request's JSON body as the payload (null when empty). It answers 202,
// 404 for an unknown token, 409 for a finished run or a closed wait, and
// 422 for a body that is not JSON. The token is the credential, so the
// route needs no session or CSRF token: register it outside the web
// middleware group.
func Routes(r *routing.Router, prefix string) *routing.Route {
	if prefix == "" {
		prefix = "/_workflow"
	}
	prefix = "/" + strings.Trim(prefix, "/")
	return r.Post(prefix+"/resume/{token}", resumeHandler).As(ResumeRoute)
}

func resumeHandler(c *http.Ctx) error {
	body, err := io.ReadAll(stdhttp.MaxBytesReader(c.W, c.R.Body, maxResumeBody))
	if err != nil {
		return c.JSON(stdhttp.StatusRequestEntityTooLarge, map[string]string{"message": "The body is too large."})
	}
	payload := json.RawMessage("null")
	if len(strings.TrimSpace(string(body))) > 0 {
		if !json.Valid(body) {
			return c.JSON(stdhttp.StatusUnprocessableEntity, map[string]string{"message": "The body must be JSON."})
		}
		payload = body
	}
	err = ResumeToken(c.Context(), c.Param("token"), payload)
	switch {
	case err == nil:
		return c.JSON(stdhttp.StatusAccepted, map[string]bool{"resumed": true})
	case errors.Is(err, ErrInvalidToken):
		return c.JSON(stdhttp.StatusNotFound, map[string]string{"message": "Unknown token."})
	case errors.Is(err, ErrRunFinished), errors.Is(err, ErrWaitClosed):
		return c.JSON(stdhttp.StatusConflict, map[string]string{"message": "The workflow is no longer waiting."})
	}
	return err
}

// ResumeURL returns the URL of ResumeRoute for a token of NewToken: a
// POST to it resumes the token's wait. Give it to a service that calls
// back, or put it in a form.
func ResumeURL(ctx context.Context, token string) (string, error) {
	m := managerFrom(ctx)
	if m.router == nil {
		return "", errors.New("workflow: ResumeURL needs the router (WithRouter) and the routes (Routes)")
	}
	u, err := m.router.URL().For(nil).Route(ResumeRoute, map[string]any{"token": token})
	if err != nil {
		return "", fmt.Errorf("workflow: %w", err)
	}
	return u, nil
}
