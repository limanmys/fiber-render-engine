package liman_permission

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/limanmys/render-engine/app/models"
)

func newApp(status int, has bool, permErr error, asked *string) *fiber.App {
	app := fiber.New(fiber.Config{ErrorHandler: func(c *fiber.Ctx, err error) error {
		var e *fiber.Error
		if errors.As(err, &e) {
			return c.SendStatus(e.Code)
		}
		return c.SendStatus(500)
	}})
	app.Use(func(c *fiber.Ctx) error {
		if c.Get("X-User") != "" {
			c.Locals("user_id", c.Get("X-User"))
		}
		return c.Next()
	})
	app.Use(handler("add_server",
		func(u *models.User) (*models.User, error) { return &models.User{ID: u.ID, Status: status}, nil },
		func(u *models.User, p string) (bool, error) { *asked = p; return has, permErr },
		func(code int, msg string) *fiber.Error { return fiber.NewError(code, msg) },
	))
	app.Post("/kubernetes/namespaces", func(c *fiber.Ctx) error { return c.SendString("ok") })
	return app
}

func TestLimanPermission(t *testing.T) {
	cases := []struct {
		name    string
		user    string
		status  int
		has     bool
		permErr error
		want    int
	}{
		{"admin", "u1", 1, false, nil, 200},
		{"user with add_server", "u2", 0, true, nil, 200},
		{"user without add_server", "u3", 0, false, nil, 403},
		{"permission lookup fails", "u4", 0, false, errors.New("db"), 500},
		{"no user in context", "", 0, true, nil, 401},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asked := ""
			app := newApp(tc.status, tc.has, tc.permErr, &asked)
			req := httptest.NewRequest("POST", "/kubernetes/namespaces", nil)
			req.Header.Set("X-User", tc.user)
			req.RemoteAddr = "127.0.0.1:1234"
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
			if tc.status != 1 && tc.user != "" && asked != "add_server" {
				t.Fatalf("checked permission %q, want add_server", asked)
			}
		})
	}
}
