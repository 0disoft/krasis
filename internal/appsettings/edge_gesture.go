package appsettings

import (
	"errors"
	"os"
)

func EdgeGesture(base, fp string) (string, error) {
	if !validGroupPeer(fp) {
		return "", errInvalidDocument
	}
	var value string
	if err := read(base, "edge-gesture-"+fp+".json", &value); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	if value != "" && value != "double" && value != "hold" {
		return "", errInvalidDocument
	}
	return value, nil
}
func SaveEdgeGesture(base, fp, value string) error {
	if !validGroupPeer(fp) || (value != "" && value != "double" && value != "hold") {
		return errInvalidDocument
	}
	lock, err := LockPreferences(base)
	if err != nil {
		return err
	}
	defer lock.Close()
	return write(base, "edge-gesture-"+fp+".json", value)
}

func validSpeed(percent int) bool { return percent >= 50 && percent <= 200 && percent%25 == 0 }
func PointerPercent(base, fp string) int {
	var percent int
	if !validGroupPeer(fp) || read(base, "pointer-speed-"+fp+".json", &percent) != nil || !validSpeed(percent) {
		return 100
	}
	return percent
}
func SavePointerPercent(base, fp string, percent int) error {
	if !validGroupPeer(fp) || !validSpeed(percent) {
		return errInvalidDocument
	}
	lock, err := LockPreferences(base)
	if err != nil {
		return err
	}
	defer lock.Close()
	return write(base, "pointer-speed-"+fp+".json", percent)
}
