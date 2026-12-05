package download

import (
	"testing"

	"github.com/L33kr/dwmng/internal/model"
)

func TestMatchesSelector(t *testing.T) {
	tests := []struct {
		value, selector string
		want bool
	}{
		{"1", "1-3", true},
		{"3", "1-3", true},
		{"4", "1-3", false},
		{"12", "1-10,12", true},
		{"20.5", "20.5,30", true},
		{"2", "-2", true},
		{"", "1-3", false},
	}
	for _, test := range tests {
		if got := matchesSelector(test.value, test.selector); got != test.want {
			t.Errorf("matchesSelector(%q,%q) = %v; want %v", test.value, test.selector, got, test.want)
		}
	}
}

func TestMakeVolumeUnits(t *testing.T) {
	chapters := []model.Chapter{
		{Volume: "2", Number: "1"},
		{Volume: "1", Number: "2"},
		{Volume: "1", Number: "1"},
		{Volume: "", Number: "9"},
	}
	sortChapters(chapters)
	units := makeUnits(chapters, "volume")
	if len(units) != 3 {
		t.Fatalf("got %d units, want 3", len(units))
	}
	if units[0].stem != "Vol.01" || units[1].stem != "Vol.02" || units[2].stem != "Без тома" {
		t.Fatalf("unexpected volume order: %#v", []string{units[0].stem, units[1].stem, units[2].stem})
	}
}
