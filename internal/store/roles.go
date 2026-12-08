package store

// Access levels, for team members and API keys alike, lowest first:
//
//	view:  sees the day plan and bookings, changes nothing
//	book:  creates, changes and cancels bookings (and does the day's work:
//	       blocks, guests, attachments, emails)
//	admin: everything, incl. settings, team, API keys, backups and GDPR
const (
	RoleView  = "view"
	RoleBook  = "book"
	RoleAdmin = "admin"
)

// NormRole maps a stored or requested role to its current name: the names
// before access levels (owner/staff, read/write keys) still work. Unknown
// roles give "".
func NormRole(r string) string {
	switch r {
	case RoleAdmin, "owner":
		return RoleAdmin
	case RoleBook, "staff", "write":
		return RoleBook
	case RoleView, "read":
		return RoleView
	}
	return ""
}

// RoleLevel orders roles: 0 for none, then view < book < admin.
func RoleLevel(r string) int {
	switch NormRole(r) {
	case RoleView:
		return 1
	case RoleBook:
		return 2
	case RoleAdmin:
		return 3
	}
	return 0
}

func normKeys(ks []APIKey) []APIKey {
	for i := range ks {
		ks[i].Scope = NormRole(ks[i].Scope)
	}
	return ks
}
