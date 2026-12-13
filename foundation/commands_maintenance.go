package foundation

import (
	"context"
	stderrors "errors"
	"fmt"
	stdhttp "net/http"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/foundation/maintenance"
	"github.com/samehelhawary/golara-framework/view"
)

type downCommand struct{ app *App }

func (*downCommand) Signature() string {
	return `down {--redirect= : The path that users should be redirected to}
		{--render= : The view that should be prerendered for display during maintenance mode}
		{--retry= : The number of seconds or the datetime after which the request may be retried}
		{--refresh= : The number of seconds after which the browser may refresh}
		{--secret= : The secret phrase that may be used to bypass maintenance mode}
		{--with-secret : Generate a random secret phrase that may be used to bypass maintenance mode}
		{--status=503 : The status code that should be used when returning the maintenance mode response}
		{--except=* : The paths that should remain reachable during maintenance mode}`
}

func (*downCommand) Description() string { return "Put the application into maintenance / demo mode" }

func (c *downCommand) Handle(ctx context.Context, io *console.IO) error {
	payload, err := c.payload(ctx, io)
	if err != nil {
		// Invalid options are the user's mistake: shown, not reported.
		return console.Fail("Failed to enter maintenance mode: %s.", strings.TrimSuffix(err.Error(), "."))
	}
	mode := c.app.MaintenanceMode()
	wasDown, err := mode.Active(ctx)
	if err == nil {
		err = mode.Activate(ctx, payload)
	}
	if err == nil {
		err = events.DispatchTo(ctx, c.app.Events(), maintenance.Enabled{})
	}
	if err != nil {
		c.app.Report(ctx, err)
		return console.Fail("Failed to enter maintenance mode: %s.", strings.TrimSuffix(err.Error(), "."))
	}
	if wasDown {
		io.Components().Info("Maintenance mode options updated.")
	} else {
		io.Components().Info("Application is now in maintenance mode.")
	}
	if payload.Secret != nil {
		url := strings.TrimRight(config.Get[string](c.app.config, "app.url"), "/")
		io.Components().Info(fmt.Sprintf("You may bypass maintenance mode via [%s/%s].", url, *payload.Secret))
	}
	return nil
}

// payload is the source's getDownFilePayload.
func (c *downCommand) payload(ctx context.Context, io *console.IO) (maintenance.Payload, error) {
	p := maintenance.Payload{Except: io.OptionArray("except"), Status: maintenance.DefaultStatus}
	if p.Except == nil {
		p.Except = []string{}
	}

	if r := io.Option("redirect"); r != "" {
		if r != "/" {
			r = "/" + strings.Trim(r, "/")
		}
		p.Redirect = &r
	}

	if s := io.Option("retry"); s != "" {
		// The source stores null for a retry value it cannot parse; Golara
		// reports it so a typo does not silently drop the Retry-After header.
		retry, err := maintenance.ParseRetry(ctx, s)
		if err != nil {
			return p, err
		}
		p.Retry = retry
	}

	if s := io.Option("refresh"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			return p, fmt.Errorf("invalid refresh value %q", s)
		}
		p.Refresh = &n
	}

	switch {
	case io.Option("secret") != "":
		s := io.Option("secret")
		p.Secret = &s
	case io.OptionBool("with-secret"):
		s := maintenance.GenerateSecret()
		p.Secret = &s
	}

	if s := io.Option("status"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			return p, fmt.Errorf("invalid status code %q", s)
		}
		p.Status = n
	}

	// The view is rendered now, so the page is served while the
	// application is down without the template engine or the database.
	if v := io.Option("render"); v != "" {
		page, err := renderMaintenanceView(ctx, v, p)
		if err != nil {
			return p, err
		}
		p.Template = &page
	}
	return p, nil
}

// renderMaintenanceView renders the view of down --render: the source
// framework's prerenderView. The view receives the props status, message
// and retryAfter (the Retry-After value, "" when not set); a view that
// declares none of them is rendered with its defaults. "errors::503" names the view
// errors.503.
func renderMaintenanceView(ctx context.Context, name string, p maintenance.Payload) (string, error) {
	name = strings.ReplaceAll(name, "::", ".")
	if !view.Exists(name) {
		return "", fmt.Errorf("the view [%s] does not exist (generate the views with golara gen views)", name)
	}
	retry := ""
	if p.Retry != nil {
		retry = p.Retry.HeaderValue()
	}
	data := map[string]any{"status": p.Status, "message": stdhttp.StatusText(p.Status), "retryAfter": retry}
	page, err := view.RenderString(ctx, name, data)
	if stderrors.Is(err, view.ErrDataType) {
		page, err = view.RenderString(ctx, name, nil)
	}
	if err != nil {
		return "", fmt.Errorf("render the view [%s]: %w", name, err)
	}
	return page, nil
}

type upCommand struct{ app *App }

func (*upCommand) Signature() string { return "up" }

func (*upCommand) Description() string { return "Bring the application out of maintenance mode" }

func (c *upCommand) Handle(ctx context.Context, io *console.IO) error {
	mode := c.app.MaintenanceMode()
	active, err := mode.Active(ctx)
	if err == nil && !active {
		io.Components().Info("Application is already up.")
		return nil
	}
	if err == nil {
		err = mode.Deactivate(ctx)
	}
	if err == nil {
		err = events.DispatchTo(ctx, c.app.Events(), maintenance.Disabled{})
	}
	if err != nil {
		c.app.Report(ctx, err)
		return console.Fail("Failed to disable maintenance mode: %s.", strings.TrimSuffix(err.Error(), "."))
	}
	io.Components().Info("Application is now live.")
	return nil
}
