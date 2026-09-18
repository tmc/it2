package formatting

import (
	"testing"

	pb "github.com/tmc/it2/proto"
	"google.golang.org/protobuf/proto"
)

func TestStyleToANSI(t *testing.T) {
	rgb := func(r, g, b uint32) *pb.RGBColor {
		return &pb.RGBColor{Red: proto.Uint32(r), Green: proto.Uint32(g), Blue: proto.Uint32(b)}
	}

	tests := []struct {
		name  string
		style *pb.CellStyle
		want  string
	}{
		{"nil", nil, ""},
		{"empty", &pb.CellStyle{}, ""},
		{
			"fg standard",
			&pb.CellStyle{FgColor: &pb.CellStyle_FgStandard{FgStandard: 4}},
			"\033[34m",
		},
		{
			"fg bright",
			&pb.CellStyle{FgColor: &pb.CellStyle_FgStandard{FgStandard: 12}},
			"\033[94m",
		},
		{
			"fg 256",
			&pb.CellStyle{FgColor: &pb.CellStyle_FgStandard{FgStandard: 208}},
			"\033[38;5;208m",
		},
		{
			// iTerm2 reports components as 0-255; they must not be rescaled.
			"fg rgb",
			&pb.CellStyle{FgColor: &pb.CellStyle_FgRgb{FgRgb: rgb(166, 116, 80)}},
			"\033[38;2;166;116;80m",
		},
		{
			"bg rgb",
			&pb.CellStyle{BgColor: &pb.CellStyle_BgRgb{BgRgb: rgb(177, 185, 249)}},
			"\033[48;2;177;185;249m",
		},
		{
			"rgb clamped",
			&pb.CellStyle{FgColor: &pb.CellStyle_FgRgb{FgRgb: rgb(300, 0, 65535)}},
			"\033[38;2;255;0;255m",
		},
		{
			"attributes",
			&pb.CellStyle{Bold: proto.Bool(true), Italic: proto.Bool(true), Underline: proto.Bool(true)},
			"\033[1;3;4m",
		},
		{
			"fg and bg and bold",
			&pb.CellStyle{
				FgColor: &pb.CellStyle_FgRgb{FgRgb: rgb(1, 2, 3)},
				BgColor: &pb.CellStyle_BgStandard{BgStandard: 1},
				Bold:    proto.Bool(true),
			},
			"\033[38;2;1;2;3;41;1m",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := styleToANSI(tt.style); got != tt.want {
				t.Errorf("styleToANSI() = %q, want %q", got, tt.want)
			}
		})
	}
}
