package sandbox

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"al.essio.dev/pkg/shellescape"
	"github.com/gofiber/fiber/v2"
	"github.com/limanmys/render-engine/app/models"
	"github.com/limanmys/render-engine/internal/auth"
	"github.com/limanmys/render-engine/internal/constants"
	"github.com/limanmys/render-engine/internal/liman"
	"github.com/limanmys/render-engine/pkg/helpers"
	"github.com/limanmys/render-engine/pkg/logger"
	"github.com/mervick/aes-everywhere/go/aes256"
)

// SANDBOX_ENV_PREFIX clears the inherited environment before starting the sandbox
const SANDBOX_ENV_PREFIX = "env -i PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin LANG=C.UTF-8 "

var targetFunctionPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// localePattern accepts language tags such as "tr", "en", "de", "en_US" or "pt-BR".
var localePattern = regexp.MustCompile(`^[A-Za-z]{2,3}([_-][A-Za-z0-9]{2,8})?$`)

// SafeLocale returns locale when it is a plain language tag, otherwise the
// default. The sandbox builds "lang/<locale>.json" paths from it, so values
// like "../../x" must never reach it.
func SafeLocale(locale string) string {
	if localePattern.MatchString(locale) {
		return locale
	}
	if fallback := helpers.Env("APP_LANG", "tr"); localePattern.MatchString(fallback) {
		return fallback
	}
	return "tr"
}

// ValidateTargetFunction ensures the requested function name is a plain identifier.
// An empty name is allowed for callers that only validate access.
func ValidateTargetFunction(name string) error {
	if !IsValidTargetFunction(name) {
		return logger.FiberError(fiber.StatusBadRequest, "invalid function name")
	}

	return nil
}

// IsValidTargetFunction reports whether name is empty or a plain identifier
func IsValidTargetFunction(name string) bool {
	return name == "" || targetFunctionPattern.MatchString(name)
}

// GenerateCommand creates a command for running Sandbox PHP instance with required parameters
func GenerateCommand(extension *models.Extension, credentials *models.Credentials, params *models.CommandParams) (string, error) {
	// Get needed datas
	extension.Name = shellescape.StripUnsafe(extension.Name)

	if !helpers.IsLetter(extension.Name) {
		return "", logger.FiberError(fiber.StatusBadRequest, "extension names can only contains letters")
	}

	server, user, settings, err := GetParams(extension, credentials, params)
	if err != nil {
		return "", err
	}

	if err := checkAssignment(user, server, extension, liman.IsExtensionAssigned); err != nil {
		return "", err
	}

	permissions, variables, err := liman.GetPermissions(user, extension.Name)
	if err != nil {
		return "", err
	}

	extJson, err := liman.GetExtensionJSON(extension)
	if err != nil {
		return "", err
	}

	requiredList := []string{}
	if extJson["functions"] != nil {
		for _, function := range extJson["functions"].([]interface{}) {
			fn := function.(map[string]any)
			requiredList = append(requiredList, fn["name"].(string))
		}
	}

	if err := ValidateTargetFunction(params.TargetFunction); err != nil {
		return "", err
	}

	// PHP function names are case-insensitive, so permission checks must be too.
	if user.Status != 1 && !helpers.ContainsFold(permissions, params.TargetFunction) && helpers.ContainsFold(requiredList, params.TargetFunction) {
		return "", logger.FiberError(fiber.StatusForbidden, "you have no permission to do this")
	}

	if credentials.Username != "" && credentials.Key != "" {
		settings["clientUsername"] = credentials.Username
		settings["clientPassword"] = credentials.Key
	}

	licence, err := liman.GetLicence(extension)
	licenceData := ""
	if err == nil {
		licenceData = licence.Data
	}

	// Convert required datas to JSON
	serverJson, _ := json.Marshal(server)
	extensionJson, _ := json.Marshal(extension)
	settingsJson, _ := json.Marshal(settings)
	userJson, _ := json.Marshal(user)
	requestData, _ := json.Marshal(params.RequestData)
	permissionsJson, _ := json.Marshal(permissions)
	variablesJson, _ := json.Marshal(variables)

	// Construct data that needed to be used on PHP Sandbox
	extensionData := map[string]string{
		"server":          string(serverJson),
		"extension":       string(extensionJson),
		"settings":        string(settingsJson),
		"user":            string(userJson),
		"permissions":     string(permissionsJson),
		"variables":       string(variablesJson),
		"requestData":     string(requestData),
		"publicPath":      fmt.Sprintf(constants.EXTENSION_PUBLIC_PATH, params.BaseURL, extension.ID),
		"functionsPath":   fmt.Sprintf("%s/%s%s", constants.EXTENSIONS_PATH, strings.ToLower(extension.Name), constants.FUNCTIONS_FILE_PATH),
		"navigationRoute": fmt.Sprintf(constants.NAVIGATION_ROUTE, extension.ID, server.ID),
		"key_type":        credentials.Type,
		"function":        params.TargetFunction,
		"license":         licenceData,
		"token":           params.Token,
		"locale":          SafeLocale(params.Locale),
		"log_id":          params.LogID,
		"ajax":            "true",
		"apiRoute":        "/extensionRun",
	}

	if user.AuthType == "keycloak" {
		err = auth.RefreshTokenIfNecessary(user.ID)
		if err != nil {
			return "", err
		}

		token, err := auth.GetOauth2Token(user.ID)
		if err != nil {
			return "", err
		}

		extensionData["keycloak_auth"] = token.AccessToken
	}

	if user.AuthType == "oidc" {
		token, err := auth.GetOauth2Token(user.ID)
		if err != nil {
			return "", err
		}

		tokenData, err := json.Marshal(token)
		if err != nil {
			return "", err
		}

		extensionData["oauth2_token"] = string(tokenData)
	}

	secureKey, err := os.ReadFile(constants.KEYS_PATH + "/" + extension.ID)
	if err != nil {
		return "", logger.FiberError(fiber.StatusNotFound, "cannot found extension key file")
	}

	extensionDataJson, _ := json.Marshal(extensionData)
	encryptedData := aes256.Encrypt(string(extensionDataJson), string(secureKey))

	// If exist, use Liman licence system on extension runner
	soPath := "/liman/extensions/" + strings.ToLower(extension.Name) + "/liman.so"
	soCommand := ""
	if _, err := os.Stat(soPath); err == nil {
		soCommand = "-dextension=" + shellescape.Quote(soPath) + " "
	}

	// Create command
	// The sandbox is started with a clean environment so that secrets loaded
	// from core .env (JWT_SECRET, APP_KEY, DB credentials...) never reach extension code.
	command := ""
	if helpers.Env("CONTAINER_MODE", "false") != "true" {
		command = fmt.Sprintf(
			SANDBOX_ENV_PREFIX+"runuser %s -c 'timeout %s /usr/bin/php %s -d display_errors=on %s %s %s'",
			strings.Replace(extension.ID, "-", "", -1),
			helpers.Env("EXTENSION_TIMEOUT", "30"),
			soCommand,
			constants.SANDBOX_PATH,
			constants.KEYS_PATH+"/"+extension.ID,
			encryptedData,
		)
	} else {
		command = fmt.Sprintf(
			SANDBOX_ENV_PREFIX+"runuser extuser -c 'timeout %s /usr/bin/php %s -d display_errors=on %s %s %s'",
			helpers.Env("EXTENSION_TIMEOUT", "30"),
			soCommand,
			constants.SANDBOX_PATH,
			constants.KEYS_PATH+"/"+extension.ID,
			encryptedData,
		)
	}

	return command, nil
}

// Get needed parameters and return them
// checkAssignment allows non-admins to run an extension only on servers it is
// assigned to. Every extension entry point (runner, background jobs, queues,
// cron jobs, downloads) builds its command here.
func checkAssignment(
	user *models.User,
	server *models.Server,
	extension *models.Extension,
	assigned func(serverID, extensionID string) (bool, error),
) error {
	if user.Status == 1 {
		return nil
	}

	ok, err := assigned(server.ID, extension.ID)
	if err != nil {
		return fiber.NewError(fiber.StatusInternalServerError, "error while checking the extension assignment")
	}
	if !ok {
		return fiber.NewError(fiber.StatusForbidden, "this extension is not assigned to this server")
	}

	return nil
}

func GetParams(
	extension *models.Extension,
	credentials *models.Credentials,
	params *models.CommandParams,
) (*models.Server, *models.User, map[string]string, error) {
	server, err := liman.GetServer(&models.Server{ID: params.Server})
	if err != nil {
		return nil, nil, nil, err
	}

	user, err := liman.GetUser(&models.User{ID: params.User})
	if err != nil {
		return nil, nil, nil, err
	}

	settings, err := liman.GetSettings(user, server, extension)
	if err != nil {
		return nil, nil, nil, err
	}

	return server, user, settings, nil
}
