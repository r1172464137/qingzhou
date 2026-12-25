package repo

import (
	"go-backend/internal/store/model"

	"gorm.io/gorm/clause"
)

func (r *Repository) lockCounterStream(nodeID int64, source string) (*model.CounterStream, error) {
	row := model.CounterStream{NodeID: nodeID, Source: source}
	if err := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return nil, err
	}
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("node_id = ? AND source = ?", nodeID, source).First(&row).Error
	return &row, err
}

// Reserve before issuing the RPC, so late replies cannot overtake a newer
// accepted request. Database sequencing also covers multiple panel instances.
func (r *Repository) NextCounterSnapshot(nodeID int64, source string) (int64, error) {
	var sequence int64
	err := r.Transaction(func(tx *Repository) error {
		row, err := tx.lockCounterStream(nodeID, source)
		if err != nil {
			return err
		}
		sequence = row.Issued + 1
		return tx.db.Model(row).Update("issued", sequence).Error
	})
	return sequence, err
}

// HasKernelReport: this panel has had the counters of the server's kernels.
func (r *Repository) HasKernelReport(nodeID int64) (bool, error) {
	var reports int64
	err := r.db.Model(&model.CounterStream{}).Where("node_id = ? AND source = ? AND applied > 0", nodeID, "kernel").Count(&reports).Error
	return reports > 0, err
}

// StartCounters runs before the first kernel report of a server is applied and
// takes what its counters hold as the starting point: they have run on since
// before the server belonged to this panel, for members and nodes of another
// panel or of the server's previous entry here. Readings that came with a
// backup stay, and the report continues them.
func (r *Repository) StartCounters(nodeID int64, epoch string, users []SubscriptionCounterSample, inbounds []InboundCounterSample, now int64) error {
	if known, err := r.HasKernelReport(nodeID); err != nil || known {
		return err
	}
	subscriptions := make([]model.SubscriptionCounter, 0, len(users))
	for _, s := range users {
		subscriptions = append(subscriptions, model.SubscriptionCounter{
			NodeID: nodeID, SubscriptionID: s.SubscriptionID, Direction: s.Direction, Epoch: epoch, Bytes: s.Bytes, UpdatedTime: now,
		})
	}
	nodes := make([]model.NodeInboundCounter, 0, len(inbounds))
	for _, s := range inbounds {
		nodes = append(nodes, model.NodeInboundCounter{
			InboundID: s.InboundID, Protocol: s.Protocol, Direction: s.Direction, Epoch: epoch, Bytes: s.Bytes, UpdatedTime: now,
		})
	}
	if len(subscriptions) > 0 {
		if err := r.db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(subscriptions, 100).Error; err != nil {
			return err
		}
	}
	if len(nodes) > 0 {
		return r.db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(nodes, 100).Error
	}
	return nil
}

func (r *Repository) ApplyCounterSnapshot(nodeID int64, source string, sequence int64, epoch string, apply func(*Repository) error) (bool, error) {
	applied := false
	err := r.Transaction(func(tx *Repository) error {
		row, err := tx.lockCounterStream(nodeID, source)
		if err != nil {
			return err
		}
		if sequence <= row.Applied || sequence > row.Issued {
			return nil
		}
		if epoch != "" && epoch != row.Epoch {
			var count int64
			if err := tx.db.Model(&model.CounterEpoch{}).Where("node_id = ? AND source = ? AND epoch = ?", nodeID, source, epoch).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return nil
			} // A retired generation must never become current again.
			if row.Epoch != "" {
				if err := tx.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.CounterEpoch{NodeID: nodeID, Source: source, Epoch: row.Epoch}).Error; err != nil {
					return err
				}
			}
		}
		if err := apply(tx); err != nil {
			return err
		}
		fields := map[string]any{"applied": sequence}
		if epoch != "" { // A report without counters has none.
			fields["epoch"] = epoch
		}
		if err := tx.db.Model(row).Updates(fields).Error; err != nil {
			return err
		}
		applied = true
		return nil
	})
	return applied && err == nil, err
}
