package storage

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
	"unicode"
)

var ErrInvalidAttachmentFilename = errors.New("invlid attachment filename")

func (s *Store) SaveAttachment(filename string, src io.Reader) (string, error) {
	fmt.Println("filename", filename)
	if !validAttachmentFilename(filename) {
		return "", ErrInvalidAttachmentFilename
	}

	tempName := ".snotes-upload-" + rand.Text() + ".tmp"
	file, err := s.attachments.OpenFile(
		tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600,
	)
	if err != nil {
		return "", err
	}
	defer s.attachments.Remove(tempName)

	_, writeErr := io.Copy(file, src)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", err
	}

	err = s.attachments.Link(tempName, filename)
	if err == nil {
		return filename, nil
	}

	if !errors.Is(err, fs.ErrExist) {
		return "", err
	}

	savedName := attachmentFilenameWithTimestamp(filename, time.Now())
	if err := s.attachments.Link(tempName, savedName); err != nil {
		return "", err
	}
	return savedName, nil
}

func (s *Store) OpenAttachment(filename string) (*os.File, error) {
	if !validAttachmentFilename(filename) {
		return nil, ErrInvalidAttachmentFilename
	}

	info, err := s.attachments.Lstat(filename)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}

	file, err := s.attachments.Open(filename)
	if err != nil {
		return nil, err
	}

	info, err = file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}

	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, fs.ErrNotExist
	}

	return file, nil
}

func validAttachmentFilename(filename string) bool {
	return strings.TrimSpace(filename) != "" &&
		filename != "." &&
		filename != ".." &&
		!strings.ContainsAny(filename, `<>:"/\|?*`) &&
		strings.IndexFunc(filename, unicode.IsControl) == -1
}

func attachmentFilenameWithTimestamp(filename string, now time.Time) string {
	ext := path.Ext(filename)
	stem := strings.TrimSuffix(filename, ext)

	if strings.Trim(stem, ".") == "" {
		stem = filename
		ext = ""
	}

	return stem + "_" + now.UTC().Format("2006-01-02T15-04-05Z") + ext
}
