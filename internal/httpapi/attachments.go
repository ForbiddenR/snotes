package httpapi

import (
	"errors"
	"io"
	"io/fs"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/ForbiddenR/snotes/internal/storage"
)

type attachmentStore interface {
	SaveAttachment(filename string, src io.Reader) (savedName string, err error)
	OpenAttachment(filename string) (*os.File, error)
}

type attachmentResponse struct {
	Filename string `json:"filename"`
	URL      string `json:"url"`
}

func (s *Server) uploadAttatchment(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok || errors.Is(err, multipart.ErrMessageTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "Attachment upload is too large.")
			return
		}
		writeError(w, http.StatusUnprocessableEntity, "Invalid multipart upload.")
		return
	}
	defer r.MultipartForm.RemoveAll()

	file, header, err := r.FormFile("file")
	if errors.Is(err, http.ErrMissingFile) {
		writeError(w, http.StatusUnprocessableEntity, "A file is required.")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}
	defer file.Close()

	savedName, err := s.attachments.SaveAttachment(header.Filename, file)
	switch {
	case errors.Is(err, storage.ErrInvalidAttachmentFilename):
		writeError(w, http.StatusBadRequest, "The specified filename contains invalid characters.")
	case errors.Is(err, fs.ErrExist):
		writeError(w, http.StatusConflict, "Cannot create attachment. An attachment with the same filename already exists.")
	case err != nil:
		writeInternalError(w, err)
	default:
		writeJSON(w, http.StatusOK, attachmentResponse{
			Filename: savedName,
			URL:      "attachments/" + url.PathEscape(savedName),
		})
	}
}

func (s *Server) getAttachment(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	file, err := s.attachments.OpenAttachment(filename)
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrInvalidAttachmentFilename):
			writeError(w, http.StatusBadRequest, "The specified filename contains invalid characters.")
		case errors.Is(err, fs.ErrNotExist):
			writeError(w, http.StatusNotFound, "The specified attachment cannot be found.")
		default:
			writeInternalError(w, err)
		}
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		writeInternalError(w, err)
		return
	}

	var header [512]byte
	n, err := file.ReadAt(header[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		writeInternalError(w, err)
		return
	}
	contentType := http.DetectContentType(header[:n])

	switch {
	case strings.HasPrefix(contentType, "image/"):
		w.Header().Set("Content-Type", contentType)
	case strings.EqualFold(path.Ext(filename), ".svg"):
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType(
			"attachment", map[string]string{"filename": filename},
		))
	}

	http.ServeContent(w, r, filename, info.ModTime(), file)
}
