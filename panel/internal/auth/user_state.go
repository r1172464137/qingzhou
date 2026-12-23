package auth

// Role 1 belonged to legacy forwarding accounts, which remain locked out.
const RoleMember = 2

type UserAuthState struct {
	ID                int64
	RoleID            int
	Status            int
	PasswordChangedAt int64
}
