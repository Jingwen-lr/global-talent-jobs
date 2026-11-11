package crawl

import "sort"

const closeAfterMisses = 2

type OpenJob struct {
	ExternalID string
	Missed     int
}

// Decision lists jobs whose missed counter rises and jobs to close.
type Decision struct {
	Missed map[string]int
	Close  []string
}

// Reconcile compares currently-open jobs with a fresh fetch. Jobs present in
// the fetch are handled by the upsert (which resets them to open/0 misses).
// Only complete, non-empty snapshots can count a miss; a job closes after
// closeAfterMisses consecutive misses.
func Reconcile(open []OpenJob, fetched map[string]bool, complete bool) Decision {
	d := Decision{Missed: map[string]int{}}
	if !complete || len(fetched) == 0 {
		return d
	}
	for _, o := range open {
		if fetched[o.ExternalID] {
			continue
		}
		if m := o.Missed + 1; m >= closeAfterMisses {
			d.Close = append(d.Close, o.ExternalID)
		} else {
			d.Missed[o.ExternalID] = m
		}
	}
	sort.Strings(d.Close)
	return d
}
