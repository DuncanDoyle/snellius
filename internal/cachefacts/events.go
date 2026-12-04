package cachefacts

import (
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// MaxEvents is how many Events a snapshot keeps; the oldest go first.
const MaxEvents = 10000

// keptReasons are the Event reasons a snapshot keeps.
var keptReasons = map[string]bool{"Unhealthy": true, "BackOff": true, "Failed": true, "FailedScheduling": true, "FailedMount": true}

// EventFact is what the cache keeps of a Warning Event on a watched Pod:
// reason, counts and times. The message is never kept.
type EventFact struct {
	UID, PodUID       types.UID
	Namespace, Reason string
	Count             int32
	First, Last       time.Time
	SeriesCount       int32
	SeriesLast        time.Time
}

// Counter is the Event's count: the series count for a series, else Count, at least 1.
func Counter(ev *corev1.Event) int32 {
	n := ev.Count
	if ev.Series != nil {
		n = ev.Series.Count
	}
	return max(n, 1)
}

// Latest is the Event's most recent time.
func Latest(ev *corev1.Event) time.Time {
	t := ev.LastTimestamp.Time
	for _, c := range []time.Time{ev.EventTime.Time, ev.FirstTimestamp.Time, ev.CreationTimestamp.Time} {
		if t.IsZero() {
			t = c
		}
	}
	if ev.Series != nil && ev.Series.LastObservedTime.After(t) {
		t = ev.Series.LastObservedTime.Time
	}
	return t
}

// KeepEvent reports whether ev qualifies: a Warning on a Pod that pod reports,
// with a kept reason. The watch's server-side selector is checked again, since
// not every client applies it.
func KeepEvent(ev *corev1.Event, pod func(types.UID) bool) bool {
	return ev.Type == corev1.EventTypeWarning && ev.InvolvedObject.Kind == "Pod" && keptReasons[ev.Reason] && pod(ev.InvolvedObject.UID)
}

// KeepEvents keeps the qualifying Events of a complete list, the newest limit
// when more qualify, and reports whether the cap dropped any. It reorders items in place.
func KeepEvents(items []corev1.Event, pod func(types.UID) bool, limit int) ([]corev1.Event, bool) {
	items = slices.DeleteFunc(items, func(ev corev1.Event) bool { return !KeepEvent(&ev, pod) })
	capped := len(items) > limit
	if capped {
		slices.SortFunc(items, func(a, b corev1.Event) int { return Latest(&b).Compare(Latest(&a)) })
		items = items[:limit]
	}
	return items, capped
}

// StripEvent keeps only what EventFact and the store need; the message,
// labels, annotations and source never reach the store.
func StripEvent(o any) (any, error) {
	ev, ok := o.(*corev1.Event)
	if !ok {
		return o, nil
	}
	out := &corev1.Event{ObjectMeta: metav1.ObjectMeta{Namespace: ev.Namespace, Name: ev.Name, UID: ev.UID, ResourceVersion: ev.ResourceVersion},
		InvolvedObject: corev1.ObjectReference{UID: ev.InvolvedObject.UID}, Reason: ev.Reason, Count: ev.Count,
		FirstTimestamp: ev.FirstTimestamp, LastTimestamp: ev.LastTimestamp, EventTime: ev.EventTime}
	if ev.Series != nil {
		out.Series = &corev1.EventSeries{Count: ev.Series.Count, LastObservedTime: ev.Series.LastObservedTime}
	}
	return out, nil
}

// EventFactOf projects a stored Event.
func EventFactOf(ev *corev1.Event) EventFact {
	f := EventFact{UID: ev.UID, PodUID: ev.InvolvedObject.UID, Namespace: ev.Namespace, Reason: ev.Reason, Count: ev.Count,
		First: ev.FirstTimestamp.Time, Last: ev.LastTimestamp.Time}
	if f.First.IsZero() {
		f.First = ev.EventTime.Time
	}
	if f.Last.IsZero() {
		f.Last = ev.EventTime.Time
	}
	if ev.Series != nil {
		f.SeriesCount, f.SeriesLast = ev.Series.Count, ev.Series.LastObservedTime.Time
	}
	return f
}
