package crawl

import (
	"reflect"
	"testing"
)

func set(ids ...string) map[string]bool {
	m := map[string]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func TestReconcileMissedThenClosed(t *testing.T) {
	open := []OpenJob{{"a", 0}, {"b", 0}, {"c", 1}}
	d := Reconcile(open, set("a"), true)
	if !reflect.DeepEqual(d.Missed, map[string]int{"b": 1}) || !reflect.DeepEqual(d.Close, []string{"c"}) {
		t.Fatalf("decision = %+v", d)
	}
}

func TestReconcileIncompleteChangesNothing(t *testing.T) {
	d := Reconcile([]OpenJob{{"a", 1}}, set("x"), false)
	if len(d.Missed) != 0 || len(d.Close) != 0 {
		t.Fatalf("incomplete snapshot must not touch jobs: %+v", d)
	}
}

func TestReconcileEmptyFeedClosesNothing(t *testing.T) {
	d := Reconcile([]OpenJob{{"a", 1}, {"b", 0}}, set(), true)
	if len(d.Missed) != 0 || len(d.Close) != 0 {
		t.Fatalf("an empty feed is suspicious and must not close jobs: %+v", d)
	}
}
