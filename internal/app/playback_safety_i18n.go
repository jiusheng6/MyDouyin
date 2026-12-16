package app

func init() {
	enText["播放器恢复"] = "Playback recovery"
	enText["上次应用未正常退出或播放器未能及时关闭。仅这次启动使用软件解码吗？\n\n选“是”将临时使用 CPU 解码，选“否”继续自动硬解。已保存的设置不会改变。"] = "The app did not exit normally or the player took too long to close. Use software decoding for this session?\n\nYes uses the CPU temporarily. No keeps automatic hardware decoding. Your saved preference will stay the same."
	enText["强制软解仅使用内置 libmpv，打开失败时不会改用系统内核"] = "Software decoding requires libmpv. The system player will not be used if opening fails."
	enText["强制软解需要内置 libmpv，请检查运行库或切回自动硬解"] = "Software decoding requires libmpv. Check the runtime or select Auto."
	enText["新打开的视频优先使用显卡解码，不支持时自动改用 CPU"] = "New videos use the GPU when supported and fall back to the CPU."
	enText["本次启动临时使用 CPU 解码，下次启动恢复自动硬解"] = "Using CPU decoding for this session. Auto resumes next time."
	enText["新打开的视频仅使用 CPU 解码，界面绘制仍可能使用显卡"] = "New videos use the CPU for decoding. The interface may still use the GPU."
	enText["自动硬解"] = "Auto"
	enText["强制软解"] = "CPU only"
	enText["本次软解"] = "CPU this session"
	enText["视频解码"] = "Video decoding"
	enText["视频解码方式"] = "Video decoding mode"
	enText["播放诊断"] = "Playback diagnostics"
	enText["在本机 playback.log 记录解码器、缓存、掉帧和资源释放情况"] = "Save decoder, buffer, dropped frames and cleanup events to playback.log on this device."
	enText["无法写入播放日志，请检查日志目录的写入权限"] = "Cannot write playback log. Check folder permissions."
	enText["使用中 %d · 释放中 %d"] = "%d active · %d closing"
	enText["打开日志目录"] = "Open logs"
	enText["播放诊断开关"] = "Log playback diagnostics"
}
