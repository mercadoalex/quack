package api

import (
	"io"
	"log"
)

func logWriterSwap(w io.Writer) io.Writer {
	old := log.Writer()
	log.SetOutput(w)
	return old
}
