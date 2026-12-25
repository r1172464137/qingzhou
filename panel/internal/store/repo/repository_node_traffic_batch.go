package repo

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go-backend/internal/store/model"
	"sort"
	"time"

	"gorm.io/gorm/clause"
)

// SaveNodeMetricBatch keeps samples, counter baselines and history increments
// atomic. Retrying an uncertain commit cannot add the same bytes twice.
func (r *Repository) SaveNodeMetricBatch(stream string, sequence int64, samples []*model.NodeMetric) error {
	data, err := json.Marshal(samples)
	if err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	_, err = r.ApplyTrafficBatch("node-history:"+stream, sequence, digest, func(tx *Repository) error {
		byNode := map[int64][]*model.NodeMetric{}
		for _, sample := range samples {
			if sample.NodeID > 0 && sample.NetInBytes >= 0 && sample.NetOutBytes >= 0 {
				byNode[sample.NodeID] = append(byNode[sample.NodeID], sample)
			}
		}
		ids := make([]int64, 0, len(byNode))
		for id := range byNode {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			baseline := model.NodeTrafficBaseline{NodeID: id}
			if err := tx.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&baseline).Error; err != nil {
				return err
			}
			if err := tx.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&baseline, "node_id = ?", id).Error; err != nil {
				return err
			}
			if baseline.Timestamp == 0 {
				// Upgrade from the old in-memory accumulator using its last
				// successfully saved raw sample, when one is available.
				latest, err := tx.GetLatestNodeMetric(id)
				if err != nil {
					return err
				}
				if latest != nil && latest.NetInBytes >= 0 && latest.NetOutBytes >= 0 {
					baseline.InBytes, baseline.OutBytes, baseline.Uptime, baseline.Timestamp = latest.NetInBytes, latest.NetOutBytes, latest.Uptime, latest.Timestamp
				}
			}
			traffic := map[int64][2]int64{}
			for _, sample := range byNode[id] {
				if sample.Timestamp < baseline.Timestamp {
					continue
				}
				if baseline.Timestamp > 0 {
					in, out := max(sample.NetInBytes-baseline.InBytes, 0), max(sample.NetOutBytes-baseline.OutBytes, 0)
					if sample.Uptime > 0 && sample.Uptime < baseline.Uptime {
						if !startedSince(&baseline, sample) {
							continue // a late report; the newer one has counted it
						}
						in, out = sample.NetInBytes, sample.NetOutBytes
					}
					hour := sample.Timestamp - sample.Timestamp%int64(15*time.Minute/time.Millisecond)
					total := traffic[hour]
					total[0] += in
					total[1] += out
					traffic[hour] = total
				}
				baseline.InBytes, baseline.OutBytes, baseline.Uptime, baseline.Timestamp = sample.NetInBytes, sample.NetOutBytes, sample.Uptime, sample.Timestamp
			}
			rows := make([]model.NodeTraffic, 0, len(traffic))
			for hour, total := range traffic {
				rows = append(rows, model.NodeTraffic{NodeID: id, Hour: hour, BucketMinutes: 15, InBytes: total[0], OutBytes: total[1]})
			}
			if err := tx.AddNodeTraffic(rows); err != nil {
				return err
			}
			if err := tx.db.Save(&baseline).Error; err != nil {
				return err
			}
		}
		// GORM assigns IDs even when a transaction later rolls back. Keep the
		// pending input immutable so its digest remains stable on retries.
		copies := make([]*model.NodeMetric, len(samples))
		for i, sample := range samples {
			copy := *sample
			copy.ID = 0
			copies[i] = &copy
		}
		return tx.InsertNodeMetricBatch(copies)
	})
	return err
}

// startedSince tells a machine that restarted, and counts from zero again,
// from a report that was overtaken by a newer one: up for months, it cannot
// have started since the last report. Getting this wrong adds everything the
// machine has carried since its start. A reading that falls while the uptime
// goes on is no restart either: an interface has gone, such as a tunnel's.
func startedSince(last *model.NodeTrafficBaseline, sample *model.NodeMetric) bool {
	return time.Duration(sample.Uptime)*time.Second <= time.Duration(sample.Timestamp-last.Timestamp)*time.Millisecond+5*time.Minute
}
