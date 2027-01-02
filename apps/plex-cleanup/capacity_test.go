package main

import (
	"chopra/plex-cleanup/internal/plex"
	"chopra/plex-cleanup/internal/plexauth"
	"testing"
)

func TestStorageSegments(t *testing.T) {
	items := []plex.Item{
		{Key: "1", Type: "episode", SeriesKey: "10", PartSizes: map[string]int64{"shared": 50}},
		{Key: "2", Type: "episode", SeriesKey: "10", PartSizes: map[string]int64{"shared": 50, "extra": 20}},
		{Key: "3", Type: "movie", PartSizes: map[string]int64{"movie": 30}},
	}
	q := &removalDisk{Jobs: map[string]*removalJob{}}
	for _, j := range []struct{ id, status, section string }{{"1", "awaiting_review", "4"}, {"2", "cancelled", "4"}, {"2", "pending", "9"}, {"3", "pending", "4"}} {
		q.Jobs[j.id+j.status] = &removalJob{Job: Job{IDs: []string{j.id}, Status: j.status}, Sections: []string{j.section}}
	}
	d := diskUsage{}
	d.classify(plexauth.Identity{Sections: []string{"4"}}, items, map[string][]Person{"10": {{Name: "A"}}}, q)
	if !d.MarksKnown || d.Saved != 20 || d.Requested != 80 || d.Overlap != 50 {
		t.Fatalf("%+v", d)
	}
}
