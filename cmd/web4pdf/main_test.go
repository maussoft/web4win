package main

import (
	"math"
	"slices"
	"testing"
)

func TestPaginate(t *testing.T) {
	for _, c := range []struct {
		name   string
		total  float64
		forced []float64
		avoid  [][2]float64
		want   []float64
	}{
		{"one page", 80, nil, nil, []float64{0}},
		{"exact", 200, nil, nil, []float64{0, 100}},
		{"cut", 250, nil, nil, []float64{0, 100, 200}},
		{"forced", 150, []float64{30}, nil, []float64{0, 30, 130}},
		{"forced at the start and the end", 150, []float64{0, 150}, nil, []float64{0, 100}},
		{"above a line", 150, nil, [][2]float64{{90, 110}}, []float64{0, 90}},
		{"above lines that overlap", 150, nil, [][2]float64{{90, 110}, {85, 95}}, []float64{0, 85}},
		{"through what does not fit", 250, nil, [][2]float64{{50, 170}}, []float64{0, 100, 200}},
		{"through what starts the page", 250, nil, [][2]float64{{100, 210}}, []float64{0, 100, 200}},
	} {
		if got := paginate(c.total, 100, c.forced, c.avoid); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestParseLength(t *testing.T) {
	for s, want := range map[string]float64{"10mm": 28.35, "1cm": 28.35, "0.5in": 36, "36pt": 36, "48px": 36, "0": 0, "10": 28.35} {
		got, err := parseLength(s, "mm")
		if err != nil || math.Abs(got-want) > 0.01 {
			t.Errorf("%s: got %v, %v, want %v", s, got, err, want)
		}
	}
	for _, s := range []string{"", "mm", "-1mm", "1em"} {
		if _, err := parseLength(s, "mm"); err == nil {
			t.Errorf("%q is accepted", s)
		}
	}
}

func TestParsePaper(t *testing.T) {
	for s, want := range map[string][2]float64{
		"A4":            {595.28, 841.89},
		"letter":        {612, 792},
		"210x297mm":     {595.28, 841.89},
		"210mm x 297mm": {595.28, 841.89},
		"8.5x11in":      {612, 792},
		"100mmx6in":     {283.46, 432},
		"100x150":       {283.46, 425.2},
	} {
		got, err := parsePaper(s)
		if err != nil || math.Abs(got[0]-want[0]) > 0.01 || math.Abs(got[1]-want[1]) > 0.01 {
			t.Errorf("%s: got %v, %v, want %v", s, got, err, want)
		}
	}
	for _, s := range []string{"b9", "x", "10x", "0x0mm", "1x1mm", "300x300in"} {
		if _, err := parsePaper(s); err == nil {
			t.Errorf("%q is accepted", s)
		}
	}
}
