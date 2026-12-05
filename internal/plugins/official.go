package plugins

// Official plugins are compiled into the binary and are not loaded from disk.
// They still show on the Plugins page like any other plugin, but their
// implementation lives in Go because they need the network, a local listener
// or the model list, which the JavaScript sandbox deliberately does not expose.

// Official is one built-in plugin's catalogue entry.
type Official struct {
	ID          string
	Name        string
	Version     string
	Description string
	// Settings is the settings route that opens its page.
	Settings string
}

// OfficialPlugins is every built-in plugin.
func OfficialPlugins() []Official {
	return []Official{
		{
			ID:      "workbuddy",
			Name:    "WorkBuddy 反向代理",
			Version: "1.0.0",
			Description: "官方内置：登录 WorkBuddy 账号，查看积分与每日签到，并注册一个只监听本机的 " +
				"OpenAI 兼容反代，把对话请求转发到 WorkBuddy。",
			Settings: "/settings/proxy",
		},
	}
}
