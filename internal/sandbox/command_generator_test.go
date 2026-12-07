package sandbox

import (
	"strings"
	"testing"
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
