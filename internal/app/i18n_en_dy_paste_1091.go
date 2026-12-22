package app

// enTextDyPaste1091: English strings for manual Douyin browser Cookie paste login (#1091).
var enTextDyPaste1091 = map[string]string{
	"请先粘贴抖音 Cookie 内容":                             "Please paste your Douyin Cookie content first",
	"JSON Cookie 格式无效，请检查后重新粘贴":                    "Invalid JSON Cookie format; please check and paste again",
	"未能解析出有效的抖音 Cookie，请粘贴浏览器 Cookie 请求头或 JSON 数组": "Could not parse valid Douyin cookies; paste a browser Cookie header or JSON array",
	"Cookie 中缺少 sessionid，请复制已登录抖音网页版的完整 Cookie":   "Cookie is missing sessionid; copy the full Cookie from a signed-in douyin.com session",
	"抖音客户端未就绪":                                     "Douyin client is not ready",
	"验证 Cookie 失败，请检查网络后重试":                        "Failed to verify Cookie; check your network and try again",
	"抖音要求先完成安全验证，请先在浏览器刷新抖音页面后再复制 Cookie":          "Douyin requires security verification; refresh douyin.com in your browser and copy the Cookie again",
	"Cookie 无效或已过期，请确认已在浏览器登录抖音后重新复制":              "Cookie is invalid or expired; make sure you are signed in to Douyin in your browser and copy again",
	"保存 Cookie 失败，请稍后重试":                           "Failed to save Cookie; please try again later",
	"已通过 Cookie 登录":                                "Signed in with Cookie",
	"Cookie 登录抖音":                                  "Sign in to Douyin with Cookie",
	"在浏览器登录 douyin.com 后，粘贴请求头中的 Cookie（key=val; ...）或 Cookie-Editor 导出的 JSON 数组。": "After signing in to douyin.com in your browser, paste the Cookie header (key=val; ...) or a JSON array exported by Cookie-Editor.",
	"粘贴 Cookie 请求头（sessionid=...）或 JSON Cookie 数组":                                 "Paste Cookie header (sessionid=...) or JSON Cookie array",
	"抖音 Cookie 输入框": "Douyin Cookie input",
	"验证登录前不会覆盖当前账号，登录成功后自动清除输入内容": "Your current account is untouched until verified, and the input is cleared after sign-in",
	"剪贴板里没有内容": "Clipboard is empty",
	"验证并登录":    "Verify & Sign In",
}

func init() {
	enText = mergeEnText(enText, enTextDyPaste1091)
}
