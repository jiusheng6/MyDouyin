package app

var enTextPluginConsent = map[string]string{
	"等待确认":     "Awaiting confirmation",
	"确认安装":     "Confirm install",
	"安装前请确认权限": "Review permissions before installing",
	"高风险权限":    "High-risk permissions",
	"插件来源":     "Source",
	"它和官方插件用同一个 ID，安装后会替换官方插件": "It uses an official plugin's ID and will replace that plugin once installed",
	"市场里的 %s 下载到的插件包是 %q":      "The market's %s downloaded as the plugin package %q",
	// plugin.Permissions.Summary
	"可访问任意网站":    "Can access any website",
	"可访问这些域名：%s": "Can access these domains: %s",
	"没有声明要访问的域名": "Declares no domains to access",
	"可访问你在插件里填写的任意服务器，包括局域网设备":  "Can access any server you enter in the plugin, including devices on your local network",
	"会用到你的网页登录并读取 Cookie，涉及：%s": "Uses your web sign-in and reads its cookies for: %s",
	"会读取你导入的登录 Cookie":          "Reads the sign-in cookies you import",
}

func init() { enText = mergeEnText(enText, enTextPluginConsent) }
