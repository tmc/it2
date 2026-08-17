package panesize

import "testing"

func TestUsable(t *testing.T) {
	tests := []struct {
		name             string
		rows, cols       int
		minRows, minCols int
		want             bool
	}{
		{"comfortable", 40, 120, DefaultMinRows, DefaultMinCols, true},
		{"exactly at the threshold", 20, 80, DefaultMinRows, DefaultMinCols, true},
		{"the undrivable pane", 1, 80, DefaultMinRows, DefaultMinCols, false},
		{"too narrow", 40, 40, DefaultMinRows, DefaultMinCols, false},
		{"too small both ways", 3, 20, DefaultMinRows, DefaultMinCols, false},
		{"rows only", 10, 40, DefaultMinRows, 0, false},
		{"columns unchecked", 40, 10, DefaultMinRows, 0, true},
		{"no thresholds", 1, 1, 0, 0, true},
		{"unknown size", 0, 0, DefaultMinRows, DefaultMinCols, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := Usable(tt.rows, tt.cols, tt.minRows, tt.minCols)
			if got != tt.want {
				t.Errorf("Usable(%d, %d, %d, %d) = %v (%s), want %v",
					tt.rows, tt.cols, tt.minRows, tt.minCols, got, reason, tt.want)
			}
			if reason == "" {
				t.Error("Usable returned no reason")
			}
		})
	}
}

func TestAfterSplit(t *testing.T) {
	tests := []struct {
		name               string
		rows, cols         int
		vertical           bool
		wantRows, wantCols int
	}{
		{"horizontal halves the rows", 41, 120, false, 20, 120},
		{"vertical halves the columns", 40, 161, true, 40, 80},
		{"a short pane splits into an unusable one", 5, 120, false, 2, 120},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, cols := AfterSplit(tt.rows, tt.cols, tt.vertical)
			if rows != tt.wantRows || cols != tt.wantCols {
				t.Errorf("AfterSplit(%d, %d, %v) = %d, %d, want %d, %d",
					tt.rows, tt.cols, tt.vertical, rows, cols, tt.wantRows, tt.wantCols)
			}
		})
	}
}
