package store

import "testing"

func TestNormRole(t *testing.T) {
	for in, want := range map[string]string{
		"admin": RoleAdmin, "owner": RoleAdmin, "book": RoleBook, "staff": RoleBook, "write": RoleBook,
		"view": RoleView, "read": RoleView, "": "", "viewer": "", "Admin": "", "root": "",
	} {
		if got := NormRole(in); got != want {
			t.Errorf("NormRole(%q) = %q, want %q", in, got, want)
		}
	}
	if !(RoleLevel("read") < RoleLevel("staff") && RoleLevel("staff") < RoleLevel("owner") && RoleLevel("x") == 0) {
		t.Error("levels out of order")
	}
	ms := []APIKey{{Scope: "write"}, {Scope: "read"}}
	if normKeys(ms); ms[0].Scope != RoleBook || ms[1].Scope != RoleView {
		t.Errorf("normKeys: %+v", ms)
	}
}
