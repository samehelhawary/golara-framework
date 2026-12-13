package http

import "github.com/samehelhawary/golara-framework/internal/httpkit"

// The framework's routing, middleware, foundation and testing packages reach
// the request plumbing below through internal/httpkit; applications receive a
// ready Ctx and never need it.
func init() {
	httpkit.Install(httpkit.Kit[*Ctx, RouteInfo, Session]{
		Acquire:          acquireCtx,
		Release:          releaseCtx,
		AddParam:         (*Ctx).addParam,
		ResetParams:      (*Ctx).resetParams,
		SetRoute:         (*Ctx).setRoute,
		SetSession:       (*Ctx).setSession,
		SetTrustedProxy:  (*Ctx).setTrustedProxy,
		SetCookieEncoder: (*Ctx).setCookieEncoder,
		SetCookieDecoder: (*Ctx).setCookieDecoder,
		Finish:           finish,
		RecordReturn:     recordReturn,
	})
}
