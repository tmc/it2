package sessionstate

import (
	"regexp"
	"strconv"
	"strings"
)

var modalOption = regexp.MustCompile(`^\s*([❯›>]?)\s*([0-9]+)\.\s+(.+)$`)

// modalContent excludes dialogs in the transcript above the current composer.
func modalContent(content string) string {
	lines := strings.Split(content, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if modalOption.MatchString(line) {
			continue
		}
		for _, glyph := range []string{"❯", "›", ">"} {
			if line == glyph || strings.HasPrefix(line, glyph+" ") {
				return strings.Join(lines[i+1:], "\n")
			}
		}
	}
	return content
}

func describeModal(content string, kind ModalType) *ModalInfo {
	modal := &ModalInfo{Type: kind, Options: []string{}}
	modal.PendingCommand = ExtractCommandContext(content)
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if match := modalOption.FindStringSubmatch(line); match != nil {
			modal.Options = append(modal.Options, match[3])
			if match[1] != "" {
				option, _ := strconv.Atoi(match[2])
				modal.SelectedOption = &option
			}
			continue
		}
		if strings.HasSuffix(line, "?") || strings.Contains(line, "[Y/n]") || strings.Contains(line, "[y/N]") {
			modal.Question = line
		}
		if modal.PendingCommand == "" && strings.HasPrefix(line, "$ ") {
			modal.PendingCommand = strings.TrimSpace(strings.TrimPrefix(line, "$ "))
		}
	}
	return modal
}
