//go:build !windows

package app

import (
	"errors"
	"net/http"
)

func pandaLoginStorageAvailable() bool { return false }

func savePandaLogin(string, []*http.Cookie) error { return errors.ErrUnsupported }

func loadPandaLogin(string) ([]*http.Cookie, error) { return nil, errors.ErrUnsupported }

func removePandaLogin(string) error { return errors.ErrUnsupported }
