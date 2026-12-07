package external_access

import (
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

type route struct{ method, path string }

// installedRoutes reads the real route table from app/routes/index.go, so every
// endpoint added there is covered by these tests (routes.Install itself needs a
// database connection).
func installedRoutes(t *testing.T) []route {
	t.Helper()
	src, err := os.ReadFile("../../routes/index.go")
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]string{"app": ""}
	for _, m := range regexp.MustCompile(`(\w+) := app\.Group\("([^"]+)"\)`).FindAllStringSubmatch(string(src), -1) {
		groups[m[1]] = m[2]
	}
	var found []route
	for _, m := range regexp.MustCompile(`(\w+)\.(Get|Post|Put|Patch|Delete)\("([^"]+)"`).FindAllStringSubmatch(string(src), -1) {
		prefix, ok := groups[m[1]]
		if !ok {
			t.Fatalf("unknown router %q in routes/index.go", m[1])
		}
		found = append(found, route{strings.ToUpper(m[2]), prefix + m[3]})
	}
	return found
}

// newApp mirrors the real server: the middleware first, then the real routes.
// Every route answers "passed", so 200 means the middleware let it through.
func newApp(t *testing.T) *fiber.App {
	app := fiber.New()
	app.Use(New(app))
	passed := func(c *fiber.Ctx) error { return c.SendString("passed") }
	for _, r := range installedRoutes(t) {
		app.Add(r.method, r.path, passed)
	}
	// Stand-in for anything that is not a Liman endpoint.
	app.Use(passed)
	return app
}

func status(t *testing.T, app *fiber.App, method, path, header string) int {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if header != "" {
		req.Header.Set(header, "203.0.113.7")
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

func TestEveryInternalRouteIsBlockedFromOutside(t *testing.T) {
	app := newApp(t)
	checked := 0
	for _, r := range installedRoutes(t) {
		path := strings.ReplaceAll(r.path, ":id", "123")
		if path == "/" || path == "/download" {
			if got := status(t, app, r.method, path, "X-Real-IP"); got != 200 {
				t.Errorf("public %s %s via proxy: status %d, want 200", r.method, path, got)
			}
			continue
		}
		for _, header := range []string{"X-Real-IP", "X-Forwarded-For"} {
			if got := status(t, app, r.method, path, header); got != 404 {
				t.Errorf("%s %s via proxy (%s): status %d, want 404", r.method, path, header, got)
			}
		}
		if got := status(t, app, r.method, path, ""); got != 200 {
			t.Errorf("%s %s direct: status %d, want 200", r.method, path, got)
		}
		checked++
	}
	if checked < 15 {
		t.Fatalf("only %d internal routes checked, route table looks wrong", checked)
	}
}

func TestExternalAccess(t *testing.T) {
	app := newApp(t)
	cases := []struct {
		method, path string
		proxied      bool
		want         int
	}{
		// Public through nginx.
		{"POST", "/", true, 200},
		{"GET", "/download?path=a", true, 200},
		{"GET", "/download/?path=a", true, 200},
		// Not a Liman endpoint: left alone.
		{"POST", "/sayfa", true, 200},
		{"GET", "/someExtensionPage/x", true, 200},
		// Liman internal endpoints, including case and slash variations.
		{"POST", "/command", true, 404},
		{"POST", "/COMMAND", true, 404},
		{"POST", "/Command/", true, 404},
		{"POST", "//command", true, 404},
		{"POST", "/kubernetes/namespaces", true, 404},
		{"DELETE", "/queue/123", true, 404},
		{"DELETE", "/cronjobs/123", true, 404},
		{"GET", "/metrics", true, 404},
		// Direct calls from the sandbox or core are unaffected.
		{"POST", "/command", false, 200},
		{"POST", "/kubernetes/namespaces", false, 200},
		{"GET", "/queue", false, 200},
	}
	for _, tc := range cases {
		header := ""
		if tc.proxied {
			header = "X-Real-IP"
		}
		if got := status(t, app, tc.method, tc.path, header); got != tc.want {
			t.Errorf("%s %s proxied=%v: status %d, want %d", tc.method, tc.path, tc.proxied, got, tc.want)
		}
	}
}
