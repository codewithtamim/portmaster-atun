//go:build android

package navigator

// KeyStats returns the number of hubs on the map and how many of them have a valid
// exchange key.
func (m *Map) KeyStats() (total, valid int) {
	m.RLock()
	defer m.RUnlock()

	for _, pin := range m.all {
		total++
		if pin.Hub.SelectSignet() != nil {
			valid++
		}
	}
	return total, valid
}
