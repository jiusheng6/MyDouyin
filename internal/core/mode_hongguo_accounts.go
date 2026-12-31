package core

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"douyin/internal/atomicfile"
	"douyin/internal/hg"
)

// Only the profile in use before multi-account support owns the unlabelled
// desktop timeline and legacy files. Never reassign them on logout.
func hgAccountDir(root, id string) (string, error) {
	key := "guest"
	if id != "" {
		key = hex.EncodeToString([]byte(id))
	}
	marker := filepath.Join(root, "hongguo-history-owner")
	owner, err := os.ReadFile(marker)
	if errors.Is(err, os.ErrNotExist) {
		return root, atomicfile.Write(marker, []byte(key), 0600)
	}
	if err != nil {
		return "", err
	}
	if string(owner) == key {
		return root, nil
	}
	return filepath.Join(root, "hongguo-accounts", key), nil
}

func (h *hongguoMode) privateHistory() bool { return h.dataDir != "" && h.dataDir != h.e.profileDir }

func (c *Core) privateHongguo() *hongguoMode {
	a := c.signInMode(ModeHongguo)
	if a == nil {
		if _, err := os.Stat(filepath.Join(c.env.profileDir, "hongguo-history-owner")); err != nil {
			return nil
		}
		a, _ = c.modeLocked(ModeHongguo)
	}
	if h, ok := a.(*hongguoMode); ok && h.privateHistory() {
		return h
	}
	return nil
}

func (h *hongguoMode) Accounts(context.Context) []SavedAccount {
	out := []SavedAccount{}
	if h.login == nil {
		return out
	}
	for i, a := range h.login.Accounts() {
		name := a.Name
		if name == "" {
			name = "红果用户 " + a.BizUserID
		}
		out = append(out, SavedAccount{ID: a.BizUserID, Name: name, Avatar: h.e.ImageURL(ModeHongguo, a.AvatarURL), Handle: "UID " + a.BizUserID, Active: i == 0})
	}
	return out
}

func (h *hongguoMode) SwitchAccount(_ context.Context, id string) error {
	return h.changeAccount(id, (*hg.AccountService).SwitchAccount, true)
}

func (h *hongguoMode) RemoveAccount(_ context.Context, id string) error {
	return h.changeAccount(id, (*hg.AccountService).RemoveAccount, h.signedIn() && id == h.acct.CurrentAccount().BizUserID)
}

func (h *hongguoMode) changeAccount(id string, change func(*hg.AccountService, string) error, replace bool) error {
	return h.changeLogin(func(m *hg.AccountService) error {
		if !slices.ContainsFunc(m.Accounts(), func(a hg.Account) bool { return a.BizUserID == id }) {
			return errNotFound("没有这个已保存的红果账号")
		}
		return change(m, id)
	}, replace)
}

// Retire the entire adapter, including its client, pagers and upload queue.
// In-flight operations finish against their original account and history.
func (h *hongguoMode) changeLogin(change func(*hg.AccountService) error, replace bool) error {
	if h.login == nil {
		return ErrUnsupported("红果账号需要可写的配置目录")
	}
	v, ok := envCores.Load(h.e)
	if !ok {
		return errors.New("红果服务已关闭")
	}
	l := v.(*Core).lazyModeOf(ModeHongguo)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.a != h {
		return errBadRequest("红果账号已切换")
	}
	if err := change(h.login); err != nil {
		return err
	}
	if replace {
		h.Close()
		l.a = nil
	}
	return nil
}
