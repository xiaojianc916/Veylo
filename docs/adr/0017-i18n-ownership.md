# ADR 0017: 国际化归属

应用只有一个生成的文案目录 internal/locales；设计系统用 ds 前缀，workbench 用 wb，功能各有前缀，archcheck 检查包只能调用自己前缀的函数。插件和 bundled 扩展自带运行时加载的目录。发给模型的提示词用英文、随代码版本化，不进文案目录。
