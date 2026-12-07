package external_access

import (
	"strings"
	"sync"

	"github.com/gofiber/fiber/v2"
)

// publicSegments are the first path segments of render engine endpoints that
// browsers may reach through nginx: the extension runner ("/") and downloads.
var publicSegments = map[string]struct{}{
	"":         {},
	"download": {},
}

// New returns a middleware that rejects proxied requests to Liman's internal
// render engine endpoints (command, script, putFile, openTunnel, kubernetes...).
// Those are meant to be called only by the PHP sandbox and core, directly on
// 127.0.0.1:2806. Paths that are not render engine endpoints are left alone.
//
// The blocked set is derived from the routes registered on app, so a new
// internal endpoint is protected automatically; only publicSegments are exempt.
//
// nginx always sets X-Real-IP and X-Forwarded-For on requests it forwards
// (proxy_set_header overwrites any client-supplied value), while the sandbox
// and core never send them. Their presence therefore marks a request that came
// from outside. This also protects installations whose nginx configuration was
// not updated.
func New(app *fiber.App) fiber.Handler {
	var (
		once    sync.Once
		blocked map[string]struct{}
	)

	return func(c *fiber.Ctx) error {
		if !isProxied(c) {
			return c.Next()
		}

		// Routes are registered after middlewares, so collect them on first use.
		once.Do(func() {
			paths := []string{}
			for _, route := range app.GetRoutes(true) {
				paths = append(paths, route.Path)
			}
			blocked = internalSegments(paths)
		})

		if _, ok := blocked[firstSegment(c.Path())]; ok {
			return fiber.ErrNotFound
		}

		return c.Next()
	}
}

// internalSegments returns the first path segments of all routes that are not public.
func internalSegments(paths []string) map[string]struct{} {
	segments := map[string]struct{}{}
	for _, path := range paths {
		segment := firstSegment(path)
		if _, public := publicSegments[segment]; public {
			continue
		}
		segments[segment] = struct{}{}
	}
	return segments
}

// firstSegment returns the lowercased first path segment ("/kubernetes/x" -> "kubernetes").
// Fiber routes case-insensitively, so the comparison must be too.
func firstSegment(path string) string {
	path = strings.TrimLeft(path, "/")
	if i := strings.IndexByte(path, '/'); i >= 0 {
		path = path[:i]
	}
	return strings.ToLower(path)
}

func isProxied(c *fiber.Ctx) bool {
	return len(c.Request().Header.Peek("X-Real-IP")) > 0 ||
		len(c.Request().Header.Peek("X-Forwarded-For")) > 0
}
