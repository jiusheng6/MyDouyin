//go:build !windows

package app

var activeTaskMgrRunningName, activeTaskMgrRunningIcon string

func maybeLaunchTaskMgrAlias() (bool, error) { return false, nil }

func prepareTaskMgrAliasForRestart(string, []byte) error { return nil }

func initTaskMgrResourcePath() {}
