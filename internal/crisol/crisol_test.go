package crisol

import "testing"

func TestCheckVersion(t *testing.T) {
	for v, ok := range map[string]bool{
		"0.1.0":      false,
		"0.0.9":      false,
		"0.1.1":      true,
		"0.1.2":      true,
		"0.1.10":     true,
		"0.2.0-rc.1": true,
		"1.0.0":      true,
		"dev":        true,
	} {
		if err := CheckVersion(v); (err == nil) != ok {
			t.Errorf("CheckVersion(%q) = %v, want ok %v", v, err, ok)
		}
	}
}
