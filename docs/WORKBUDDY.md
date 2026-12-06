# WorkBuddy 反向代理（官方内置插件）

`workbuddy` 是编译进二进制的官方内置插件，对应旧版 Poietica 的
`features/workbuddy` + `packages/workbuddy-client`。运行时插件运行在 goja 沙箱里，
没有网络、文件系统与本地端口，因此这个功能用 Go 实现，但仍在「插件」页以
**官方内置**条目出现，设置入口是 **设置 → 反向代理**。

它做三件事：

1. 在浏览器里登录 WorkBuddy（腾讯 CodeBuddy 桌面端）账号，保存令牌；
2. 读取套餐积分、每日签到、账号冷却状态；
3. 在本机启动一个只监听 `127.0.0.1` 的 OpenAI 兼容反代，把对话请求按账号轮换
   转发到 `https://copilot.tencent.com`，并把模型注册进「模型」页。

WorkBuddy 没有公开 API。协议来自对桌面端行为的复刻：旧版插件
`@poietica/workbuddy-client` 与 magpie（yetone/magpie、magpie-community/plugins）
是唯一参考，上游改动可能让它失效。

---

## 页面

**设置 → 反向代理**（`/settings/proxy`，命令面板搜 `proxy`）：

- **账号**：每个账号一行，显示套餐、积分条、即将过期积分、签到结果；行内动作是
  设为首选、重新登录、签到、移除。表头右侧是「刷新积分」，卡片底部是
  「添加 WorkBuddy 账号」。
- **反代**：启用开关、本地端点、模型服务商状态（可重新注册）、每日自动签到开关。
- 登录对话框自动打开系统浏览器，可再次打开或复制链接；成功后自动关闭。
- 移除账号需要确认。

界面度量与旧版一致（720 DIP 设置列、SettingsGroup 卡片、11/13px 文案、
蓝色积分条、金色首选星标）。

---

## 本地端点

```
http://127.0.0.1:<随机端口>/p/<每进程随机口令>/v1
```

只绑定 loopback；口令每次启动重新生成，并写回模型配置的 Base URL。路由：

| 路径 | 行为 |
| --- | --- |
| `GET /health` | `{"ok":true}` |
| `GET /models` | OpenAI `list`，列出可用的对话模型 |
| `POST /chat/completions` | 转发到 WorkBuddy，流式（SSE）原样回传 |
| `/images/*` | `400`：反代只提供对话 |
| 其它 | `404` JSON |

`/chat/completions` 的请求体会先做与旧插件相同的准备：

- `max_completion_tokens` → `max_tokens`，`developer` → `system`；
- 没有 system 消息时补 `You are a helpful assistant.`；
- 把 WorkBuddy 会按「未授权渠道」拒绝的客户端开场白改写为等价措辞；
- 工具名非法字符替换为 `_`，参数 schema 收敛为 DeepSeek/Kimi 接受的对象；
- 对象形式的 `tool_choice` 转成字符串；
- 从实时模型目录补默认思考档位（`reasoning_effort`）；
- 写入桌面端的 `X-Conversation-ID / X-Request-ID / X-Conversation-Request-ID`；
- 按会话、账号、模型保存并在下一轮回放思考签名（`extra_fields`），签名被拒时
  摘掉重发一次；
- gzip 压缩请求体。

回复侧移除 `content-encoding` 等私有头，修补 SSE 里空 `tool_calls`、
空 `reasoning_content`、`finish_reason:""`，并把工具名还原。

### 账号轮换

一次对话请求按下面的顺序选号（与旧版 `Smart` 策略一致）：

1. 用量分档（≥90% / ≥98% 排后）、积分最早到期、已用比例、首选、创建时间；
2. 同一会话黏住上次答出来的账号（5 分钟），只为保住上游前缀缓存；
3. 失效的排后，冷却中的最后；全部冷却时每分钟放一个号去探路，否则回
   `429 + Retry-After`；一个号都没有才回 `401 not_signed_in`。

失败分类：`401` 登录失效、`403/11140` 风控受限、`429/14018` 积分用尽、
`429` 限流、`400/11133` 模型侧状态、`5xx/408` 上游故障。受限不再换号，
模型侧状态换号但无人休息；其余按 1 分钟起指数退避（上限 30/10 分钟），
上游写了重置时刻就以它为准。

---

## 模型注册

反代启动后，每个对话模型注册为一个普通模型配置：

```
WorkBuddy · GLM-5.3
kind   openai
base   http://127.0.0.1:<port>/p/<secret>/v1
model  glm-5.3
key    workbuddy（反代忽略）
```

配置 ID 记在插件存储里，下次启动改同一批行的 Base URL，不会重复添加；
关闭反代时删除这批配置。注册不会改变当前默认模型。

---

## 存储与进程

所有状态在 SQLite 的 `plugin_state` 表中，插件 ID 为 `workbuddy`：

| key | 内容 |
| --- | --- |
| `accounts` | 账号数组（令牌、套餐、积分缓存、休息状态、签到记录） |
| `proxy_enabled` / `auto_checkin` | 开关，默认 `1` |
| `preferred_account_id` | 首选账号 |
| `provider_registered` | 是否已注册模型 |
| `profile_ids` | 注册出来的模型配置 ID |

签到按北京时间换日，跟随应用运行每 5 分钟检查一次；失败 30 分钟后重试，
中午前拿到的「不参与 / 未开放」也会重试。应用启动时立即检查一次。

---

## 代码

| 文件 | 职责 |
| --- | --- |
| `internal/bundled/workbuddy/client.go` | 站点常量、登录、令牌刷新、模型目录、积分、签到 |
| `internal/bundled/workbuddy/chat.go` | 请求改写、400 恢复、SSE 修补、失败分类 |
| `internal/bundled/workbuddy/session.go` | 单账号通道：刷新、401 重试、发送 |
| `internal/bundled/workbuddy/proxy.go` | 本地 HTTP 端点与轮换 |
| `internal/bundled/workbuddy/service.go` | 账号、休息、黏号、签到循环、模型注册 |
| `internal/bundled/workbuddy/repo.go` | `workbuddy_state` 读写 |
| `internal/bundled/workbuddy/module.go` | 模块契约：Name/Migrations/Start/Stop |
| `internal/bundled/workbuddy/view.go` | 设置页、登录与移除对话框（只用设计令牌） |
| `internal/app/bundled.go` | 组合根里唯一的装配点：服务、页面、模型注册 |

测试：`go test ./internal/bundled/workbuddy/ ./internal/app/`。协议单测用 `httptest`
指向 `newClient(server.URL)`，不访问真实 WorkBuddy。
