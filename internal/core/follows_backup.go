package core

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"douyin/internal/hg"
)

// BackupImportResult counts what an import did: entries new here, entries
// it moved forward, and entries it had nothing to add to.
type BackupImportResult struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
}

// liveExportFollows is the desktop's MyLive subscription backup file, every
// followed room and custom group (#1110).
func (c *Core) liveExportFollows(*http.Request) (any, error) {
	lm, err := c.liveHub()
	if err != nil {
		return nil, err
	}
	fs := lm.hub.Follows()
	if fs == nil {
		return nil, ErrUnsupported("关注存储未初始化")
	}
	data, err := fs.ExportBackup()
	if err != nil {
		return nil, err
	}
	return json.RawMessage(data), nil
}

// liveImportFollows adds the rooms of a backup file the desktop or a phone
// exported, skipping ones already followed.
func (c *Core) liveImportFollows(r *http.Request) (any, error) {
	lm, err := c.liveHub()
	if err != nil {
		return nil, err
	}
	fs := lm.hub.Follows()
	if fs == nil {
		return nil, ErrUnsupported("关注存储未初始化")
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		return nil, errBadRequest("请求没有传完：" + err.Error())
	}
	res, err := fs.ImportBackup(data)
	if err != nil {
		return nil, errBadRequest("不是直播订阅备份：" + err.Error())
	}
	return BackupImportResult{Added: res.Added, Skipped: res.Skipped}, nil
}

// hgExportBackup is MyHongguo's 追剧 and watch progress as a backup file the
// desktop reads too (#1110).
func (c *Core) hgExportBackup(*http.Request) (any, error) {
	h, err := c.hongguo()
	if err != nil {
		return nil, err
	}
	data, err := h.hist.ExportBackup()
	if err != nil {
		return nil, err
	}
	return json.RawMessage(data), nil
}

// hgImportBackup merges a 追剧 backup from the desktop or a phone, keeping
// the furthest progress of each series.
func (c *Core) hgImportBackup(r *http.Request) (any, error) {
	h, err := c.hongguo()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		return nil, errBadRequest("请求没有传完：" + err.Error())
	}
	res, err := h.hist.ImportBackup(data)
	if errors.Is(err, hg.ErrBadBackup) {
		return nil, errBadRequest(err.Error())
	}
	if err != nil {
		return nil, err
	}
	return BackupImportResult(res), nil
}
