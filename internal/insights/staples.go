package insights

import (
	"time"

	"github.com/karatekaneen/shoppr/internal/store"
)

// dueFactor makes a staple due a little before its average interval has
// passed, so that it is on the list before it runs out.
const dueFactor = 0.85

// DueStaples returns the ids of staples that are probably running low: they
// have been bought at least twice and more time has passed since the last
// purchase than they usually last.
func DueStaples(staples []store.Staple, stats []store.ItemStat, now time.Time) map[int64]bool {
	byName := make(map[string]store.ItemStat, len(stats))
	for _, st := range stats {
		byName[store.NormalizeName(st.Name)] = st
	}
	due := map[int64]bool{}
	for _, staple := range staples {
		st, ok := byName[store.NormalizeName(staple.Name)]
		if !ok || st.Count < 2 || st.AvgInterval <= 0 {
			continue
		}
		threshold := time.Duration(float64(st.AvgInterval) * dueFactor)
		if now.Sub(st.LastBought) >= threshold {
			due[staple.ID] = true
		}
	}
	return due
}
