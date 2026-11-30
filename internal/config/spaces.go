package config

import (
	"reflect"
)

// spaceField is the field of s that key names, by its toml tag.
func spaceField(s *SpaceSettings, key string) (reflect.Value, bool) {
	v := reflect.ValueOf(s).Elem()
	for i := range v.NumField() {
		if v.Type().Field(i).Tag.Get("toml") == key {
			return v.Field(i), true
		}
	}
	return reflect.Value{}, false
}
