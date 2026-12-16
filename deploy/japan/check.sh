#!/usr/bin/env bash
# Never print account IDs, cookies, stream URLs or the site password.
set -eu
if ! docker exec mydouyin-jp node --version >/dev/null 2>&1; then
  echo "当前 mydouyin-jp 容器未运行或缺少新版自带的 Node.js。请先检查部署是否成功，宿主机无需安装 Node.js。" >&2
  exit 1
fi
docker exec -i mydouyin-jp node --input-type=module - <<'JS'
const base = 'http://127.0.0.1:8080'
const headers = {'X-Forwarded-Proto':'https', 'Content-Type':'application/json'}
const call = (path, opts = {}) => fetch(base + path, {headers, signal:AbortSignal.timeout(45000), redirect:'error', ...opts})
try {
  const login = await call('/login', {method:'POST', body:JSON.stringify({password:process.env.MYDOUYIN_WEB_PASSWORD})})
  const cookie = login.headers.get('set-cookie')?.split(';')[0]
  if (!login.ok || !cookie) throw new Error()
  headers.Cookie = cookie
  const probes = [
    ['PandaLive 账号服务','/auth/live/pandalive'],
    ['PandaLive 推荐','/modes/live/feed?channel=rec_pandalive'],
    ['YouTube 首页','/modes/youtube/feed?channel=home'],
    ['TikTok 推荐','/modes/tiktok/feed?channel=foryou']
  ]
  for (const [name,path] of probes) {
    if (!process.env.MYDOUYIN_WEB_CHROMIUM && !name.startsWith('PandaLive')) continue
    const t0 = Date.now()
    try {
      let res = await call('/api/v1' + path)
      let data = await res.json()
      // Allow one retry for a transient first request from a cold browser.
      if (path.includes('/tiktok/') && res.status === 502 && data.error?.code === 'upstream') {
        console.log(name, '首次请求失败，稍后重试一次')
        await new Promise(resolve => setTimeout(resolve, 1800))
        res = await call('/api/v1' + path)
        data = await res.json()
      }
      let status = 'HTTP ' + res.status
      if (res.ok && path.startsWith('/auth/')) {
        status += data.configured ? (data.signedIn ? ' 已授权' : ' 可授权，当前为游客') : ' 未配置密钥'
      } else if (res.ok) {
        const n = (data.items?.length || 0) + (data.shelves || []).reduce((n,s) => n + (s.items?.length || 0),0)
        status += n ? ' 共 ' + n + ' 条' : ' 无内容，需在网页进一步确认'
      } else process.exitCode = 1
      console.log(name, status, Date.now() - t0, 'ms')
    } catch {
      console.error(name,'请求超时或响应异常')
      process.exitCode = 1
    }
  }
} catch {
  console.error('登录检查失败')
  process.exitCode = 1
} finally {
  if (headers.Cookie) await call('/logout',{method:'POST'}).catch(()=>{})
}
JS
