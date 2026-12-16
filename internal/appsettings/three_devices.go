package appsettings

import (
	"errors"
	"os"
)

const threeDevicesName = "three-device-layout.json"

type ThreeDeviceLayout struct {
	Third  string `json:"third,omitempty"`
	First  string `json:"first,omitempty"`
	Second string `json:"second,omitempty"`
}

func (layout ThreeDeviceLayout) Enabled() bool { return layout != (ThreeDeviceLayout{}) }

func (layout ThreeDeviceLayout) Valid() bool {
	return !layout.Enabled() || validGroupPeer(layout.First) && validGroupPeer(layout.Second) && layout.First != layout.Second && (layout.Third == "" || validGroupPeer(layout.Third) && layout.Third != layout.First && layout.Third != layout.Second)
}

func LoadThreeDeviceLayout(base string) (ThreeDeviceLayout, error) {
	var result ThreeDeviceLayout
	if err := read(base, threeDevicesName, &result); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ThreeDeviceLayout{}, err
	}
	if !result.Valid() {
		return ThreeDeviceLayout{}, errInvalidDocument
	}
	return result, nil
}

func SaveThreeDeviceLayout(base string, layout ThreeDeviceLayout) error {
	if !layout.Valid() {
		return errInvalidDocument
	}
	lock, err := LockPreferences(base)
	if err != nil {
		return err
	}
	defer lock.Close()
	return write(base, threeDevicesName, layout)
}
