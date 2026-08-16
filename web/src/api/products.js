// 产品数据源：后端优先（GET /api/v1/apps），后端不可达时降级为本地数据，
// 保证前端独立可运行（纯静态预览场景）。
const localProducts = [
  {
    slug: 'sujiya',
    name: '速记鸭',
    category: '效率工具',
    tagline: '把灵感一秒变成笔记。',
    description:
      '速记鸭常驻系统托盘，一键唤起、随手记录，支持全文搜索与本地存储。不打扰、不联网，你的想法只属于你。',
    price: 68,
    accent: '#FF9F0A',
    coverImageUrl: '',
    downloadUrl: 'https://cdn.example.com/apps/sujiya/latest/windows', // TODO: 替换为 OSS/CDN 真实地址
    features: [
      {
        title: '一键唤起，秒速记录',
        text: '全局快捷键随时呼出速记窗口，打完字按回车即存，不打断你正在做的事。',
        imageUrl: ''
      },
      {
        title: '全文搜索，即搜即得',
        text: '本地索引毫秒级检索，关键词高亮，上千条笔记也能瞬间找到。',
        imageUrl: ''
      },
      {
        title: '数据完全本地',
        text: '所有笔记保存在本机，不上传、不同步，隐私由你完全掌控。',
        imageUrl: ''
      }
    ]
  },
  {
    slug: 'jianqiexia',
    name: '剪贴侠',
    category: '效率工具',
    tagline: '剪贴板历史，随取随用。',
    description:
      '剪贴侠默默记录你复制过的文字、图片与文件，需要时一键回溯。告别反复切换窗口重新复制的日子。',
    price: 48,
    accent: '#30D158',
    coverImageUrl: '',
    downloadUrl: 'https://cdn.example.com/apps/jianqiexia/latest/windows', // TODO: 替换为 OSS/CDN 真实地址
    features: [
      {
        title: '复制过的，都还在',
        text: '自动保存最近 500 条剪贴板记录，文字、图片、文件路径统统留得住。',
        imageUrl: ''
      },
      {
        title: '快捷键直达历史',
        text: '一个快捷键呼出历史面板，输入关键词过滤，回车即再次复制。',
        imageUrl: ''
      },
      {
        title: '安静且轻量',
        text: '常驻内存不足 50MB，无广告无弹窗，只在你需要时出现。',
        imageUrl: ''
      }
    ]
  }
]

export async function fetchApps() {
  try {
    const res = await fetch('/api/v1/apps')
    if (!res.ok) throw new Error(res.status)
    return await res.json()
  } catch {
    return [...localProducts]
  }
}

export async function fetchAppBySlug(slug) {
  try {
    const res = await fetch(`/api/v1/apps/${slug}`)
    if (res.status === 404) return null
    if (!res.ok) throw new Error(res.status)
    return await res.json()
  } catch {
    return localProducts.find((p) => p.slug === slug) ?? null
  }
}

// 最新版本号（详情页"活跃维护"信号）：暂无发布版本或后端不可达时返回 null，调用方静默隐藏
export async function fetchLatestVersion(slug) {
  try {
    const res = await fetch(`/api/v1/apps/${slug}/latest?platform=windows`)
    if (!res.ok) return null
    return await res.json()
  } catch {
    return null
  }
}
