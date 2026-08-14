package store

// SeedApps 是 MVP 阶段的内置产品数据，与前端 mock 期数据一致。
// 接入管理后台上架功能后，此种子仅用于首次空库初始化。
var SeedApps = []App{
	{
		Slug:                "sujiya",
		Name:                "速记鸭",
		Category:            "效率工具",
		Tagline:             "把灵感一秒变成笔记。",
		Description:         "速记鸭常驻系统托盘，一键唤起、随手记录，支持全文搜索与本地存储。不打扰、不联网，你的想法只属于你。",
		Price:               68,
		Accent:              "#FF9F0A",
		DownloadURL:         "https://cdn.example.com/apps/sujiya/latest/windows",
		OnSale:              true,
		ActivationLimit:     2,
		DefaultLicenseLevel: "pro",
		Features: []Feature{
			{Title: "一键唤起，秒速记录", Text: "全局快捷键随时呼出速记窗口，打完字按回车即存，不打断你正在做的事。"},
			{Title: "全文搜索，即搜即得", Text: "本地索引毫秒级检索，关键词高亮，上千条笔记也能瞬间找到。"},
			{Title: "数据完全本地", Text: "所有笔记保存在本机，不上传、不同步，隐私由你完全掌控。"},
		},
	},
	{
		Slug:                "jianqiexia",
		Name:                "剪贴侠",
		Category:            "效率工具",
		Tagline:             "剪贴板历史，随取随用。",
		Description:         "剪贴侠默默记录你复制过的文字、图片与文件，需要时一键回溯。告别反复切换窗口重新复制的日子。",
		Price:               48,
		Accent:              "#30D158",
		DownloadURL:         "https://cdn.example.com/apps/jianqiexia/latest/windows",
		OnSale:              true,
		ActivationLimit:     2,
		DefaultLicenseLevel: "pro",
		Features: []Feature{
			{Title: "复制过的，都还在", Text: "自动保存最近 500 条剪贴板记录，文字、图片、文件路径统统留得住。"},
			{Title: "快捷键直达历史", Text: "一个快捷键呼出历史面板，输入关键词过滤，回车即再次复制。"},
			{Title: "安静且轻量", Text: "常驻内存不足 50MB，无广告无弹窗，只在你需要时出现。"},
		},
	},
}
