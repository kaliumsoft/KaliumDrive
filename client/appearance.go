package client

import (
	"context"
	"fmt"
	"slices"
)

// The window's choices, the default of each first.
var (
	themes   = []string{"system", "light", "dark"}
	palettes = []string{"mint", "kalium"}
)

// choice reads the setting key, one of values; the first of them when it is unset or unknown.
func choice(key string, values []string) (string, error) {
	value, _, err := getSetting(context.Background(), key)
	if err != nil || !slices.Contains(values, value) {
		return values[0], err
	}
	return value, nil
}

func setChoice(key string, values []string, value string) error {
	if !slices.Contains(values, value) {
		return fmt.Errorf("unknown %s %q", key, value)
	}
	return setSetting(context.Background(), key, value)
}

// Theme is "system", "light" or "dark".
func (Service) Theme() (string, error)     { return choice("theme", themes) }
func (Service) SetTheme(name string) error { return setChoice("theme", themes, name) }

// Palette is "mint" or "kalium".
func (Service) Palette() (string, error)     { return choice("palette", palettes) }
func (Service) SetPalette(name string) error { return setChoice("palette", palettes, name) }
