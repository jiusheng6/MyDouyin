declare const host: { config(): { baseUrl: string } };

export async function getPage(path: string, json = false) {
  const response = await fetch(host.config().baseUrl + path, {headers: json ? {Accept:"application/json", "X-Requested-With":"XMLHttpRequest"} : {Accept:"text/html"}});
  const html = await response.text();
  if (json && response.ok && /^\s*\{/.test(html)) return html;
  if (response.status === 451 || /not available in your (country|region)|geo.?block|所在地區無法|所在地区无法/i.test(html)) {
    throw new Error("HAnime1 在当前网络所在地区不可用");
  }
  if (/cf_chl_opt|cf-chl-|<title[^>]*>\s*(?:Just a moment|Attention Required)|<form\b[^>]*id=["']challenge-form/i.test(html)) {
    throw new Error("HAnime1 要求在当前访问设备上完成官网验证，本机验证无法代替远程服务器验证");
  }
  if (response.status === 401 || response.status === 403) {
    throw new Error("HAnime1 拒绝访问，请检查地区限制或官网登录状态（HTTP " + response.status + "）");
  }
  if (response.status === 429) throw new Error("HAnime1 请求过多，请稍后重试");
  if (!response.ok) throw new Error("HAnime1 响应异常（HTTP " + response.status + "）");
  if (!html.trim()) throw new Error("HAnime1 返回空页面");
  return html;
}
