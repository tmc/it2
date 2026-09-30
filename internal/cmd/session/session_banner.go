package session

import (
	"fmt"
	"io"
	"os"
)

func sessionBanner(command, source, destination string) {
	writeSessionBanner(os.Stderr, command, source, destination)
}

func writeSessionBanner(w io.Writer, command, source, destination string) {
	if os.Getenv("IT2_NO_BANNER") != "" {
		return
	}
	fmt.Fprintf(w, "[it2:%s src=%s dst=%s]\n", command, source, destination)
}
