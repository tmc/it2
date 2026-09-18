package formatting

import (
	"fmt"
	"strings"

	pb "github.com/tmc/it2/proto"
)

// ExpandLineText reconstructs the screen-visible text from a LineContents.
//
// iTerm2's API encodes line text in two ways that need handling:
//  1. NUL bytes (\x00) represent empty/space cells in the text field.
//  2. When code_points_per_cell is present, entries with num_code_points=0
//     indicate uninitialized cells that have no characters in the text string
//     and need spaces reinserted.
func ExpandLineText(line *pb.LineContents) string {
	text := line.GetText()
	cppc := line.GetCodePointsPerCell()

	if len(cppc) == 0 {
		// No cell mapping — just replace NUL bytes with spaces.
		return strings.ReplaceAll(text, "\x00", " ")
	}

	runes := []rune(text)
	var out strings.Builder
	ri := 0 // index into runes
	for _, cp := range cppc {
		n := int(cp.GetNumCodePoints())
		repeats := int(cp.GetRepeats())
		if repeats == 0 {
			repeats = 1
		}
		for i := 0; i < repeats; i++ {
			if n == 0 {
				out.WriteByte(' ')
			} else {
				for j := 0; j < n && ri < len(runes); j++ {
					r := runes[ri]
					if r == 0 {
						r = ' '
					}
					out.WriteRune(r)
					ri++
				}
			}
		}
	}
	for ri < len(runes) {
		r := runes[ri]
		if r == 0 {
			r = ' '
		}
		out.WriteRune(r)
		ri++
	}
	return out.String()
}

// stripTrailingEmptyLines removes empty lines from the end of the buffer contents.
// This is useful for TUI applications where trailing blank lines clutter the output.
func stripTrailingEmptyLines(contents []*pb.LineContents) []*pb.LineContents {
	// Find the last non-empty line
	lastNonEmpty := len(contents) - 1
	for lastNonEmpty >= 0 {
		text := contents[lastNonEmpty].GetText()
		if strings.TrimSpace(text) != "" {
			break
		}
		lastNonEmpty--
	}

	// Return slice up to and including the last non-empty line
	if lastNonEmpty < 0 {
		return nil // All lines were empty
	}
	return contents[:lastNonEmpty+1]
}

// FormatBuffer formats buffer contents.
func (f *Formatter) FormatBuffer(resp *pb.GetBufferResponse) error {
	if resp == nil {
		fmt.Println("(no response)")
		return nil
	}

	if resp.GetStatus() != pb.GetBufferResponse_OK {
		fmt.Printf("Error: %v\n", resp.GetStatus())
		return nil
	}

	contents := resp.GetContents()
	if len(contents) == 0 {
		fmt.Println("(buffer is empty)")
		return nil
	}

	// Strip trailing empty lines unless includeEmptyLines is set
	linesToPrint := contents
	if !f.includeEmptyLines {
		linesToPrint = stripTrailingEmptyLines(contents)
	}

	for _, line := range linesToPrint {
		fmt.Println(ExpandLineText(line))
	}
	return nil
}

// FormatBufferWithColors formats buffer contents with ANSI color codes.
func (f *Formatter) FormatBufferWithColors(resp *pb.GetBufferResponse) error {
	if resp == nil {
		fmt.Println("(no response)")
		return nil
	}

	if resp.GetStatus() != pb.GetBufferResponse_OK {
		fmt.Printf("Error: %v\n", resp.GetStatus())
		return nil
	}

	contents := resp.GetContents()
	if len(contents) == 0 {
		fmt.Println("(buffer is empty)")
		return nil
	}

	// Strip trailing empty lines unless includeEmptyLines is set
	linesToPrint := contents
	if !f.includeEmptyLines {
		linesToPrint = stripTrailingEmptyLines(contents)
	}

	for _, line := range linesToPrint {
		styles := line.GetStyle()

		if len(styles) == 0 {
			fmt.Println(ExpandLineText(line))
			continue
		}

		// Expand text to screen representation, then apply styles.
		expanded := []rune(ExpandLineText(line))
		var output strings.Builder
		styleIndex := 0
		runeIndex := 0

		for styleIndex < len(styles) && runeIndex < len(expanded) {
			style := styles[styleIndex]
			repeats := int(style.GetRepeats())
			if repeats == 0 {
				repeats = 1
			}

			ansiCode := styleToANSI(style)
			if ansiCode != "" {
				output.WriteString(ansiCode)
			}

			for i := 0; i < repeats && runeIndex < len(expanded); i++ {
				output.WriteRune(expanded[runeIndex])
				runeIndex++
			}

			if ansiCode != "" {
				output.WriteString("\033[0m")
			}

			styleIndex++
		}

		for runeIndex < len(expanded) {
			output.WriteRune(expanded[runeIndex])
			runeIndex++
		}

		fmt.Println(output.String())
	}

	fmt.Print("\033[0m")

	return nil
}

// rgbComponents returns the 8-bit components of an RGBColor. iTerm2 reports
// each component in the range 0-255; values above that are clamped rather than
// rescaled, since no iTerm2 build is known to send a wider range.
func rgbComponents(c *pb.RGBColor) (r, g, b uint32) {
	return clamp8(c.GetRed()), clamp8(c.GetGreen()), clamp8(c.GetBlue())
}

func clamp8(v uint32) uint32 {
	if v > 255 {
		return 255
	}
	return v
}

// styleToANSI converts iTerm2 CellStyle to ANSI escape codes.
func styleToANSI(style *pb.CellStyle) string {
	if style == nil {
		return ""
	}

	var codes []string

	// Handle foreground color
	switch fg := style.GetFgColor().(type) {
	case *pb.CellStyle_FgStandard:
		if fg.FgStandard < 16 {
			// Standard 16 colors
			if fg.FgStandard < 8 {
				codes = append(codes, fmt.Sprintf("3%d", fg.FgStandard))
			} else {
				codes = append(codes, fmt.Sprintf("9%d", fg.FgStandard-8))
			}
		} else if fg.FgStandard < 256 {
			// 256 color mode
			codes = append(codes, fmt.Sprintf("38;5;%d", fg.FgStandard))
		}
	case *pb.CellStyle_FgRgb:
		if fg.FgRgb != nil {
			// 24-bit true color
			r, g, b := rgbComponents(fg.FgRgb)
			codes = append(codes, fmt.Sprintf("38;2;%d;%d;%d", r, g, b))
		}
	}

	// Handle background color
	switch bg := style.GetBgColor().(type) {
	case *pb.CellStyle_BgStandard:
		if bg.BgStandard < 16 {
			// Standard 16 colors
			if bg.BgStandard < 8 {
				codes = append(codes, fmt.Sprintf("4%d", bg.BgStandard))
			} else {
				codes = append(codes, fmt.Sprintf("10%d", bg.BgStandard-8))
			}
		} else if bg.BgStandard < 256 {
			// 256 color mode
			codes = append(codes, fmt.Sprintf("48;5;%d", bg.BgStandard))
		}
	case *pb.CellStyle_BgRgb:
		if bg.BgRgb != nil {
			// 24-bit true color
			r, g, b := rgbComponents(bg.BgRgb)
			codes = append(codes, fmt.Sprintf("48;2;%d;%d;%d", r, g, b))
		}
	}

	// Handle text attributes
	if style.GetBold() {
		codes = append(codes, "1")
	}
	if style.GetFaint() {
		codes = append(codes, "2")
	}
	if style.GetItalic() {
		codes = append(codes, "3")
	}
	if style.GetUnderline() {
		codes = append(codes, "4")
	}
	if style.GetBlink() {
		codes = append(codes, "5")
	}
	if style.GetInverse() {
		codes = append(codes, "7")
	}
	if style.GetInvisible() {
		codes = append(codes, "8")
	}
	if style.GetStrikethrough() {
		codes = append(codes, "9")
	}

	if len(codes) > 0 {
		return fmt.Sprintf("\033[%sm", strings.Join(codes, ";"))
	}

	return ""
}

// FormatBufferEscaped formats buffer contents with escape sequences shown as visible characters (like cat -v).
func (f *Formatter) FormatBufferEscaped(resp *pb.GetBufferResponse, includeColors bool) error {
	if resp == nil {
		fmt.Println("(no response)")
		return nil
	}

	if resp.GetStatus() != pb.GetBufferResponse_OK {
		fmt.Printf("Error: %v\n", resp.GetStatus())
		return nil
	}

	contents := resp.GetContents()
	if len(contents) == 0 {
		fmt.Println("(buffer is empty)")
		return nil
	}

	// Strip trailing empty lines unless includeEmptyLines is set
	linesToPrint := contents
	if !f.includeEmptyLines {
		linesToPrint = stripTrailingEmptyLines(contents)
	}

	for _, line := range linesToPrint {
		styles := line.GetStyle()
		expanded := []rune(ExpandLineText(line))

		var output strings.Builder

		if includeColors && len(styles) > 0 {
			styleIndex := 0
			runeIndex := 0

			for styleIndex < len(styles) && runeIndex < len(expanded) {
				style := styles[styleIndex]
				repeats := int(style.GetRepeats())
				if repeats == 0 {
					repeats = 1
				}

				ansiCode := styleToANSI(style)
				if ansiCode != "" {
					output.WriteString(escapeString(ansiCode))
				}

				for i := 0; i < repeats && runeIndex < len(expanded); i++ {
					output.WriteString(escapeChar(expanded[runeIndex]))
					runeIndex++
				}

				if ansiCode != "" {
					output.WriteString("^[[0m")
				}

				styleIndex++
			}

			for runeIndex < len(expanded) {
				output.WriteString(escapeChar(expanded[runeIndex]))
				runeIndex++
			}
		} else {
			for _, r := range expanded {
				output.WriteString(escapeChar(r))
			}
		}

		fmt.Println(output.String())
	}
	return nil
}

// escapeChar converts a single character to its visible representation (like cat -v).
func escapeChar(r rune) string {
	if r == '\t' {
		return "^I"
	} else if r == '\n' {
		return "$\n"
	} else if r == '\r' {
		return "^M"
	} else if r == '\x1b' {
		return "^["
	} else if r < 32 {
		// Control characters: ^A through ^_
		return fmt.Sprintf("^%c", r+64)
	} else if r == 127 {
		// DEL character
		return "^?"
	} else if r >= 128 && r < 160 {
		// High control characters
		return fmt.Sprintf("M-^%c", (r-128)+64)
	} else if r >= 160 {
		// Normal high-bit characters - could show as M-x notation
		// but for now just pass through
		return string(r)
	}
	return string(r)
}

// escapeString converts an ANSI escape sequence to visible representation.
func escapeString(s string) string {
	var output strings.Builder
	for _, r := range s {
		output.WriteString(escapeChar(r))
	}
	return output.String()
}
