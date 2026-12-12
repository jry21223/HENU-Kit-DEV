package httpapi

import "testing"

func TestConsoleUserIdentityPermissionAllowsMembershipOperators(t *testing.T) {
	for _, permission := range []string{"account.membership.write", "account.orders.read", "account.tickets.read"} {
		if !consoleAccountIdentityPermission(permission) {
			t.Errorf("identity resolution should accept %s", permission)
		}
	}
	if consoleAccountIdentityPermission("account.points.adjust") {
		t.Error("unrelated permission must remain outside the batch identity boundary")
	}
}
