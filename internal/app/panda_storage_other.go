//go:build !windows

package app

import "douyin/internal/securestore"

// The name is on securestore's list of logins, and unlike *-session.json none
// that companion sync or an account export would take along.
const pandaLoginFile = "pandalive-login.json"

func writePandaLoginFile(path string, plain []byte) error { return securestore.WriteFile(path, plain) }

func readPandaLoginFile(path string) ([]byte, error) { return securestore.ReadFile(path) }
