package liman

import (
	"errors"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/limanmys/render-engine/app/models"
)

// GetServer must never resolve an empty ID to a server record.
// GORM ignores zero-valued struct fields in Where(), so an empty ID would
// previously produce an unconstrained "SELECT * FROM servers ... LIMIT 1"
// and return the FIRST server in the table — an authorization bypass for
// requests that omit the server_id parameter entirely.
func TestGetServerRejectsEmptyID(t *testing.T) {
	t.Run("nil server", func(t *testing.T) {
		result, err := GetServer(nil)
		if result != nil || err == nil {
			t.Fatalf("expected (nil, error), got (%v, %v)", result, err)
		}
		assertBadRequest(t, err)
	})

	t.Run("empty id", func(t *testing.T) {
		result, err := GetServer(&models.Server{ID: ""})
		if result != nil || err == nil {
			t.Fatalf("expected (nil, error), got (%v, %v)", result, err)
		}
		assertBadRequest(t, err)
	})
}

func assertBadRequest(t *testing.T, err error) {
	t.Helper()
	fiberErr := &fiber.Error{}
	if !errors.As(err, &fiberErr) {
		t.Fatalf("expected *fiber.Error, got %T: %v", err, err)
	}
	if fiberErr.Code != fiber.StatusBadRequest {
		t.Fatalf("expected 400, got %d", fiberErr.Code)
	}
}
