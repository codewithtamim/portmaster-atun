//go:build android

package utils

import "reflect"

// IsNilCallback returns whether v is nil or an interface that holds a nil pointer.
func IsNilCallback(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	return rv.Kind() == reflect.Ptr && rv.IsNil()
}
