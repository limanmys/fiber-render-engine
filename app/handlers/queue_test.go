package handlers

import "testing"

func TestBindQueueUserUsesAuthenticatedIdentity(t *testing.T) {
	data := map[string]interface{}{}

	if err := bindQueueUser(data, "authenticated-user"); err != nil {
		t.Fatalf("bindQueueUser returned an error: %v", err)
	}
	if data["user_id"] != "authenticated-user" {
		t.Fatalf("expected authenticated user id, got %#v", data["user_id"])
	}
}

func TestBindQueueUserRejectsDifferentSuppliedIdentity(t *testing.T) {
	data := map[string]interface{}{"user_id": "other-user"}

	if err := bindQueueUser(data, "authenticated-user"); err == nil {
		t.Fatal("expected mismatched queue user to be rejected")
	}
	if data["user_id"] != "other-user" {
		t.Fatalf("mismatched identity must not be rewritten before rejection")
	}
}

func TestBindQueueUserPreservesMatchingIdentity(t *testing.T) {
	data := map[string]interface{}{"user_id": "authenticated-user"}

	if err := bindQueueUser(data, "authenticated-user"); err != nil {
		t.Fatalf("matching queue user was rejected: %v", err)
	}
}

func TestValidateQueueDataRejectsMalformedJobs(t *testing.T) {
	valid := func() map[string]interface{} {
		return map[string]interface{}{
			"server_id":    "1d1e3c6a-7f53-4c47-9f0a-0d3b1b2c4e5f",
			"extension_id": "2e2f4d7b-8a64-4d58-8a1b-1e4c2c3d5f60",
			"target":       "report",
			"payload":      "{}",
		}
	}
	if field, err := validateQueueData(valid()); err != nil {
		t.Fatalf("valid job rejected on %s: %v", field, err)
	}

	for _, tc := range []struct {
		field string
		value interface{}
	}{
		{"server_id", nil},
		{"server_id", 42},
		{"server_id", "not-a-uuid"},
		{"extension_id", nil},
		{"target", nil},
		{"payload", map[string]interface{}{}},
	} {
		data := valid()
		data[tc.field] = tc.value
		if field, err := validateQueueData(data); err == nil || field != tc.field {
			t.Fatalf("validateQueueData(%s=%#v) = %q, %v; want error on %s", tc.field, tc.value, field, err, tc.field)
		}
	}
}
