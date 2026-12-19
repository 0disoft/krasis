package filetransfer

import (
	"slices"
	"time"
)

const MaxRecipients = 4

// A destination has its own manifest and job IDs. Only the selected
// destination can own the existing send checkpoint.
type Destination[T any] struct {
	ID    string `json:"id"`
	Peer  string `json:"peer"`
	Items []T    `json:"items"`
}

func Next[T any](items []T, pending func(T) bool) int {
	return slices.IndexFunc(items, pending)
}

func NextDestination[T any](others []Destination[T], pending func(T) bool) int {
	return slices.IndexFunc(others, func(d Destination[T]) bool { return Next(d.Items, pending) >= 0 })
}

// Wait is scoped to a single manifest. Time spent waiting for a peer before
// publication must never expire the active transfer's resume checkpoint.
type Wait struct {
	id    string
	since time.Time
}

func (w *Wait) Elapsed(id string, now time.Time, limit time.Duration) bool {
	if w.id != id || now.Before(w.since) {
		*w = Wait{id, now}
	}
	return now.Sub(w.since) >= limit
}
