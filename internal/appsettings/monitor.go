package appsettings

import (
	"errors"
	"os"

	"github.com/0disoft/krasis/internal/control"
)

const monitorFile = "monitor-boundaries.json"

// One local position for each saved edge. No hardware identifiers are stored.
type monitorSettings struct {
	Version int                                       `json:"version"`
	Slots   map[control.ScreenEdge]control.ScreenEdge `json:"slots"`
}

func monitorChoices(base string) (monitorSettings, error) {
	var doc monitorSettings
	if err := read(base, monitorFile, &doc); errors.Is(err, os.ErrNotExist) {
		return monitorSettings{1, make(map[control.ScreenEdge]control.ScreenEdge)}, nil
	} else if err != nil {
		return monitorSettings{}, err
	}
	if doc.Version != 1 || doc.Slots == nil {
		return monitorSettings{}, errInvalidDocument
	}
	for edge, slot := range doc.Slots {
		if !validSlot(edge, slot) || slot == "" {
			return monitorSettings{}, errInvalidDocument
		}
	}
	return doc, nil
}

func validSlot(edge, slot control.ScreenEdge) bool {
	return edge.Valid() && (slot == "" || slot.Valid() && (edge.Vertical() != slot.Vertical() || slot == edge))
}

func MonitorSlot(base string, edge control.ScreenEdge) (control.ScreenEdge, error) {
	if !edge.Valid() {
		return "", errInvalidDocument
	}
	doc, err := monitorChoices(base)
	return doc.Slots[edge], err
}

func SetMonitorSlot(base string, edge, slot control.ScreenEdge) error {
	if !validSlot(edge, slot) {
		return errInvalidDocument
	}
	lock, err := LockPreferences(base)
	if err != nil {
		return err
	}
	defer lock.Close()
	doc, err := monitorChoices(base)
	if err != nil {
		return err
	}
	if slot == "" {
		delete(doc.Slots, edge)
	} else {
		doc.Slots[edge] = slot
	}
	return write(base, monitorFile, doc)
}
