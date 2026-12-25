package model

// EndedSession is a sign-in somebody signed out of. Its token would be good
// until ExpiresAt, in seconds as in the token.
type EndedSession struct {
	ID        string `gorm:"primaryKey;type:varchar(64)"`
	UserID    int64  `gorm:"column:user_id;not null;index"`
	ExpiresAt int64  `gorm:"column:expires_at;not null"`
}

func (EndedSession) TableName() string { return "ended_session" }
