# 插件

插件是 `plugin.json` 清单加一个 wasip1 reactor 模块。宿主用 wazero 为每个插件建立独立实例，
在首次调用时激活，逐调用校验权限；清单在执行前完成解析与校验，因此安装前可以完整审阅。

插件可以贡献工具、命令、插槽、设置、技能、子代理、主题、hooks 与 MCP 服务器。
界面输出是声明式树，由宿主在 UI 线程渲染，插件代码不接触控件与事件循环。

---

## 1. 目录与生命周期

```
<data>/plugins/<id>/
  plugin.json
  plugin.wasm
  schemas/<tool>.json
  locales/{en,zh-Hans}.json     # 可选，清单文案
  skills/ agents/ themes/        # 可选，按清单 glob 发现
```

- 启动时扫描 `<data>/plugins/*`；禁用插件保留在列表中但不激活。
- 启用后首次调用创建实例，之后复用一个 worker；工具、面板、后台调用按三级优先级串行。
- 3 秒轮询监视文件变化，变更的包重新加载，删除的包移除。
- 连续 3 次失败自动停用并记录错误；卸载删除目录、键值数据与授权记录。
- 新增权限的版本进入待确认状态，用户批准前不会运行。
- `go run ./scripts/buildplugins` 把 `examples/plugins` 构建到 `build/plugins`，可直接作为插件目录。

---

## 2. 清单

```json
{
  "id": "example.greet",
  "name": "Greeting",
  "version": "1.0.0",
  "description": "一个工具和一条命令",
  "author": "Veylo examples",
  "engines": { "veylo": ">=2.0", "api": 1 },
  "main": "plugin.wasm",
  "permissions": ["agent:tools", "ui:commands"],
  "contributes": {
    "tools": [{
      "name": "greet",
      "description": "按名字打招呼",
      "effects": ["read"],
      "schema": "schemas/greet.json"
    }],
    "commands": [{ "id": "example.greet.hello", "title": "Say hello" }]
  }
}
```

| 字段 | 必填 | 规则 |
| --- | --- | --- |
| `id` | 是 | 小写点分标识（`acme.github`），最长 64；作为命令、插槽、设置的前缀 |
| `name` | 是 | 显示名；可用 `%key%` 引用本地化文案 |
| `version` | 是 | `major.minor.patch` |
| `description` / `author` | 否 | 显示信息；描述同样支持 `%key%` |
| `engines.api` | 是 | 必须等于宿主 ABI 版本（当前 1） |
| `engines.veylo` | 否 | 应用版本范围，不满足时拒绝加载 |
| `main` | 视贡献 | `.wasm` 文件；工具、命令、插槽与 hooks 必须提供，纯清单插件可省略 |
| `permissions` | 否 | 见第 3 节；`net:*` 必须写明主机 |
| `contributes` | 否 | 见第 4 节 |

校验规则：

- 工具名 `[a-z][a-z0-9_]{0,63}`，必须声明效果，`schema` 指向包内 JSON 文件。
- 命令 ID 以 `<id>.` 开头；插槽贡献 ID 同样带前缀；dock 面板必须有标题。
- 设置键以 `<id>.` 开头，类型为 `string`、`int`、`bool` 或带 `values` 的 `enum`。
- 技能、子代理、主题的 glob 必须留在插件目录内。
- 插件 ID 的最后一段不能是 `mcp` 或内置工具名。
- `locales/<lang>.json` 提供 `key → 文案`；清单中的 `%key%` 按当前语言解析，`en` 为兜底。

---

## 3. 权限

权限是授权与运行时检查的共同依据。清单声明后，宿主在每次调用对应函数时检查。

| 权限 | 解锁 |
| --- | --- |
| `agent:tools` | 注册工具 |
| `agent:hooks` | 注册 hooks |
| `ui:panel` | 贡献插槽、面板失效通知 |
| `ui:commands` | 注册命令 |
| `storage` | 插件键值存储 |
| `secrets` | 读取宿主凭据 |
| `sessions:read` | 列出、读取会话 |
| `sessions:write` | 新建会话、发送消息 |
| `fs:read:plugin` | 读插件目录 |
| `fs:read:workspace` | 读工作区 |
| `fs:write:workspace` | 写工作区 |
| `net:<host>` | 访问指定主机；`*.example.com` 匹配子域，`net:*` 被拒绝 |
| `notify` | 桌面通知 |

`fs:write:workspace` 与 `fs:read:workspace` 会扩大工具声明的效果上限：插件拥有文件能力时，
其工具不能只声明 `read` 来绕过权限层。

---

## 4. 贡献

| 贡献 | 清单键 | 需要的权限 | 呈现位置 |
| --- | --- | --- | --- |
| 工具 | `tools` | `agent:tools` | 每轮 agent 工具集，走同一权限、hook 与超时管线 |
| 命令 | `commands` | `ui:commands` | 命令面板 |
| 插槽 | `slots` | `ui:panel` | 公开插槽；dock 面板、侧栏、状态栏、组合器与设置页 |
| 设置 | `settings` | 无 | 插件管理页，变更后重新激活插件 |
| 技能 | `skills` | 无 | 技能发现与系统提示目录 |
| 子代理 | `agents` | 无 | 子代理定义 |
| 主题 | `themes` | 无 | 主题注册表 |
| MCP 服务器 | `mcpServers` | 无 | MCP 管理器的服务器列表 |
| Hooks | `hooks` | `agent:hooks` | agent 生命周期事件 |

公开插槽：`shell.sidebar.section`、`shell.statusbar.item`、`shell.dock.panel`、
`conv.composer.slash`、`settings.page`。`when` 表达式由宿主同一套编译器校验。

工具声明：

```json
{
  "name": "save_snippet",
  "description": "保存片段",
  "effects": ["write"],
  "access": [{ "key": "snippets", "mode": "write" }],
  "concurrent": false,
  "deferred": true,
  "schema": "schemas/save_snippet.json"
}
```

效果取值为 `read`、`write`、`exec`、`network`、`external`、`outside`、`destructive`。
`outside` 需要 `fs:write:workspace`。工具可以通过 `tool_plan` 收窄效果并给出结构化目标、
Access、Tracking 与预览，但不能超过清单声明。插件工具的结果按不可信数据处理，并经过
schema 校验、权限规则与 hooks。

Hooks 事件：`SessionStart`、`UserPromptSubmit`、`PreToolUse`、`PostToolUse`、`PreCompact`、
`Stop`。插件 hook 可以拒绝、要求询问、在 `PreToolUse` 改写参数、注入上下文；放宽权限只由
用户级 hook 提供。

---

## 5. 宿主 API

插件通过 `pdk` 调用宿主函数。工具、命令、hooks 与面板回调共享同一组能力：

| 函数 | 权限 | 说明 |
| --- | --- | --- |
| `pdk.Log(level, message)` | 无 | 写应用日志，单行上限 4KB |
| `pdk.KVGet/KVSet/KVDelete/KVList` | `storage` | 插件私有键值，值上限 4MB |
| `pdk.SecretGet(key)` | `secrets` | 读取宿主凭据 |
| `pdk.ReadFile/WriteFile` | `fs:*` | 插件目录或工作区内；读上限 2MB，写上限 4MB，符号链接逃逸被拒绝 |
| `pdk.HTTPFetch(request)` | `net:<host>` | 只访问清单列出的主机，逐跳校验重定向，响应上限 4MB，20s 超时 |
| `pdk.Sessions/Session/Send` | `sessions:*` | 读取或操作会话 |
| `pdk.Notify(title, body)` | `notify` | 桌面通知 |
| `pdk.InvalidatePanel(id)` | `ui:panel` | 请求重渲染面板 |
| `pdk.Emit(name, payload)` | 无 | 发送插件事件 |

应用为宿主调用设置 10 秒上限；面板渲染另有 5 秒截止。超时或陷阱只终止该插件的实例。

---

## 6. ABI

模块导出：

| 导出 | 作用 |
| --- | --- |
| `veylo_abi()` | ABI 版本 |
| `veylo_init()` | 注册检查；未注册任何处理器即失败 |
| `veylo_alloc(size)` / `veylo_free(handle)` / `veylo_data(handle)` | 缓冲区句柄 |
| `veylo_host_result()` | 宿主结果缓冲区 |
| `veylo_invoke(fn, args)` | 调用处理器 |

`fn` 取值：`activate`、`deactivate`、`tool_plan`、`tool_call`、`command_run`、`hook`、
`panel_render`、`panel_action`、`event`。参数与返回值是 JSON；句柄存在的原因是 Go wasm
切片的地址不能保证切片存活，PDK 用表持有每个缓冲区，宿主只在调用边界使用句柄。

注册必须发生在包初始化阶段：reactor 模块不运行 `main`，`veylo_init` 会拒绝没有注册处理器的
模块。

---

## 7. Go PDK

```go
//go:build wasip1

package main

import (
    "encoding/json"

    "veylo/sdk/api"
    "veylo/sdk/pdk"
)

var _ = pdk.OnTool("greet", func(ctx pdk.Context, args json.RawMessage) (*api.ToolCallResult, error) {
    var in struct{ Name string `json:"name"` }
    if err := json.Unmarshal(args, &in); err != nil {
        return nil, err
    }
    return &api.ToolCallResult{Text: "Hello, " + in.Name + "!"}, nil
})

var _ = pdk.OnCommand("example.greet.hello", func(ctx pdk.Context) (*api.CommandRunResult, error) {
    return &api.CommandRunResult{Text: "Hello from " + ctx.ID}, nil
})

func main() {}
```

| 注册函数 | 回调 |
| --- | --- |
| `OnActivate` / `OnDeactivate` | 加载与卸载 |
| `OnTool` / `OnToolPlan` | 工具执行与效果声明 |
| `OnCommand` | 命令 |
| `OnPanel` / `OnPanelAction` | 面板渲染与动作 |
| `OnHook` | 生命周期 hook |
| `OnEvent` | 订阅公共 agent 事件 |

构建：

```bash
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o plugin.wasm .
```

`examples/plugins/greet` 是最小示例；`example.snippets` 展示键值存储、设置与 dock 面板；
`example.rust` 用 Rust PDK 实现同样的 ABI；`example.notes` 是纯清单插件，只提供技能、设置与主题。

Rust PDK 在 `sdk/rust`，导出宏为 `pdk::export_plugin!(handle)`，示例用
`cargo build --release --target wasm32-wasip1` 构建。

---

## 8. 面板

面板渲染返回 JSON 树，节点类型：`text`、`markdown`、`stack`、`row`、`card`、`divider`、
`spacer`、`button`、`input`、`textarea`、`select`、`checkbox`、`table`、`list`、`badge`、
`progress`、`image`。

```go
return &api.PanelResult{Title: "Snippets", Root: uischema.Node{
    Type: uischema.Stack,
    Children: []uischema.Node{
        {Type: uischema.Text, Text: "Saved snippets"},
        {Type: uischema.Button, ID: "reload", Text: "Reload", Action: &uischema.Action{Kind: "click"}},
    },
}}, nil
```

- 交互节点必须有稳定 `id`；宿主按键保存表单值，并把 `{panel, inputs, action}` 交给对应的
  `panel_action` 处理器。
- 树在 UI 线程只以快照形式出现；渲染在 worker 完成。超过 300ms 显示进度条，5 秒截止，
  连续 3 次失败暂停面板直到 Retry。
- 校验限制：2000 个节点、深度 32、每个节点文本 64KB、每个容器 512 个子节点；越界节点被裁剪
  或替换为提示，校验信息显示在面板上。
- `image` 只接受 `https:` 或 `data:` 源。
