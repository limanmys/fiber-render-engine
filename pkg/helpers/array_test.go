package helpers

import "testing"

func TestContainsFold(t *testing.T) {
	items := []string{"deleteUser", "resetPassword"}
	for _, s := range []string{"deleteUser", "DeleteUser", "deleteuser", "RESETPASSWORD"} {
		if !ContainsFold(items, s) {
			t.Errorf("ContainsFold(%q) = false, want true", s)
		}
	}
	if ContainsFold(items, "deleteUsers") {
		t.Error("ContainsFold(deleteUsers) = true, want false")
	}
	if Contains(items, "DeleteUser") {
		t.Error("Contains must stay case-sensitive")
	}
}
