# App 原生会话 + 纯 Go 零 WebView 接口打通说明（2026-12-30）

本文记录 MyDouyin / `opendy` 在无 WebView、无 Java、无 MSI 签名服务（可选）条件下跑通 App 搜索、作品列表、点赞、评论展开、发评论、发私信的验证结论和参数。**文档不含任何 Cookie、token、sessionid 或密钥值。**

> **重要结论（2026-12-30 实测，先读这段）**：读接口（匿名搜索/热搜/附近、登录态收件箱/评论/作品）可长期纯 HTTP 使用，不触发风控。**但写接口（点赞、评论、私信）不可用于生产**：外部 Go 客户端对某账号做一次写操作后，服务端即把该会话判为异常，之后同账号 cookie 从该客户端发来的请求一律按未登录处理（`status_code=8`）——换新鲜 cookie、对齐真实设备指纹都救不回来；真 App 自身不受影响、会话照常刷新。因此下表的写方法（`LikeAweme` / `LikeComment` / `PublishCommentApp` / `DeleteCommentApp` / `SendDirectMessageApp`）**暂不接入 MyDouyin，仅作协议与实现记录（archive）**，MyDouyin 的写仍走真 App / WebView 路径。下表中写接口「实测返回 `status_code=0` 成功」只代表该次请求的返回码，**不代表会话随后仍可用**。

## 1. 已在线实测通过的接口（正式 `opendy/sdk.Client` 方法）

| 能力 | SDK 方法 / 端点 | 关键验证参数与说明 |
|---|---|---|
| App 搜索 | `c.Search(ctx, kw, offset, count)`（`/aweme/v1/general/search/single/`） | 纯 Go `SignGET`，无 `verify_check` |
| 作者作品列表 | `c.UserPosts(ctx, secUID, cursor, count)`（`/aweme/v1/aweme/post/`） | 纯 Go `SignGET` |
| 展开一级评论 | `c.Comments(ctx, awemeID, cursor, count)`（`/aweme/v2/comment/list/`） | 纯 Go `SignGET`，实测 20 条 |
| 展开二级回复 | `c.CommentReplies(ctx, awemeID, commentID, cursor, count)`（`/aweme/v1/comment/list/reply/`） | query 用 `item_id`（视频 ID）和 `comment_id` |
| 视频点赞 / 取消赞 | `c.LikeAweme(ctx, awemeID, like)`（POST `/aweme/v1/commit/item/digg/`） | **必须 `channel_id=5200`**（`channel_id=0` 会返回 `status_code=0` 但不改真实点赞状态！）；`type=1` 赞、`type=0` 取消。响应里的 `is_digg` 字段不可靠，状态以 `/aweme/v1/aweme/detail/` 的 `user_digged` 为准 |
| 评论点赞 / 取消赞 | `c.LikeComment(ctx, awemeID, commentID, like)`（GET `/aweme/v1/comment/digg/`） | query `cid`、`aweme_id`、`channel_id=0`；**`digg_type=1` 赞、`2` 取消赞**（取消赞不能用 `0`） |
| 发评论 | `c.PublishCommentApp(ctx, AppCommentReq{...})`（POST `/aweme/v1/comment/publish/`） | 需先 `c.SetTicketGuard(...)`。纯 Go `SignPOST` + 本地纯 Go 计算的 TicketGuard REE 头。实测返回 `status_code=0, status_msg="评论成功"`。**只发一次，不重试也不跟随跳转**；结果不明时返回 `ErrWriteUnconfirmed`（见第 4 节末） |
| 删除评论 | `c.DeleteCommentApp(ctx, cid)`（POST `/aweme/v1/comment/delete/`） | 表单 `cid`、`channel_id=0`、`action=1`、`scenario=0`，本地纯 Go TicketGuard 头。实测 `status_code=0, msg="success"` |
| 拉私信会话列表 | `c.FetchIMConversations(ctx, cursor)`（Protobuf POST `https://imapi.snssdk.com/v1/message/get_message_by_init`，cmd=2043） | 纯 HTTP + App `sessionid` Cookie，无滑块验证。信封与发送不同（见第 3 节）。已退出的群不返回 |
| 发私信 | `c.SendDirectMessageApp(ctx, conv, text)`（Protobuf POST `https://imapi.snssdk.com/v1/message/send`，cmd=100） | **不需要 WebView，也不需要 TicketGuard！** 关键是 App 原生信封三要素（见第 3 节）。实测返回 `status_code=0` 和服务端真实 `ServerID` |

## 2. 会话绑定设备一致性（所有接口的前提）

App 原生 `sessionid` 绑定登录时设备的 `device_id`、`install_id` 和 `User-Agent` 机型。请求 URL 中的 `device_id`/`iid` 与 `sessionid` 所属设备不一致时，搜索/作品列表会出现空数据或 `verify_check`。

`model.Session` 新增可选字段（`omitempty`，向后兼容现有 `SessionStore` JSON）：
- `DeviceID`、`InstallID`、`DeviceType`、`UserAgent`

`opendy/sdk/client.go` 的 `prepareSigned`（所有签名请求共用）在这些字段非空时自动覆盖公共参数中的 `device_id`、`iid`、`device_type` 以及 HTTP `User-Agent` 和签名参数。Cookie 里的 `install_id` 跟随 `InstallID`；会话绑定了设备时，匿名设备的 `ttreq`、`store-region` 不再混进 Cookie，响应 Cookie 也不写回匿名设备档案。

未设置这些字段的普通/匿名会话，除版本号从 41.6.0 升到 41.7.0（及随之变化的签名）外，请求与之前一致。

仍来自匿名设备档案的参数：`device_brand`、`os_version`、`os_api`、`resolution`、`dpi`、`channel`、`cdid`、`openudid`。

## 3. 纯 HTTP 发私信（`im_wire.go`）精确信封参数

之前 `internal/dy` 的 `sendIM` 强制加载 `douyin.com` 网页执行 JS XHR，所以慢且频繁弹验证。App 原生 IM 直接走 HTTPS Protobuf：

- 域名：`https://imapi.snssdk.com`
- 路径：`/v1/message/send`
- HTTP 头：`Content-Type: application/x-protobuf`、`Cookie`（App 会话 Cookie 串）、`User-Agent`（App UA）、`X-Tt-Token`（App 会话 419 字符 Token）
- 外层信封 Protobuf 字段：
  - `1` (`cmd`) = `100`，`2` (`seq`) = 序列号，`3` (`sdk_version`) = `"1.1.3"`
  - **`4` (`token`) = App 会话的 `X-Tt-Token`（419 字符 token）**
  - `5` (`refer`) = `3`，`6` (`inbox_type`) = `0`，`7` (`build_number`) = `"0d50935:feat/pc-im-group"`
  - `8` = 子消息 `{ 100: <SendMessageBody> }`
  - `9` (`device_id`) = `"0"`，`11` (`device_platform`) = `"android"`，`14` (`version_code`) = `"410701"`
  - `15` 公共 headers KV：`session_aid="1128"`、`session_did=<会话绑定的 device_id>`、`app_name="aweme"`、`priority_region="cn"`、`user_agent=<App UA>`
  - **`18` (`auth_type`) = `4`**
  - **`21` (`biz`) = `"douyin"`，`22` (`access`) = `"douyin_main"`**
- 会话类型：群聊的 `conversation_type` 是 2，单聊是 1，取自会话信息的 `field 3`（`IMConversation.Group`）。
- `field 6` 目前固定为 `0`，没有使用会话自带的 `InboxType`。
- 拉会话列表（cmd=2043）用的是网页信封：`sdk_version="0.1.8"`、`token` 为空、`inbox_type=1`、`device_platform="douyin_pc"`、`version_code="360000"`、`biz="douyin_web"`、`access="web_sdk"`，`auth_type` 同为 `4`，`session_aid` 同为 `1128`。这套信封只用于读取，拿去发送会得到下面的 `8611`。
- 常见失败码对照：
  - 外层 `top_st=1` + `"invalid access param"`：`access` 与 `auth_type` 或信封参数不配套（例如 `access="sdk"` 不接受 `auth_type=4`）。
  - 外层 `top_st=0` 但内部回执 `check_code=8611`：使用了 `access="web_sdk"`（网页 `aid=6383` 身份）配 `aid=1128` 的 App 会话——改用 `access="douyin_main"` 后消失。
- 回复中 `SendMessageResponseBody`（在 `field 6` 内的 `cmd=100` 子消息里）：`field 1` 是服务端 `server_message_id`，`field 3` 为内部状态码（`4` 表示仅自己可见），`field 6` 为 JSON 检查回执。**有消息 ID 不等于发送成功**，还要看检查回执：`raw_check_code=1` 是仅自己可见，`status_code` 除 `0`、`8101`、`7174` 外都是失败。
- `SendDirectMessageApp` 的错误：`ErrNeedLogin`（登录失效）、`ErrVerifyRequired`（要验证）、`ErrMessageSelfVisible`（仅自己可见）、`ErrWriteUnconfirmed`（结果不明，先核对再决定是否重发），其余为抖音给出的拒绝原因。

## 4. 发评论/删评论的 TicketGuard 设备证明（`ticket_guard.go`）

`/aweme/v1/comment/publish/` 与 `/aweme/v1/comment/delete/` 在网关层强制校验 TicketGuard 设备证明:不带时即使其余签名齐全也返回 **0 字节空响应**。发私信不需要它，只有这类高敏写接口需要。

SDK 用 `TicketGuardMaterial` 承载一次性导出的证明材料，按请求路径现算 `bd-ticket-guard-client-data` 并合并配套头；`Cookie`、`X-Tt-Token`、`User-Agent` 及 `X-Gorgon` 一类签名头始终由请求/会话提供，不被材料覆盖。

> 材料的具体导出方式与离线签名算法**不在本文公开**（属敏感实现细节）。材料只应存在本机加密存储（如 `securestore`），绝不硬编码或 commit。

SDK 行为（与是否接入无关）：发评论、删评论在断线、5xx、空响应或回包无法解析时返回 `ErrWriteUnconfirmed`，`Retryable` 对它返回 false——评论可能已发出，应先核对再决定是否重发。

## 5. 结论回顾

- **读可用、写不可用**:详见文首「重要结论」。写方法仅作协议记录，未接入 MyDouyin。
- 这类 App 原生 `sessionid` 会话有效期较长、不滑动续期；但**一旦被外部客户端用于写，服务端即把该会话判废**（后续同账号请求按未登录处理），这是写路径不可行的根本原因，与设备指纹是否对齐无关（已实测排除）。生产写继续走真 App / WebView 路径。
