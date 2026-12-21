package app

// enTextWebView2Runtime: English strings for the missing Windows Edge WebView2
// Runtime guidance modal (#1266).
var enTextWebView2Runtime = map[string]string{
	"缺少 Microsoft Edge WebView2 运行时": "Microsoft Edge WebView2 Runtime Missing",
	"关闭 WebView2 提示窗口":               "Close WebView2 runtime notice",
	"当前操作：%s":                        "Current action: %s",
	"当前 Windows 系统未安装微软 Edge WebView2 运行时（常见于精简版 / LTSC 系统），因此无法在软件内打开网页扫码或网页登录窗口；安装后无需重装软件即可直接登录。": "Microsoft Edge WebView2 Runtime is not installed on this Windows system (common on stripped or LTSC editions), so in-app QR and web sign-in windows cannot open. Install it and sign in directly without reinstalling the app.",
	"微软官方下载链接（Evergreen 引导安装程序）": "Official Microsoft Download Link (Evergreen Bootstrapper)",
	"打开微软官方下载页":                  "Open Microsoft Download Page",
	"复制下载链接":                     "Copy Download Link",
	"如果另一台电脑已登录 MyDouyin，也可直接导入加密登录会话，无需安装 WebView2。": "If MyDouyin is already signed in on another computer, you can also import an encrypted login session without installing WebView2.",
	"我已安装，重新尝试":              "I've Installed It, Retry",
	"已在浏览器打开 WebView2 官方下载页": "Opened the official WebView2 download page in your browser",
	"已复制 WebView2 官方下载链接":    "Copied official WebView2 download link",
	"抖音验证":                   "Douyin Verification",
	"TikTok 验证":              "TikTok Verification",
}

func init() {
	enText = mergeEnText(enText, enTextWebView2Runtime)
}
