package model

// PeerShareTraffic is what a rule of another panel has carried on a shared
// server, for that panel to show. It names its services itself. The totals only
// grow, from CreatedTime on.
type PeerShareTraffic struct {
	ID      int64  `gorm:"primaryKey;autoIncrement"`
	ShareID int64  `gorm:"column:share_id;not null;uniqueIndex:idx_peer_share_traffic_service"`
	Service string `gorm:"type:varchar(191);not null;uniqueIndex:idx_peer_share_traffic_service"`
	InFlow  int64  `gorm:"column:in_flow;not null;default:0"`
	OutFlow int64  `gorm:"column:out_flow;not null;default:0"`

	CreatedTime int64 `gorm:"column:created_time;not null"`
}

func (PeerShareTraffic) TableName() string { return "peer_share_traffic" }
