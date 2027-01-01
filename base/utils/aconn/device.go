package aconn

import (
	"encoding/json"
	"sync"
)

// DeviceState describes the active network and the lock state of an Android device.
type DeviceState struct {
	Wifi      bool   `json:"wifi"`
	Cellular  bool   `json:"cellular"`
	Locked    bool   `json:"locked"`
	Captive   bool   `json:"captive"`
	PortalURL string `json:"portalUrl"`
	Metered   bool   `json:"metered"`
}

var (
	deviceStateMu sync.RWMutex
	deviceState   DeviceState
)

// UpdateDeviceStateJSON sets the device state from a JSON encoded DeviceState.
func UpdateDeviceStateJSON(jsonStr string) error {
	var next DeviceState
	if jsonStr != "" {
		err := json.Unmarshal([]byte(jsonStr), &next)
		if err != nil {
			return err
		}
	}
	deviceStateMu.Lock()
	changed := deviceState != next
	deviceState = next
	deviceStateMu.Unlock()
	if changed {
		notifyDeviceStateChange()
	}
	return nil
}

// CurrentDeviceState returns the last reported device state.
func CurrentDeviceState() DeviceState {
	deviceStateMu.RLock()
	defer deviceStateMu.RUnlock()
	return deviceState
}
