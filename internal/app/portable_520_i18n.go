package app

func init() {
	// Portable mode auto-migration and data directory shortcut (#520)
	enText["打开数据目录"] = "Open Data Folder"
	enText["无法打开数据目录：%s"] = "Failed to open data folder: %s"
	enText["当前默认数据目录：%s（开启后自动迁移到程序目录 data 文件夹，重启生效）"] = "Default data folder: %s (auto-migrates to the app's data folder when enabled; restart to apply)"
	enText["当前便携数据目录：%s"] = "Portable data folder: %s"
	enText["当前数据目录：%s（重启后恢复默认数据目录）"] = "Current data folder: %s (default data folder will be restored after restart)"
	enText["已开启便携数据模式并迁移现有数据，重启海雀后生效"] = "Portable data mode enabled and existing data migrated; restart Puffin to take effect"
}
