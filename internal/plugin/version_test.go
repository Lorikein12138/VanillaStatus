package plugin

import (
	"testing"

	"github.com/komari-monitor/komari/utils"
)

func TestCheckKomariVersion(t *testing.T) {
	tests := []struct {
		constraint string
		wantErr    bool
	}{
		{"", false},
		{utils.KomariBaselineVersion, false},
		{"v" + utils.KomariBaselineVersion, false},
		{">=" + utils.KomariBaselineVersion, false},
		{">" + utils.KomariBaselineVersion, true},
		{"<" + utils.KomariBaselineVersion, true},
		{"<=" + utils.KomariBaselineVersion, false},
		{">=99.0.0", true},
		{"0.1", true},
		{">=1", false},
		{"1.2.3.4", true},
		{"abc", true},
		{">", true},
	}
	for _, tt := range tests {
		err := CheckKomariVersion(tt.constraint)
		if (err != nil) != tt.wantErr {
			t.Errorf("CheckKomariVersion(%q) error = %v, wantErr %v", tt.constraint, err, tt.wantErr)
		}
	}
}
