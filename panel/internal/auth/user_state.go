package auth

import "slices"

// Role 1 belonged to legacy forwarding accounts, which remain locked out.
const RoleMember = 2

type UserAuthState struct {
	ID                int64
	RoleID            int
	Status            int
	PasswordChangedAt int64
	// EndedSessions are the sign-ins somebody signed out of whose token has
	// not expired yet.
	EndedSessions []string
}

// Accepts reports whether a token of the account is still good.
func (s *UserAuthState) Accepts(c Claims) bool {
	return s != nil && s.Status == 1 && s.RoleID == c.RoleID && c.IatMs > s.PasswordChangedAt &&
		!slices.Contains(s.EndedSessions, c.SessionID())
}
