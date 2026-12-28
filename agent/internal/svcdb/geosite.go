package svcdb

import (
	"os"
	"strings"
)

type geositeMeta struct {
	ID       string
	Name     string
	Category string
	IconHost string
	Priority int
}

// Curated mapping from standard v2fly / MetaCubeX GeoSite.dat country codes
// to human-readable service identities. Higher Priority wins when a domain
// appears in multiple lists (e.g. youtube > google, wechat > tencent).
var geositeCatalog = map[string]geositeMeta{
	// Speedtest & Network Infrastructure
	"speedtest":    {ID: "speedtest", Name: "网络测速 (Speedtest)", Category: "网络基础设施", IconHost: "speedtest.net", Priority: 96},
	"cloudflare":   {ID: "cloudflare", Name: "Cloudflare", Category: "云服务与基础", IconHost: "cloudflare.com", Priority: 60},
	"fastly":       {ID: "fastly", Name: "Fastly CDN", Category: "云服务与基础", IconHost: "fastly.com", Priority: 55},
	"akamai":       {ID: "akamai", Name: "Akamai CDN", Category: "云服务与基础", IconHost: "akamai.com", Priority: 50},
	"tailscale":    {ID: "tailscale", Name: "Tailscale / Headscale", Category: "自建与内网", IconHost: "tailscale.com", Priority: 90},

	// AI / LLM (highest priority over parent cloud companies)
	"openai":          {ID: "openai", Name: "OpenAI / ChatGPT", Category: "AI / LLM", IconHost: "openai.com", Priority: 98},
	"anthropic":       {ID: "anthropic", Name: "Claude / Anthropic", Category: "AI / LLM", IconHost: "anthropic.com", Priority: 98},
	"google-gemini":   {ID: "google-ai", Name: "Google Gemini / AI", Category: "AI / LLM", IconHost: "google.com", Priority: 98},
	"deepseek":        {ID: "deepseek", Name: "DeepSeek", Category: "AI / LLM", IconHost: "deepseek.com", Priority: 98},
	"xai":             {ID: "xai", Name: "xAI / Grok", Category: "AI / LLM", IconHost: "x.ai", Priority: 98},
	"cursor":          {ID: "cursor", Name: "Cursor", Category: "AI / LLM", IconHost: "cursor.com", Priority: 98},
	"perplexity":      {ID: "ai-other", Name: "AI 工具与模型平台", Category: "AI / LLM", IconHost: "openai.com", Priority: 95},
	"huggingface":     {ID: "ai-other", Name: "AI 工具与模型平台", Category: "AI / LLM", IconHost: "openai.com", Priority: 95},
	"category-ai-!cn": {ID: "ai-other", Name: "AI 工具与模型平台", Category: "AI / LLM", IconHost: "openai.com", Priority: 85},
	"category-ai-cn":  {ID: "ai-other", Name: "AI 工具与模型平台", Category: "AI / LLM", IconHost: "openai.com", Priority: 85},

	// Video & Streaming
	"youtube":    {ID: "youtube", Name: "YouTube", Category: "视频与流媒体", IconHost: "youtube.com", Priority: 95},
	"netflix":    {ID: "netflix", Name: "Netflix / 海外流媒体", Category: "视频与流媒体", IconHost: "netflix.com", Priority: 95},
	"disney":     {ID: "netflix", Name: "Netflix / 海外流媒体", Category: "视频与流媒体", IconHost: "netflix.com", Priority: 92},
	"hbo":        {ID: "netflix", Name: "Netflix / 海外流媒体", Category: "视频与流媒体", IconHost: "netflix.com", Priority: 92},
	"bilibili":   {ID: "bilibili", Name: "Bilibili / B站", Category: "视频与流媒体", IconHost: "bilibili.com", Priority: 95},
	"iqiyi":      {ID: "iqiyi", Name: "爱奇艺", Category: "视频与流媒体", IconHost: "iqiyi.com", Priority: 95},
	"youku":      {ID: "youku", Name: "优酷视频", Category: "视频与流媒体", IconHost: "youku.com", Priority: 95},
	"hunantv":    {ID: "mgtv", Name: "芒果 TV", Category: "视频与流媒体", IconHost: "mgtv.com", Priority: 95},
	"douyin":     {ID: "douyin", Name: "抖音 / TikTok", Category: "视频与流媒体", IconHost: "douyin.com", Priority: 92},
	"tiktok":     {ID: "douyin", Name: "抖音 / TikTok", Category: "视频与流媒体", IconHost: "douyin.com", Priority: 92},
	"kuaishou":   {ID: "kuaishou", Name: "快手", Category: "视频与流媒体", IconHost: "kuaishou.com", Priority: 92},
	"twitch":     {ID: "live-streaming", Name: "直播平台 (虎牙/斗鱼/Twitch)", Category: "视频与流媒体", IconHost: "twitch.tv", Priority: 92},
	"huya":       {ID: "live-streaming", Name: "直播平台 (虎牙/斗鱼/Twitch)", Category: "视频与流媒体", IconHost: "twitch.tv", Priority: 92},
	"douyu":      {ID: "live-streaming", Name: "直播平台 (虎牙/斗鱼/Twitch)", Category: "视频与流媒体", IconHost: "twitch.tv", Priority: 92},
	"spotify":    {ID: "spotify", Name: "Spotify", Category: "音乐与音频", IconHost: "spotify.com", Priority: 95},
	"ximalaya":   {ID: "music-cn", Name: "音乐与音频", Category: "音乐与音频", IconHost: "music.163.com", Priority: 90},
	"plex":       {ID: "emby-plex", Name: "Emby / Plex / 影视元数据", Category: "视频与流媒体", IconHost: "emby.media", Priority: 90},
	"douban":     {ID: "emby-plex", Name: "Emby / Plex / 影视元数据", Category: "视频与流媒体", IconHost: "emby.media", Priority: 85},
	"category-pt": {ID: "pt-moviepilot", Name: "PT 站点 / MoviePilot", Category: "影视与下载", IconHost: "homelab.lan", Priority: 90},

	// Social & Communication
	"wechat":      {ID: "wechat", Name: "微信 / WeChat", Category: "社交与通讯", IconHost: "weixin.qq.com", Priority: 90},
	"telegram":    {ID: "telegram", Name: "Telegram", Category: "社交与通讯", IconHost: "telegram.org", Priority: 95},
	"twitter":     {ID: "x-twitter", Name: "X / Twitter", Category: "社交与通讯", IconHost: "x.com", Priority: 95},
	"xiaohongshu": {ID: "xiaohongshu", Name: "小红书", Category: "社交与通讯", IconHost: "xiaohongshu.com", Priority: 95},
	"weibo":       {ID: "weibo", Name: "微博 / 新浪", Category: "社交与通讯", IconHost: "weibo.com", Priority: 90},
	"sina":        {ID: "weibo", Name: "微博 / 新浪", Category: "社交与通讯", IconHost: "weibo.com", Priority: 85},
	"zhihu":       {ID: "zhihu", Name: "知乎", Category: "社交与通讯", IconHost: "zhihu.com", Priority: 92},
	"discord":     {ID: "discord", Name: "Discord", Category: "社交与通讯", IconHost: "discord.com", Priority: 95},
	"reddit":      {ID: "reddit", Name: "Reddit", Category: "社交与通讯", IconHost: "reddit.com", Priority: 95},
	"instagram":   {ID: "meta", Name: "Instagram / Meta", Category: "社交与通讯", IconHost: "instagram.com", Priority: 92},
	"facebook":    {ID: "meta", Name: "Instagram / Meta", Category: "社交与通讯", IconHost: "instagram.com", Priority: 90},
	"whatsapp":    {ID: "meta", Name: "Instagram / Meta", Category: "社交与通讯", IconHost: "instagram.com", Priority: 90},
	"v2ex":        {ID: "tech-forum", Name: "技术社区 (NodeSeek/V2EX/Linux.do)", Category: "社交与通讯", IconHost: "nodeseek.com", Priority: 90},

	// Developer, Package Managers & Hardware Drivers
	"github":          {ID: "github", Name: "GitHub", Category: "开发与代码", IconHost: "github.com", Priority: 95},
	"gitlab":          {ID: "vscode-dev", Name: "VS Code / Copilot / IDE", Category: "开发与代码", IconHost: "visualstudio.com", Priority: 90},
	"jetbrains":       {ID: "vscode-dev", Name: "VS Code / Copilot / IDE", Category: "开发与代码", IconHost: "visualstudio.com", Priority: 90},
	"docker":          {ID: "docker", Name: "Docker / 容器镜像", Category: "开发与代码", IconHost: "docker.com", Priority: 95},
	"pypi":            {ID: "python-pypi", Name: "Python / PyPI", Category: "开发与代码", IconHost: "pypi.org", Priority: 95},
	"python":          {ID: "python-pypi", Name: "Python / PyPI", Category: "开发与代码", IconHost: "pypi.org", Priority: 90},
	"debian":          {ID: "linux-repos", Name: "Linux / PVE / 开源软件源", Category: "开发与代码", IconHost: "debian.org", Priority: 92},
	"ubuntu":          {ID: "linux-repos", Name: "Linux / PVE / 开源软件源", Category: "开发与代码", IconHost: "debian.org", Priority: 92},
	"archlinux":       {ID: "linux-repos", Name: "Linux / PVE / 开源软件源", Category: "开发与代码", IconHost: "debian.org", Priority: 92},
	"homebrew":        {ID: "linux-repos", Name: "Linux / PVE / 开源软件源", Category: "开发与代码", IconHost: "debian.org", Priority: 92},
	"golang":          {ID: "linux-repos", Name: "Linux / PVE / 开源软件源", Category: "开发与代码", IconHost: "debian.org", Priority: 90},
	"npm":             {ID: "npm-vercel", Name: "npm / Vercel / 开发工具", Category: "开发与代码", IconHost: "vercel.com", Priority: 92},
	"vercel":          {ID: "npm-vercel", Name: "npm / Vercel / 开发工具", Category: "开发与代码", IconHost: "vercel.com", Priority: 92},
	"nvidia":          {ID: "nvidia", Name: "NVIDIA 驱动与 CUDA", Category: "系统与驱动", IconHost: "nvidia.com", Priority: 95},
	"intel":           {ID: "hardware-vendor", Name: "硬件厂商 (Sony/技嘉/Intel/AMD)", Category: "系统与驱动", IconHost: "sony.com", Priority: 85},
	"amd":             {ID: "hardware-vendor", Name: "硬件厂商 (Sony/技嘉/Intel/AMD)", Category: "系统与驱动", IconHost: "sony.com", Priority: 85},
	"sony":            {ID: "hardware-vendor", Name: "硬件厂商 (Sony/技嘉/Intel/AMD)", Category: "系统与驱动", IconHost: "sony.com", Priority: 85},
	"synology":        {ID: "hardware-vendor", Name: "硬件厂商 (Sony/技嘉/Intel/AMD)", Category: "系统与驱动", IconHost: "sony.com", Priority: 85},

	// Shopping, Travel, Banking & Life
	"taobao":           {ID: "taobao-alipay", Name: "淘宝 / 支付宝", Category: "购物与生活", IconHost: "taobao.com", Priority: 90},
	"tmall":            {ID: "taobao-alipay", Name: "淘宝 / 支付宝", Category: "购物与生活", IconHost: "taobao.com", Priority: 90},
	"alipay":           {ID: "taobao-alipay", Name: "淘宝 / 支付宝", Category: "购物与生活", IconHost: "taobao.com", Priority: 90},
	"jd":               {ID: "jd", Name: "京东", Category: "购物与生活", IconHost: "jd.com", Priority: 92},
	"pinduoduo":        {ID: "pdd", Name: "拼多多", Category: "购物与生活", IconHost: "pinduoduo.com", Priority: 92},
	"meituan":          {ID: "meituan", Name: "美团 / 点评 / 外卖", Category: "购物与生活", IconHost: "meituan.com", Priority: 92},
	"dianping":         {ID: "meituan", Name: "美团 / 点评 / 外卖", Category: "购物与生活", IconHost: "meituan.com", Priority: 92},
	"eleme":            {ID: "meituan", Name: "美团 / 点评 / 外卖", Category: "购物与生活", IconHost: "meituan.com", Priority: 92},
	"didi":             {ID: "didi", Name: "滴滴出行", Category: "出行与生活", IconHost: "didiglobal.com", Priority: 92},
	"ctrip":            {ID: "travel", Name: "出行与票务 (12306/携程/航旅)", Category: "出行与生活", IconHost: "ctrip.com", Priority: 90},
	"12306":            {ID: "travel", Name: "出行与票务 (12306/携程/航旅)", Category: "出行与生活", IconHost: "ctrip.com", Priority: 90},
	"sf-express":       {ID: "logistics", Name: "快递与物流 (顺丰/菜鸟)", Category: "出行与生活", IconHost: "sf-express.com", Priority: 90},
	"cainiao":          {ID: "logistics", Name: "快递与物流 (顺丰/菜鸟)", Category: "出行与生活", IconHost: "sf-express.com", Priority: 90},
	"tesla":            {ID: "tesla", Name: "特斯拉 / Tesla", Category: "出行与生活", IconHost: "tesla.com", Priority: 92},
	"category-bank-cn": {ID: "banking", Name: "银行与金融", Category: "金融与支付", IconHost: "alipay.com", Priority: 85},
	"qidian":           {ID: "reading", Name: "起点读书 / 阅文", Category: "学习与阅读", IconHost: "qidian.com", Priority: 90},

	// Gaming
	"steam":       {ID: "steam", Name: "Steam", Category: "游戏与下载", IconHost: "steampowered.com", Priority: 95},
	"epicgames":   {ID: "gaming", Name: "游戏平台", Category: "游戏与下载", IconHost: "playstation.com", Priority: 92},
	"playstation": {ID: "gaming", Name: "游戏平台", Category: "游戏与下载", IconHost: "playstation.com", Priority: 92},
	"nintendo":    {ID: "gaming", Name: "游戏平台", Category: "游戏与下载", IconHost: "playstation.com", Priority: 92},
	"blizzard":    {ID: "gaming", Name: "游戏平台", Category: "游戏与下载", IconHost: "playstation.com", Priority: 92},
	"riot":        {ID: "gaming", Name: "游戏平台", Category: "游戏与下载", IconHost: "playstation.com", Priority: 92},
	"mihoyo":      {ID: "gaming", Name: "游戏平台", Category: "游戏与下载", IconHost: "playstation.com", Priority: 92},
	"netease":     {ID: "netease", Name: "网易 / 网易游戏", Category: "游戏与服务", IconHost: "netease.com", Priority: 85},

	// Cloud & Productivity / Smart Home
	"feishu":       {ID: "feishu", Name: "飞书 / Lark", Category: "云服务与办公", IconHost: "feishu.cn", Priority: 92},
	"dingtalk":     {ID: "dingtalk", Name: "钉钉", Category: "云服务与办公", IconHost: "dingtalk.com", Priority: 92},
	"notion":       {ID: "notion", Name: "Notion", Category: "云服务与办公", IconHost: "notion.so", Priority: 92},
	"dropbox":      {ID: "cloud-drive", Name: "网盘与云存储", Category: "云服务与办公", IconHost: "alipan.com", Priority: 90},
	"aliyun":       {ID: "aliyun", Name: "阿里云 / 阿里系基础", Category: "云服务与基础", IconHost: "aliyun.com", Priority: 50},
	"alibaba":      {ID: "aliyun", Name: "阿里云 / 阿里系基础", Category: "云服务与基础", IconHost: "aliyun.com", Priority: 40},
	"aws":          {ID: "aws", Name: "AWS / Amazon", Category: "云服务与基础", IconHost: "amazonaws.com", Priority: 55},
	"amazon":       {ID: "aws", Name: "AWS / Amazon", Category: "云服务与基础", IconHost: "amazonaws.com", Priority: 45},
	"google":       {ID: "google", Name: "Google 服务", Category: "云服务与搜索", IconHost: "google.com", Priority: 40},
	"apple":        {ID: "apple", Name: "Apple / iCloud", Category: "Apple / iCloud", IconHost: "apple.com", Priority: 45},
	"icloud":       {ID: "apple", Name: "Apple / iCloud", Category: "Apple / iCloud", IconHost: "apple.com", Priority: 50},
	"microsoft":    {ID: "microsoft", Name: "Microsoft / Office", Category: "云服务与办公", IconHost: "microsoft.com", Priority: 45},
	"tencent":      {ID: "tencent", Name: "腾讯 / 腾讯云", Category: "云服务与基础", IconHost: "tencent.com", Priority: 40},
	"bytedance":    {ID: "bytedance", Name: "字节跳动", Category: "云服务与基础", IconHost: "bytedance.com", Priority: 40},
	"baidu":        {ID: "baidu", Name: "百度服务", Category: "云服务与搜索", IconHost: "baidu.com", Priority: 45},
	"huawei":       {ID: "huawei", Name: "华为云 / 华为服务", Category: "云服务与基础", IconHost: "huawei.com", Priority: 50},
	"xiaomi":       {ID: "xiaomi", Name: "小米 / 米家", Category: "智能家居 / IoT", IconHost: "xiaomi.com", Priority: 80},
	"midea":        {ID: "midea", Name: "美的美居 / 智能家电", Category: "智能家居 / IoT", IconHost: "midea.com", Priority: 85},
	"tuya":         {ID: "smarthome", Name: "智能家居与穿戴", Category: "智能家居 / IoT", IconHost: "tuya.com", Priority: 85},
	"category-dev": {ID: "npm-vercel", Name: "开发与开源服务", Category: "开发与代码", IconHost: "github.com", Priority: 30},
}

type geositeIndex struct {
	full   map[string]geositeMeta
	suffix map[string]geositeMeta
	codes  int
	rules  int
}

func (g *geositeIndex) lookup(host string) (geositeMeta, bool) {
	if g == nil {
		return geositeMeta{}, false
	}
	if m, ok := g.full[host]; ok {
		return m, true
	}
	// Walk labels from most-specific to least-specific (e.g. a.b.c -> b.c -> c)
	best := geositeMeta{}
	found := false
	cur := host
	for {
		if m, ok := g.suffix[cur]; ok {
			if !found || m.Priority > best.Priority {
				best = m
				found = true
			}
		}
		idx := strings.IndexByte(cur, '.')
		if idx < 0 {
			break
		}
		cur = cur[idx+1:]
	}
	return best, found
}

// loadGeoSiteFile decodes a standard V2Ray/Mihomo GeoSite.dat protobuf file
// without pulling in google.golang.org/protobuf.
func loadGeoSiteFile(path string) (*geositeIndex, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	idx := &geositeIndex{
		full:   make(map[string]geositeMeta, 2048),
		suffix: make(map[string]geositeMeta, 16384),
	}
	pos := 0
	for pos < len(raw) {
		fieldNum, wireType, n := readTag(raw[pos:])
		if n <= 0 {
			break
		}
		pos += n
		if fieldNum == 1 && wireType == 2 {
			msg, m := readBytes(raw[pos:])
			if m <= 0 {
				break
			}
			pos += m
			parseGeoSiteEntry(msg, idx)
		} else {
			skip := skipField(raw[pos:], wireType)
			if skip <= 0 {
				break
			}
			pos += skip
		}
	}
	return idx, nil
}

func parseGeoSiteEntry(buf []byte, idx *geositeIndex) {
	// First pass: extract country_code (field 1)
	var code string
	pos := 0
	for pos < len(buf) {
		fieldNum, wireType, n := readTag(buf[pos:])
		if n <= 0 {
			return
		}
		pos += n
		if fieldNum == 1 && wireType == 2 {
			b, m := readBytes(buf[pos:])
			if m <= 0 {
				return
			}
			code = strings.ToLower(strings.TrimSpace(string(b)))
			break
		}
		skip := skipField(buf[pos:], wireType)
		if skip <= 0 {
			return
		}
		pos += skip
	}
	meta, wanted := geositeCatalog[code]
	if !wanted {
		return
	}
	idx.codes++

	// Second pass: extract Domain entries (field 2)
	pos = 0
	for pos < len(buf) {
		fieldNum, wireType, n := readTag(buf[pos:])
		if n <= 0 {
			return
		}
		pos += n
		if fieldNum == 2 && wireType == 2 {
			msg, m := readBytes(buf[pos:])
			if m <= 0 {
				return
			}
			pos += m
			dType, val := parseDomainEntry(msg)
			val = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(val), "."))
			if val == "" || strings.ContainsAny(val, " /\\*?[]") {
				continue
			}
			switch dType {
			case 2: // Domain (suffix)
				if prev, ok := idx.suffix[val]; !ok || meta.Priority > prev.Priority {
					idx.suffix[val] = meta
				}
				idx.rules++
			case 3: // Full (exact)
				if prev, ok := idx.full[val]; !ok || meta.Priority > prev.Priority {
					idx.full[val] = meta
				}
				idx.rules++
			}
		} else {
			skip := skipField(buf[pos:], wireType)
			if skip <= 0 {
				return
			}
			pos += skip
		}
	}
}

func parseDomainEntry(buf []byte) (uint64, string) {
	var dType uint64
	var val string
	pos := 0
	for pos < len(buf) {
		fieldNum, wireType, n := readTag(buf[pos:])
		if n <= 0 {
			break
		}
		pos += n
		switch {
		case fieldNum == 1 && wireType == 0:
			v, m := readVarint(buf[pos:])
			if m <= 0 {
				return dType, val
			}
			dType = v
			pos += m
		case fieldNum == 2 && wireType == 2:
			b, m := readBytes(buf[pos:])
			if m <= 0 {
				return dType, val
			}
			val = string(b)
			pos += m
		default:
			skip := skipField(buf[pos:], wireType)
			if skip <= 0 {
				return dType, val
			}
			pos += skip
		}
	}
	return dType, val
}

func readVarint(b []byte) (uint64, int) {
	var x uint64
	for i := 0; i < len(b) && i < 10; i++ {
		c := b[i]
		x |= uint64(c&0x7f) << (7 * i)
		if c < 0x80 {
			return x, i + 1
		}
	}
	return 0, 0
}

func readTag(b []byte) (uint64, uint64, int) {
	v, n := readVarint(b)
	if n <= 0 {
		return 0, 0, 0
	}
	return v >> 3, v & 7, n
}

func readBytes(b []byte) ([]byte, int) {
	l, n := readVarint(b)
	if n <= 0 || l > uint64(len(b)-n) {
		return nil, 0
	}
	return b[n : n+int(l)], n + int(l)
}

func skipField(b []byte, wireType uint64) int {
	switch wireType {
	case 0:
		_, n := readVarint(b)
		return n
	case 1:
		if len(b) < 8 {
			return 0
		}
		return 8
	case 2:
		_, n := readBytes(b)
		return n
	case 5:
		if len(b) < 4 {
			return 0
		}
		return 4
	default:
		return 0
	}
}
