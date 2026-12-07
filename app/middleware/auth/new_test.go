package auth

import (
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/limanmys/render-engine/internal/user_token"
)

// Tokens issued for access-token requests are handed to the sandbox, which
// sends them back as "token". They must pass the regular JWT validation.
func TestIssuedUserTokenPassesJWTValidation(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")

	token, err := user_token.Create("user-123")
	if err != nil {
		t.Fatal(err)
	}

	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error { return jwtValidation(c, token) }, func(c *fiber.Ctx) error {
		if c.Locals("user_id") != "user-123" || c.Locals("token") != token {
			return c.SendStatus(500)
		}
		return c.SendStatus(200)
	})

	resp, err := app.Test(httptest.NewRequest("GET", "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}
