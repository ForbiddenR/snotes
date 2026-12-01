package storage

import (
	"errors"
	"io/fs"
	"os"
	"sync"
)

type Store struct {
	data        *os.Root
	attachments *os.Root
	noteMu      sync.RWMutex
}

func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, err
	}

	data, err := os.OpenRoot(dataDir)
	if err != nil {
		return nil, err
	}

	if err := data.Mkdir("attachments", 0o750); err != nil &&
		!errors.Is(err, fs.ErrExist) {
		data.Close()
		return nil, err
	}

	attachments, err := data.OpenRoot("attachments")
	if err != nil {
		data.Close()
		return nil, err
	}

	return &Store{data: data, attachments: attachments}, nil
}

func (s *Store) Close() error {
	return errors.Join(s.attachments.Close(), s.data.Close())
}
