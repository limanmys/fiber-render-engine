package sandbox

import (
	"errors"
	"strings"
	"testing"

	"github.com/limanmys/render-engine/app/models"
)

func TestIsValidTargetFunction(t *testing.T) {
	valid := []string{"", "index", "getUsers", "_private", "apiProxy", "runTask", "func_2"}
	for _, name := range valid {
		if !IsValidTargetFunction(name) {
			t.Errorf("IsValidTargetFunction(%q) = false, want true", name)
		}
	}

	invalid := []string{"2fn", "App\\Foo::bar", "foo bar", "foo;id", "foo()", "../x", "a-b", "phpinfo\n"}
	for _, name := range invalid {
		if IsValidTargetFunction(name) {
			t.Errorf("IsValidTargetFunction(%q) = true, want false", name)
		}
	}
}

func TestSandboxEnvPrefixClearsEnvironment(t *testing.T) {
	if !strings.HasPrefix(SANDBOX_ENV_PREFIX, "env -i ") {
		t.Fatalf("SANDBOX_ENV_PREFIX must start with env -i, got %q", SANDBOX_ENV_PREFIX)
	}
	for _, secret := range []string{"JWT_SECRET", "APP_KEY", "DB_PASS"} {
		if strings.Contains(SANDBOX_ENV_PREFIX, secret) {
			t.Fatalf("SANDBOX_ENV_PREFIX must not pass %s", secret)
		}
	}
}

func TestSafeLocale(t *testing.T) {
	t.Setenv("APP_LANG", "tr")
	for _, ok := range []string{"tr", "en", "de", "en_US", "pt-BR"} {
		if got := SafeLocale(ok); got != ok {
			t.Errorf("SafeLocale(%q) = %q, want unchanged", ok, got)
		}
	}
	for _, bad := range []string{"", "../../etc/x", "tr/../../x", "en.json", "t", "tr\x00", "a b", "/tmp/x"} {
		if got := SafeLocale(bad); got != "tr" {
			t.Errorf("SafeLocale(%q) = %q, want default tr", bad, got)
		}
	}
	t.Setenv("APP_LANG", "../evil")
	if got := SafeLocale("../x"); got != "tr" {
		t.Errorf("SafeLocale with bad APP_LANG = %q, want tr", got)
	}
}

func TestCheckAssignment(t *testing.T) {
	server := &models.Server{ID: "server"}
	extension := &models.Extension{ID: "extension"}

	tests := []struct {
		name    string
		status  int
		result  bool
		err     error
		wantErr bool
	}{
		{"assigned", 0, true, nil, false},
		{"not assigned", 0, false, nil, true},
		{"lookup error", 0, false, errors.New("db down"), true},
		{"admin not assigned", 1, false, nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			lookup := func(serverID, extensionID string) (bool, error) {
				called = true
				if serverID != "server" || extensionID != "extension" {
					t.Fatalf("lookup(%q, %q), want server and extension ids", serverID, extensionID)
				}
				return tt.result, tt.err
			}

			err := checkAssignment(&models.User{Status: tt.status}, server, extension, lookup)
			if (err != nil) != tt.wantErr {
				t.Fatalf("checkAssignment() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.status == 1 && called {
				t.Fatal("admins must not need an assignment lookup")
			}
		})
	}
}
