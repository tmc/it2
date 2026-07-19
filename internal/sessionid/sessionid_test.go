package sessionid

import "testing"

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"environment form", "w1t0p1:51CE9FA9-C787-4075-892A-1D88EDEB00B7", "51CE9FA9-C787-4075-892A-1D88EDEB00B7"},
		{"bare UUID", "51CE9FA9-C787-4075-892A-1D88EDEB00B7", "51CE9FA9-C787-4075-892A-1D88EDEB00B7"},
		{"multi-digit pane", "w10t20p30:ABCD", "ABCD"},
		{"multiple colons", "prefix:middle:ABCD", "ABCD"},
		{"plain", "plain", "plain"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Normalize(tt.in); got != tt.want {
				t.Errorf("Normalize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
