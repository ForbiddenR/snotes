package httpapi

import (
	"io"
	"os"
)

type attachmentStore interface {
	SaveAttachment(filename string, src io.Reader) (savedName string, err error)
	OpenAttachment(filename string) (*os.File, error)
}
