# WorkBuddy 反向代理

`workbuddy` 是编译进二进制的内置扩展，负责：

1. 在浏览器里登录 WorkBuddy（腾讯 CodeBuddy 桌面端）账号并保存令牌；
2. 读取套餐积分、每日签到与账号冷却状态；
3. 在本机启动只监听 `127.0.0.1` 的 OpenAI 兼容端点，把对话请求按账号轮换转发到
   `https://copilot.tencent.com`，并把可用模型注册进「模型」页。

WorkBuddy 没有公开 API，协议来自对桌面端行为的复刻，上游改动可能使其失效。

---

## 1. 设置页

**设置 → 反向代理**（`/settings/proxy`）：

- **账号**：每行显示套餐、积分条、即将过期积分与签到结果；行内动作是设为首选、重新登录、
  签到、移除。表头右侧是「刷新积分」，卡片底部是「添加 WorkBuddy 账号」。
- **反代**：启用开关、本地端点、模型服务商状态（可重新注册）、每日自动签到开关。
- 登录对话框打开系统浏览器，可再次打开或复制链接，成功后自动关闭。
- 移除账号需要确认。

页面使用设置页的既有结构与令牌：720 DIP 内容列、分组卡片、11/13 px 文案、蓝色积分条、
金色首选标记。

---

## 2. 本地端点

```
http://127.0.0.1:<随机端口>/p/<每次启动随机口令>/v1
```

只绑定 loopback；口令每次启动重新生成，并写回注册模型的 Base URL。

| 路径 | 行为 |
| --- | --- |
| `GET /health` | `{"ok":true}` |
| `GET /models` | OpenAI `list`，列出可用的对话模型 |
| `POST /chat/completions` | 转发到 WorkBuddy，SSE 流式原样回传 |
| `/images/*` | `400`：端点只提供对话 |
| 其它 | `404` JSON |

请求在转发前改写：

- `max_completion_tokens` → `max_tokens`，`developer` → `system`；
- 没有 system 消息时补 `You are a helpful assistant.`；
- 把会被 WorkBuddy 以「未授权渠道」拒绝的客户端开场白改写为等价措辞；
- 工具名非法字符替换为 `_`，参数 schema 收敛为上游接受的对象；
- 对象形式的 `tool_choice` 转成字符串；
- 从实时模型目录补默认思考档位（`reasoning_effort`）；
- 写入 `X-Conversation-ID`、`X-Request-ID`、`X-Conversation-Request-ID`；
- 按会话、账号、模型保存并在下一轮回放思考签名（`extra_fields`），签名被拒时摘掉重发一次；
- gzip 压缩请求体。

回复侧移除 `content-encoding` 等私有头，修补 SSE 中的空 `tool_calls`、空 `reasoning_content`、
`finish_reason: ""`，并把工具名还原。

### 账号轮换

一次对话请求按以下顺序选号：

1. 用量分档（≥90% / ≥98% 排后）、积分最早到期、已用比例、首选、创建时间；
2. 同一会话黏住上次成功的账号 5 分钟，保住上游前缀缓存；
3. 失效账号排后，冷却中的最后；全部冷却时每分钟放一个号探路，否则返回
   `429 + Retry-After`；没有任何账号时返回 `401 not_signed_in`。

失败分类：`401` 登录失效、`403/11140` 风控受限、`429/14018` 积分用尽、`429` 限流、
`400/11133` 模型侧状态、`5xx/408` 上游故障。受限不换号；模型侧状态换号但不休息；
其余按 1 分钟起指数退避（上限 30 / 10 分钟），上游给出重置时刻时以它为准。

---

## 3. 模型注册

端点启动后，每个对话模型注册为普通模型配置：

```
WorkBuddy · <模型名>
family  openai-chat
base    http://127.0.0.1:<port>/p/<secret>/v1
key     workbuddy（端点忽略）
```

配置 ID 记录在插件存储中；下次启动更新同一批配置的 Base URL，不重复添加；关闭端点时删除
这批配置。注册不改变当前默认模型。

---

## 4. 存储

所有状态在 `workbuddy_state` 表：

| key | 内容 |
| --- | --- |
| `accounts` | 账号数组：令牌、套餐、积分缓存、休息状态、签到记录 |
| `proxy_enabled` / `auto_checkin` | 开关，默认开启 |
| `preferred_account_id` | 首选账号 |
| `provider_registered` | 是否已注册模型 |
| `profile_ids` | 注册出的模型配置 ID |

签到按北京时间换日，应用运行期间每 5 分钟检查一次；失败 30 分钟后重试，中午前拿到
「不参与 / 未开放」也会重试。启动时立即检查一次。

---

## 5. 代码

| 文件 | 职责 |
| --- | --- |
| `internal/bundled/workbuddy/client.go` | 站点常量、登录、令牌刷新、模型目录、积分、签到 |
| `internal/bundled/workbuddy/chat.go` | 请求改写、400 恢复、SSE 修补、失败分类 |
| `internal/bundled/workbuddy/session.go` | 单账号通道：刷新、401 重试、发送 |
| `internal/bundled/workbuddy/proxy.go` | 本地 HTTP 端点与轮换 |
| `internal/bundled/workbuddy/service.go` | 账号、休息、黏号、签到循环、模型注册 |
| `internal/bundled/workbuddy/repo.go` | `workbuddy_state` 读写 |
| `internal/bundled/workbuddy/module.go` | 模块契约：Name / Migrations / Contribute / Start / Stop |
| `internal/bundled/workbuddy/view.go` | 设置页、登录与移除对话框 |
| `internal/app/bundled.go` | 组合根中的装配点：服务、页面、模型注册 |

测试：`go test ./internal/bundled/workbuddy/ ./internal/app/`。协议测试用 `httptest`
指向 `newClient(server.URL)`，不访问真实 WorkBuddy。
