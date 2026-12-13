package auth

// Role is stored in users.role. Studio (fandub) roles are separate, per studio.
type Role string

const (
	RoleUser      Role = "user"
	RoleUploader  Role = "uploader"  // episodes only
	RoleModerator Role = "moderator" // comments, bans, reports
	RoleAdmin     Role = "admin"     // catalog, users, economy config
	RoleOwner     Role = "owner"     // everything, money included
)

var rank = map[Role]int{RoleUser: 0, RoleUploader: 1, RoleModerator: 2, RoleAdmin: 3, RoleOwner: 4}

// Valid reports whether r is a known role.
func (r Role) Valid() bool { _, ok := rank[r]; return ok }

// AtLeast reports whether r is min or higher in the chain
// user < uploader < moderator < admin < owner.
// Uploader and moderator are different jobs; use the Can* helpers for those.
func (r Role) AtLeast(min Role) bool {
	a, ok := rank[r]
	b, ok2 := rank[min]
	return ok && ok2 && a >= b
}

func (r Role) IsStaff() bool          { return r != RoleUser && r.Valid() }
func (r Role) CanUpload() bool        { return r == RoleUploader || r.AtLeast(RoleAdmin) }
func (r Role) CanModerate() bool      { return r == RoleModerator || r.AtLeast(RoleAdmin) }
func (r Role) CanManageCatalog() bool { return r.AtLeast(RoleAdmin) }
func (r Role) CanEditEconomy() bool   { return r.AtLeast(RoleAdmin) }
func (r Role) CanManageMoney() bool   { return r == RoleOwner }
func (r Role) CanAssignRoles() bool   { return r == RoleOwner }
