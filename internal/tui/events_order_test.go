package tui

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestSortEventsUsesModernTimestamps(t *testing.T) {
	now := time.Now()
	legacy := corev1.Event{
		ObjectMeta:    metav1.ObjectMeta{Name: "legacy"},
		LastTimestamp: metav1.NewTime(now.Add(-10 * time.Minute)),
	}
	// events.k8s.io/v1 style: LastTimestamp empty, EventTime set.
	modern := corev1.Event{
		ObjectMeta: metav1.ObjectMeta{Name: "modern"},
		EventTime:  metav1.NewMicroTime(now.Add(-1 * time.Minute)),
	}
	series := corev1.Event{
		ObjectMeta: metav1.ObjectMeta{Name: "series"},
		EventTime:  metav1.NewMicroTime(now.Add(-time.Hour)),
		Series:     &corev1.EventSeries{Count: 7, LastObservedTime: metav1.NewMicroTime(now.Add(-5 * time.Minute))},
	}

	events := []corev1.Event{legacy, series, modern}
	sortEvents(events)

	want := []string{"modern", "series", "legacy"}
	for i, name := range want {
		if events[i].Name != name {
			t.Fatalf("position %d: want %s, got %s", i, name, events[i].Name)
		}
	}
	if age := eventAge(modern); age == "?" {
		t.Fatal("expected EventTime-only event to have an age")
	}
}

func TestEventCountFallsBackToSeries(t *testing.T) {
	cases := []struct {
		name string
		ev   corev1.Event
		want int32
	}{
		{"legacy count", corev1.Event{Count: 3}, 3},
		{"series count", corev1.Event{Series: &corev1.EventSeries{Count: 7}}, 7},
		{"single modern event", corev1.Event{}, 1},
	}
	for _, tc := range cases {
		if got := eventCount(tc.ev); got != tc.want {
			t.Errorf("%s: want %d, got %d", tc.name, tc.want, got)
		}
	}
}

func TestNewestEventsCapsToMostRecent(t *testing.T) {
	now := time.Now()
	events := make([]corev1.Event, maxEvents+100)
	for i := range events {
		// Oldest first, so the cap must come after sorting to keep the newest.
		events[i] = corev1.Event{LastTimestamp: metav1.NewTime(now.Add(time.Duration(i) * time.Second))}
	}
	newest := events[len(events)-1].LastTimestamp.Time

	got := newestEvents(events)
	if len(got) != maxEvents {
		t.Fatalf("expected %d events, got %d", maxEvents, len(got))
	}
	if !got[0].LastTimestamp.Time.Equal(newest) {
		t.Fatal("expected the newest event to be kept first")
	}
}
