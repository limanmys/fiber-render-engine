package handlers

import (
	"errors"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limanmys/render-engine/app/models"
	"github.com/limanmys/render-engine/internal/database"
	"github.com/limanmys/render-engine/internal/liman"
	"github.com/limanmys/render-engine/internal/process_queue"
	"github.com/limanmys/render-engine/pkg/helpers"
	"github.com/limanmys/render-engine/pkg/logger"
	"gorm.io/gorm"
)

type QueueHandler struct {
	db *gorm.DB
}

func NewQueueHandler() *QueueHandler {
	return &QueueHandler{
		db: database.Connection(),
	}
}

func bindQueueUser(data map[string]interface{}, authenticatedUserID string) error {
	if suppliedUserID, ok := data["user_id"].(string); ok && suppliedUserID != "" && suppliedUserID != authenticatedUserID {
		return errors.New("queue user does not match authenticated user")
	}

	data["user_id"] = authenticatedUserID
	return nil
}

// Create creates new queue
// validateQueueData checks the fields a queued job reads as strings, so a
// malformed job is rejected here instead of panicking in its worker.
func validateQueueData(data map[string]interface{}) (string, error) {
	for _, field := range []string{"server_id", "extension_id"} {
		value, ok := data[field].(string)
		if !ok || !helpers.CheckUUID(value) {
			return field, errors.New(field + " must be a valid id")
		}
	}
	for _, field := range []string{"target", "payload"} {
		if _, ok := data[field].(string); !ok {
			return field, errors.New(field + " must be a string")
		}
	}
	return "", nil
}

func (h *QueueHandler) Create(c *fiber.Ctx) error {
	var formData map[string]string
	queue := &models.Queue{}
	if err := c.BodyParser(&queue); err != nil {
		formData = helpers.GetFormData(c)
		if formData == nil {
			return err
		}
	}

	if queue.Type == "" {
		queue = &models.Queue{
			Type: models.Operation(formData["type"]),
			Data: map[string]interface{}{
				"extension_id": formData["extension_id"],
				"server_id":    formData["server_id"],
				"user_id":      formData["user_id"],
				"target":       formData["target"],
				"payload":      formData["payload"],
			},
		}
	}

	if queue.Data == nil {
		queue.Data = make(map[string]interface{})
	}
	if err := bindQueueUser(queue.Data, c.Locals("user_id").(string)); err != nil {
		return logger.FiberError(fiber.StatusForbidden, err.Error())
	}

	if field, err := validateQueueData(queue.Data); err != nil {
		return c.Status(422).JSON(fiber.Map{field: err.Error()})
	}

	// JSON bodies are invisible to the permission middleware (it reads form
	// values), so the server and extension of the job are authorized here.
	user, err := liman.GetUser(&models.User{ID: c.Locals("user_id").(string)})
	if err != nil {
		return logger.FiberError(fiber.StatusForbidden, "user not found")
	}
	if user.Status != 1 {
		perms, err := liman.GetObjectPermissions(user)
		if err != nil {
			return logger.FiberError(fiber.StatusInternalServerError, "error while getting the object permissions")
		}
		if !liman.HasObjectPermission(perms, "server", queue.Data["server_id"].(string)) ||
			!liman.HasObjectPermission(perms, "extension", queue.Data["extension_id"].(string)) {
			return logger.FiberError(fiber.StatusForbidden, "you are not allowed to use this server or extension")
		}
	}

	// Create queue object
	if err := h.db.Create(queue).Error; err != nil {
		return err
	}

	// Start processing by type
	var processor process_queue.ProcessQueue
	switch queue.Type {
	case models.OperationReport:
		processor = &process_queue.CreateReport{
			Queue: queue,
			DB:    h.db,
		}

		go processor.Process()
	}

	return c.JSON(queue)
}

// Index lists all queues
func (h *QueueHandler) Index(c *fiber.Ctx) error {
	extension_id, err := uuid.Parse(c.FormValue("extension_id"))
	if err != nil {
		return errors.New("invalid extension id")
	}

	user_id, err := uuid.Parse(c.Locals("user_id").(string))
	if err != nil {
		return errors.New("invalid user id")
	}

	server_id, err := uuid.Parse(c.FormValue("server_id"))
	if err != nil {
		return errors.New("invalid server id")
	}

	if c.FormValue("queue_type") == "" {
		return errors.New("invalid queue type")
	}

	var queues []*models.Queue
	if err := h.db.Model(&models.Queue{}).
		Where("type = ?", c.FormValue("queue_type")).
		Where("data->>'extension_id' = ?", extension_id).
		Where("data->>'server_id' = ?", server_id).
		Where("data->>'user_id' = ?", user_id).Find(&queues).Error; err != nil {
		return err
	}

	return c.JSON(queues)
}

// Delete deletes specified queue
func (h *QueueHandler) Delete(c *fiber.Ctx) error {
	// Parse uuid
	uid_, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return err
	}

	extension_id, err := uuid.Parse(c.FormValue("extension_id"))
	if err != nil {
		return errors.New("invalid extension id")
	}

	user_id, err := uuid.Parse(c.Locals("user_id").(string))
	if err != nil {
		return errors.New("invalid user id")
	}

	server_id, err := uuid.Parse(c.FormValue("server_id"))
	if err != nil {
		return errors.New("invalid server id")
	}

	if c.FormValue("queue_type") == "" {
		return errors.New("invalid queue type")
	}

	if err := h.db.Model(&models.Queue{}).
		Where("type = ?", c.FormValue("queue_type")).
		Where("id = ?", uid_).
		Where("data->>'extension_id' = ?", extension_id).
		Where("data->>'server_id' = ?", server_id).
		Where("data->>'user_id' = ?", user_id).Delete(models.Queue{}).Error; err != nil {
		return err
	}

	return c.JSON("Item deleted successfully.")
}
