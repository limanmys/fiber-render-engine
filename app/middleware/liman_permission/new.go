package liman_permission

import (
	"github.com/gofiber/fiber/v2"
	"github.com/limanmys/render-engine/app/models"
	"github.com/limanmys/render-engine/internal/liman"
	"github.com/limanmys/render-engine/pkg/logger"
)

// New returns a middleware that only lets admins or users holding the given
// Liman-wide permission (e.g. "add_server") through, mirroring core's
// Permission::can($user, 'liman', 'id', $permission) check.
func New(permission string) fiber.Handler {
	return handler(permission, liman.GetUser, liman.HasLimanPermission, logger.FiberError)
}

func handler(
	permission string,
	getUser func(*models.User) (*models.User, error),
	hasPermission func(*models.User, string) (bool, error),
	reportError func(int, string) *fiber.Error,
) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userID, ok := c.Locals("user_id").(string)
		if !ok || userID == "" {
			return reportError(fiber.StatusUnauthorized, "authentication required")
		}

		user, err := getUser(&models.User{ID: userID})
		if err != nil {
			return reportError(fiber.StatusInternalServerError, "error while getting the user")
		}

		if user.Status == 1 {
			return c.Next()
		}

		allowed, err := hasPermission(user, permission)
		if err != nil {
			return reportError(fiber.StatusInternalServerError, "error while getting the permissions")
		}
		if !allowed {
			return reportError(fiber.StatusForbidden, "you have no permission to do this")
		}

		return c.Next()
	}
}
