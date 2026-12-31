package app

var enTextModeOrder1737 = map[string]string{
	"分组，%d 个频道":    "Group of %d channels",
	"重命名分组「%s」":    "Rename group “%s”",
	"分组「%s」上移":     "Move group “%s” up",
	"分组「%s」下移":     "Move group “%s” down",
	"%s 移出分组，排到前面": "Take %s out of the group, above it",
	"%s 移出分组，排到后面": "Take %s out of the group, below it",
	"%s 的分组":       "Group of %s",
	"分组名称":         "Group name",
	"确定":           "OK",
	"默认分组":         "Default group",
	"单独显示":         "By itself",
	"新建分组…":        "New group…",
	"顺序、分组和显示同时用于左上角的模式菜单、左边缘浮窗和「循环切换模式」快捷键，至少留一个。切换分组的数字快捷键也按这个先后": "Order, groups and visibility apply to the mode menu at top left, the left-edge popup and the \"Cycle modes\" shortcut. Keep at least one. The number shortcuts for groups follow this order",
}

func init() { enText = mergeEnText(enText, enTextModeOrder1737) }
