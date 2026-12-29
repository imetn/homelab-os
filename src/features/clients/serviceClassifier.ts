import { tr } from "../../i18n/index.ts";
import { isPrivateDomain } from "../../engine/appCategory.ts";
import type { LiveServiceIdentity } from "../../engine/api/telemetryApi";
import type { AggDomainRow } from "./useClientLogs";

export interface ServiceIdentity {
  id: string;
  name: string;
  category: string;
  /** Representative host for DomainBrandIcon lookup */
  iconHost: string;
  source?: "custom" | "geosite" | "asn" | "builtin";
}

export interface AggServiceRow {
  id: string;
  name: string;
  category: string;
  iconHost: string;
  source?: "custom" | "geosite" | "asn" | "builtin";
  downBytes: number;
  upBytes: number;
  totalBytes: number;
  conns: number;
  proxyBytes: number;
  directBytes: number;
  domains: AggDomainRow[];
  lastSeenLabel: string;
}

function isIpOrCidr(host: string): boolean {
  if (/^\d{1,3}(?:\.\d{1,3}){3}(?:\/\d{1,2})?$/.test(host)) return true;
  if (host.includes(":")) return true;
  return false;
}

function isPublicDnsIp(host: string): boolean {
  const ip = host.split("/")[0];
  return (
    ip === "8.8.8.8" ||
    ip === "8.8.4.4" ||
    ip === "223.5.5.5" ||
    ip === "223.6.6.6" ||
    ip === "119.29.29.29" ||
    ip === "9.9.9.9" ||
    ip === "114.114.114.114"
  );
}

function isTelegramIp(host: string): boolean {
  const ip = host.split("/")[0];
  if (/^149\.154\.(16\d|17[0-5])\.\d{1,3}$/.test(ip)) return true;
  if (/^91\.108\.(4|5|6|7|8|9|10|11|12|13|14|15|16|17|18|19|20|21|22|23|56|57|58|59)\.\d{1,3}$/.test(ip)) return true;
  if (/^95\.161\.(6[4-9]|7\d)\.\d{1,3}$/.test(ip)) return true;
  return false;
}

function isCloudflareIp(host: string): boolean {
  const ip = host.split("/")[0];
  return ip === "1.1.1.1" || ip === "1.0.0.1" || /^104\.(1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3}$/.test(ip);
}

function isFastlyIp(host: string): boolean {
  const ip = host.split("/")[0];
  return /^151\.101\.\d{1,3}\.\d{1,3}$/.test(ip);
}

function isAppleIp(host: string): boolean {
  const ip = host.split("/")[0];
  return /^17\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(ip);
}

interface ServiceRule {
  id: string;
  name: string;
  category: string;
  iconHost: string;
  re: RegExp;
}

const SERVICE_RULES: ServiceRule[] = [
  // 测速服务（优先于 Apple / Cloudflare / 运营商）
  {
    id: "speedtest",
    name: tr("网络测速 (Speedtest / Apple)"),
    category: tr("网络基础设施"),
    iconHost: "speedtest.net",
    re: /(^|\.)(speedtest\.net|ooklaserver\.net|speedtestcustom\.com|speedtest\d*\.online\.sh\.cn|fast\.com|speed\.cloudflare\.com|mensura\.cdn-apple\.com)$/i,
  },

  // 公共 DNS / 基础网络 (DoH / IP 归属 / NTP / 证书 / AGPS)
  {
    id: "public-dns",
    name: tr("公共 DNS / NTP / 网络基础"),
    category: tr("网络基础设施"),
    iconHost: "cloudflare.com",
    re: /(^|\.)(alidns\.com|doh\.pub|dns\.google|dns\.quad9\.net|cloudflare-dns\.com|dns\.nextdns\.io|dnspod\.cn|ip-api\.com|ipwho\.is|ipify\.org|ip\.net\.coffee|time\.nist\.gov|pool\.ntp\.org|ocsp\.digicert\.(com|cn)|lencr\.org|data\.iana\.org|rx-networks\.cn)$/i,
  },
  {
    id: "asus-router",
    name: tr("华硕路由 / AiMesh"),
    category: tr("网络基础设施"),
    iconHost: "homelab.lan",
    re: /(^|\.)(asuscomm\.com|asus\.com)$/i,
  },
  {
    id: "telecom-ims",
    name: tr("中国电信 (IMS / 5G 消息)"),
    category: tr("网络基础设施"),
    iconHost: "189.cn",
    re: /(^|\.)189\.cn$/i,
  },

  // 视频与流媒体（细分业务优先于母公司）
  {
    id: "wechat-channels",
    name: tr("微信视频号 / 小程序媒体"),
    category: tr("视频与流媒体"),
    iconHost: "weixin.qq.com",
    re: /(^|\.)(finder[a-z0-9-]*\.video\.qq\.com(\.[a-z0-9.-]+)?|channels\.weixin\.qq\.com|wxamedia\.com)$/i,
  },
  {
    id: "tencent-video",
    name: tr("腾讯视频"),
    category: tr("视频与流媒体"),
    iconHost: "qq.com",
    re: /(^|\.)(v\.qq\.com|video\.qq\.com|vqq\.com|vm\.gtimg\.cn|vmat\.gtimg\.com|vpic\.video\.qq\.com|vv\.video\.qq\.com|apdcdn\.tc\.qq\.com|video\.dispatch\.tc\.qq\.com|ottcn\.com|aiseet\.atianqi\.com|aisee\.tv)$/i,
  },
  {
    id: "youtube",
    name: "YouTube",
    category: tr("视频与流媒体"),
    iconHost: "youtube.com",
    re: /(^|\.)(youtube|googlevideo|ytimg|youtu\.be|ggpht)\.(com|be)$/i,
  },
  {
    id: "bilibili",
    name: tr("Bilibili / B站"),
    category: tr("视频与流媒体"),
    iconHost: "bilibili.com",
    re: /(^|\.)(bilibili|bilivideo|hdslb|biliapi|acgvideo)\.(com|net|tv|cn)$/i,
  },
  {
    id: "iqiyi",
    name: tr("爱奇艺"),
    category: tr("视频与流媒体"),
    iconHost: "iqiyi.com",
    re: /(^|\.)(iqiyi|qiyi|iqiyipic)\.(com|cn)$|(^|\.)(qy\.net|71\.am)$/i,
  },
  {
    id: "youku",
    name: tr("优酷视频"),
    category: tr("视频与流媒体"),
    iconHost: "youku.com",
    re: /(^|\.)(youku|ykimg|soku|v5tv)\.(com|cn)$/i,
  },
  {
    id: "mgtv",
    name: tr("芒果 TV"),
    category: tr("视频与流媒体"),
    iconHost: "mgtv.com",
    re: /(^|\.)(mgtv|hunantv|hitv)\.(com|cn)$/i,
  },
  {
    id: "douyin",
    name: tr("抖音 / TikTok"),
    category: tr("视频与流媒体"),
    iconHost: "douyin.com",
    re: /(^|\.)(douyin|douyinstatic|douyinvod|douyinpic|douyincdn|amemv|ixigua|tiktok|tiktokv|tiktokcdn)\.(com|cn)$/i,
  },
  {
    id: "kuaishou",
    name: tr("快手"),
    category: tr("视频与流媒体"),
    iconHost: "kuaishou.com",
    re: /(^|\.)(kuaishou|kwai|yximgs)\.(com|cn)$/i,
  },
  {
    id: "live-streaming",
    name: tr("直播平台 (虎牙/斗鱼/Twitch)"),
    category: tr("视频与流媒体"),
    iconHost: "twitch.tv",
    re: /(^|\.)(huya\.com|douyu\.com|douyucdn\.cn|twitch\.tv|ttvnw\.net)$/i,
  },
  {
    id: "netflix",
    name: tr("Netflix / 海外流媒体"),
    category: tr("视频与流媒体"),
    iconHost: "netflix.com",
    re: /(^|\.)(netflix|nflxvideo|nflximg|nflxso|nflxext|disneyplus|bamgrid|hbomax|max)\.(com|net)$/i,
  },
  {
    id: "spotify",
    name: "Spotify",
    category: tr("音乐与音频"),
    iconHost: "spotify.com",
    re: /(^|\.)(spotify|scdn)\.(com|co)$/i,
  },
  {
    id: "music-cn",
    name: tr("音乐与音频 (QQ/网易云/汽水/喜马拉雅)"),
    category: tr("音乐与音频"),
    iconHost: "music.163.com",
    re: /(^|\.)(music\.tc\.qq\.com|y\.qq\.com|music\.163\.com|music\.126\.net|qishui\.com|musicbrainz\.org|ximalaya\.com|xmcdn\.com)$/i,
  },
  {
    id: "emby-plex",
    name: tr("Emby / Plex / 影视元数据"),
    category: tr("视频与流媒体"),
    iconHost: "emby.media",
    re: /(^|\.)(emby\.media|mb3admin\.com|plex\.tv|tmdb\.org|themoviedb\.org|thetvdb\.com|fanart\.tv|trakt\.tv|bgm\.tv|douban\.com|doubanio\.com|prowlarr\.com)$/i,
  },
  {
    id: "iptv-epg",
    name: tr("IPTV / EPG 节目单"),
    category: tr("视频与流媒体"),
    iconHost: "homelab.lan",
    re: /(^|\.)(epg\.112114\.xyz|tvkoudai\.com)$/i,
  },

  // PT / 影视自动化
  {
    id: "pt-moviepilot",
    name: tr("PT 站点 / MoviePilot"),
    category: tr("影视与下载"),
    iconHost: "homelab.lan",
    re: /(^|\.)(movie-pilot\.org|hdhome\.org|ourbits\.club|hdsky\.me|springsunday\.net|broadcasthe\.net|passthepopcorn\.me|totheglory\.im|m-team\.(io|cc)|audiences\.me|pterclub\.com|chdbits\.co|ptchdbits\.co|privatehd\.to|keepfrds\.com|hddolby\.com|ubits\.club|pttime\.org|leaves\.red|zhuque\.in|agsvpt\.com|nicept\.net|hhanclub\.top|carpt\.net|soulvoice\.club|opencd\.org)$/i,
  },

  // AI / LLM（细分优先于 Google/字节/微软母公司）
  {
    id: "google-ai",
    name: "Google Gemini / AI",
    category: "AI / LLM",
    iconHost: "google.com",
    re: /(^|\.)(gemini\.google\.com|aistudio\.google\.com|generativelanguage\.googleapis\.com|aiplatform\.googleapis\.com|[a-z0-9-]*cloudcode-pa\.googleapis\.com|aicode\.googleapis\.com|jetski-webchannel\.googleapis\.com)$|antigravity/i,
  },
  {
    id: "openai",
    name: "OpenAI / ChatGPT",
    category: "AI / LLM",
    iconHost: "openai.com",
    re: /(^|\.)(openai|chatgpt|oaiusercontent|oaistatic|sora)\.(com|ai)$/i,
  },
  {
    id: "anthropic",
    name: "Claude / Anthropic",
    category: "AI / LLM",
    iconHost: "anthropic.com",
    re: /(^|\.)(anthropic|claude)\.(com|ai)$/i,
  },
  {
    id: "cursor",
    name: "Cursor / Windsurf",
    category: "AI / LLM",
    iconHost: "cursor.com",
    re: /(^|\.)(cursor|cursorapi|windsurf|codeium)\.(sh|com)$/i,
  },
  {
    id: "deepseek",
    name: "DeepSeek",
    category: "AI / LLM",
    iconHost: "deepseek.com",
    re: /(^|\.)deepseek\.com$/i,
  },
  {
    id: "doubao",
    name: tr("豆包 / Coze"),
    category: "AI / LLM",
    iconHost: "doubao.com",
    re: /(^|\.)(doubao|coze)\.(com|cn)$/i,
  },
  {
    id: "xai",
    name: "xAI / Grok",
    category: "AI / LLM",
    iconHost: "x.ai",
    re: /(^|\.)(x\.ai|grok\.com)$/i,
  },
  {
    id: "ai-other",
    name: tr("AI 工具与模型平台 (智谱/魔搭/HF/Kimi)"),
    category: "AI / LLM",
    iconHost: "openai.com",
    re: /(^|\.)(bigmodel\.cn|zhipuai\.cn|z\.ai|modelscope\.cn|huggingface\.co|hf\.co|openrouter\.ai|perplexity\.ai|poe\.com|moonshot\.cn|kimi\.com|minimax\.chat|minimaxi\.com|siliconflow\.cn|ollama\.com|usemagpie\.ai|models\.dev|hcfy\.ai|ego\.app)$/i,
  },

  // Google 办公细分
  {
    id: "google-workspace",
    name: tr("Gmail / Google 办公"),
    category: tr("云服务与办公"),
    iconHost: "google.com",
    re: /(^|\.)(mail|inbox|calendar|chat|docs|drive|meet|sheets|slides)\.google\.com$/i,
  },

  // 微软开发与更新细分（优先于 Microsoft 通用）
  {
    id: "vscode-dev",
    name: "VS Code / Copilot / IDE",
    category: tr("开发与代码"),
    iconHost: "visualstudio.com",
    re: /(^|\.)(vscode-cdn\.net|visualstudio\.com|githubcopilot\.com|jetbrains\.com|gitlab\.com)$/i,
  },
  {
    id: "windows-update",
    name: tr("Windows 系统更新"),
    category: tr("系统与驱动"),
    iconHost: "microsoft.com",
    re: /(^|\.)(windowsupdate\.com|delivery\.mp\.microsoft\.com|definitionupdates\.microsoft\.com|update\.microsoft\.com)$/i,
  },

  // 硬件与驱动（NVIDIA / 技嘉 / 索尼 / NAS 厂商）
  {
    id: "nvidia",
    name: tr("NVIDIA 驱动与 CUDA"),
    category: tr("系统与驱动"),
    iconHost: "nvidia.com",
    re: /(^|\.)(nvidia\.com|nvidiagrid\.net|geforce\.com)$/i,
  },
  {
    id: "hardware-vendor",
    name: tr("硬件厂商 (Sony/技嘉/Intel/AMD)"),
    category: tr("系统与驱动"),
    iconHost: "sony.com",
    re: /(^|\.)(sony\.com(\.cn)?|sonystyle\.com\.cn|gigabyte\.com|intel\.com|amd\.com|synology\.com|qnap\.com)$/i,
  },

  // 输入法（细分优先于腾讯通用）
  {
    id: "sogou-ime",
    name: tr("搜狗 / 微信输入法"),
    category: tr("输入法与工具"),
    iconHost: "sogou.com",
    re: /(^|\.)(sogou\.com|sogoucdn\.com|sginput\.qq\.com|ime\.gtimg\.com|ime-store-cdn\.gtimg\.com)$/i,
  },

  // 微信子业务细分（优先于微信通用）
  {
    id: "wecom",
    name: tr("企业微信"),
    category: tr("云服务与办公"),
    iconHost: "weixin.qq.com",
    re: /(^|\.)(work\.weixin\.qq\.com|wework\.qpic\.cn)$/i,
  },
  {
    id: "weread",
    name: tr("微信读书"),
    category: tr("学习与阅读"),
    iconHost: "weread.qq.com",
    re: /(^|\.)weread\.qq\.com$/i,
  },

  // 社交与通讯
  {
    id: "wechat",
    name: tr("微信 / WeChat"),
    category: tr("社交与通讯"),
    iconHost: "weixin.qq.com",
    re: /(^|\.)(weixin\.qq\.com|weixin\.com|wx\.qq\.com|wxs\.qq\.com|wxqcloud\.qq\.com\.cn|wechat\.com|wechatpay\.cn|wxgateway\.com|servicewechat\.com|weixinbridge\.com|qpic\.cn|qlogo\.cn|tenpay\.com)$/i,
  },
  {
    id: "telegram",
    name: "Telegram",
    category: tr("社交与通讯"),
    iconHost: "telegram.org",
    re: /(^|\.)(telegram|t\.me|telegra\.ph|tdesktop)\.(org|me|ph|com)$/i,
  },
  {
    id: "x-twitter",
    name: "X / Twitter",
    category: tr("社交与通讯"),
    iconHost: "x.com",
    re: /(^|\.)(x|twitter|twimg|t)\.(com|co)$/i,
  },
  {
    id: "xiaohongshu",
    name: tr("小红书"),
    category: tr("社交与通讯"),
    iconHost: "xiaohongshu.com",
    re: /(^|\.)(xiaohongshu|xhscdn)\.(com|cn)$/i,
  },
  {
    id: "weibo",
    name: tr("微博 / 新浪"),
    category: tr("社交与通讯"),
    iconHost: "weibo.com",
    re: /(^|\.)(weibo|sina|sinaimg|sinajs)\.(com|cn)$/i,
  },
  {
    id: "zhihu",
    name: tr("知乎"),
    category: tr("社交与通讯"),
    iconHost: "zhihu.com",
    re: /(^|\.)(zhihu|zhimg)\.com$/i,
  },
  {
    id: "tech-forum",
    name: tr("技术社区 (NodeSeek/V2EX/Linux.do)"),
    category: tr("社交与通讯"),
    iconHost: "nodeseek.com",
    re: /(^|\.)(nodeseek\.(com|org)|nodeimage\.com|v2ex\.com|linux\.do|hostloc\.com|chiphell\.com|producthunt\.com)$/i,
  },
  {
    id: "discord",
    name: "Discord",
    category: tr("社交与通讯"),
    iconHost: "discord.com",
    re: /(^|\.)(discord|discordapp)\.(com|gg|net)$/i,
  },
  {
    id: "reddit",
    name: "Reddit",
    category: tr("社交与通讯"),
    iconHost: "reddit.com",
    re: /(^|\.)(reddit|redd|redditstatic|redditmedia)\.(com|it)$/i,
  },
  {
    id: "meta",
    name: "Instagram / Meta",
    category: tr("社交与通讯"),
    iconHost: "instagram.com",
    re: /(^|\.)(instagram|cdninstagram|facebook|fbcdn|whatsapp)\.(com|net)$/i,
  },

  // 网盘与云存储（优先于百度/阿里云通用）
  {
    id: "cloud-drive",
    name: tr("网盘与云存储 (百度/阿里/夸克/115)"),
    category: tr("云服务与办公"),
    iconHost: "alipan.com",
    re: /(^|\.)(baidupcs\.com|pan\.baidu\.com|alipan\.com|aliyundrive\.com|quark\.cn|115\.com|123pan\.com|mypikpak\.com|dropbox\.com|mega\.nz)$/i,
  },

  // 地图与出行（优先于百度通用）
  {
    id: "amap",
    name: tr("高德地图"),
    category: tr("出行与生活"),
    iconHost: "amap.com",
    re: /(^|\.)(amap|autonavi)\.com$/i,
  },
  {
    id: "baidu-map",
    name: tr("百度地图"),
    category: tr("出行与生活"),
    iconHost: "baidu.com",
    re: /(^|\.)map\.baidu\.com$/i,
  },
  {
    id: "didi",
    name: tr("滴滴出行"),
    category: tr("出行与生活"),
    iconHost: "didiglobal.com",
    re: /(^|\.)(didistatic\.com|xiaojukeji\.com|diditaxi\.com\.cn|didiglobal\.com)$/i,
  },
  {
    id: "tesla",
    name: tr("特斯拉 / Tesla"),
    category: tr("出行与生活"),
    iconHost: "tesla.com",
    re: /(^|\.)tesla\.(cn|com)$/i,
  },
  {
    id: "travel",
    name: tr("出行与票务 (12306/携程/航旅)"),
    category: tr("出行与生活"),
    iconHost: "ctrip.com",
    re: /(^|\.)(ctrip\.com|12306\.cn|qunar\.com|fliggy\.com|variflight\.com)$/i,
  },
  {
    id: "logistics",
    name: tr("快递与物流 (顺丰/菜鸟)"),
    category: tr("出行与生活"),
    iconHost: "sf-express.com",
    re: /(^|\.)(sf-express\.com|cainiao\.com|kuaidi100\.com)$/i,
  },

  // 办公与云服务 / 大厂通用
  {
    id: "google",
    name: tr("Google 服务"),
    category: tr("云服务与搜索"),
    iconHost: "google.com",
    re: /(^|\.)(google|googleapis|gstatic|googleusercontent|gvt1|gvt2|1e100|android|chromium|firebaseio|withgoogle|g\.co)\.(com|net|org|cn|co)$|(^|\.)(turns\.goog|run\.app)$/i,
  },
  {
    id: "apple",
    name: "Apple / iCloud",
    category: "Apple / iCloud",
    iconHost: "apple.com",
    re: /(^|\.)(apple|icloud|icloud-content|mzstatic|cdn-apple|aaplimg|apple-dns|apple-cloudkit|me|mac)\.(com|net|news|cn|com\.cn)$|(^|\.)apple$|(^|\.)(apple-relay|ohttp-relay\d*)\.fastly-edge\.com$|(^|\.)push-apple\.com\.akadns\.net$/i,
  },
  {
    id: "microsoft",
    name: "Microsoft / Office",
    category: tr("云服务与办公"),
    iconHost: "microsoft.com",
    re: /(^|\.)(microsoft|microsoftonline|windows|azure|onedrive|live|office|office365|sharepoint|msedge|bing|xbox|xboxlive|skype|msn|msftconnecttest|msftncsi|aka)\.(com|net|ms|cn)$|(^|\.)microsoft$|(^|\.)officeplus\.cn$|(^|\.)img-s-msn-com\.akamaized\.net$/i,
  },
  {
    id: "feishu",
    name: tr("飞书 / Lark"),
    category: tr("云服务与办公"),
    iconHost: "feishu.cn",
    re: /(^|\.)(feishu|feishucdn|larksuite|larkoffice)\.(cn|com)$/i,
  },
  {
    id: "dingtalk",
    name: tr("钉钉"),
    category: tr("云服务与办公"),
    iconHost: "dingtalk.com",
    re: /(^|\.)(dingtalk|dingtalkapps)\.com$/i,
  },
  {
    id: "notion",
    name: "Notion",
    category: tr("云服务与办公"),
    iconHost: "notion.so",
    re: /(^|\.)notion\.(so|site|com)$/i,
  },

  // 银行与金融
  {
    id: "banking",
    name: tr("银行与金融 (建行/浦发/农行/招行/随手记)"),
    category: tr("金融与支付"),
    iconHost: "alipay.com",
    re: /(^|\.)(spdb\.com\.cn|ccb\.(com(\.cn)?|cn)|abchina\.com\.cn|cmbchina\.com|icbc\.com\.cn|boc\.cn|bankcomm\.com|pingan\.com|citicbank\.com|feidee\.(com|net))$/i,
  },

  // 教育与阅读
  {
    id: "education",
    name: tr("在线教育 (作业帮/校宝)"),
    category: tr("学习与阅读"),
    iconHost: "zuoyebang.com",
    re: /(^|\.)(zuoyebang\.com|cdnjtzy\.com|yxuer\.com|schoolpal\.cn)$/i,
  },
  {
    id: "reading",
    name: tr("起点读书 / 阅文"),
    category: tr("学习与阅读"),
    iconHost: "qidian.com",
    re: /(^|\.)(qidian\.com|yuewen\.com|qdbimg\.com)$/i,
  },

  // 购物 / 生活
  {
    id: "taobao-alipay",
    name: tr("淘宝 / 支付宝"),
    category: tr("购物与生活"),
    iconHost: "taobao.com",
    re: /(^|\.)(taobao|tmall|alipay|alipayobjects|alicdn)\.(com|cn|com\.cn)$/i,
  },
  {
    id: "jd",
    name: tr("京东"),
    category: tr("购物与生活"),
    iconHost: "jd.com",
    re: /(^|\.)(jd|360buyimg|jdcloud|300hu)\.(com|hk|cn)$/i,
  },
  {
    id: "pdd",
    name: tr("拼多多"),
    category: tr("购物与生活"),
    iconHost: "pinduoduo.com",
    re: /(^|\.)(pinduoduo\.(com|net)|yangkeduo\.com|pddpic\.com|pddugc\.com)$/i,
  },
  {
    id: "meituan",
    name: tr("美团 / 点评 / 外卖"),
    category: tr("购物与生活"),
    iconHost: "meituan.com",
    re: /(^|\.)(meituan|dianping|ele)\.(com|net|me)$/i,
  },
  {
    id: "life-local",
    name: tr("本地生活与消费 (叮当/值得买)"),
    category: tr("购物与生活"),
    iconHost: "meituan.com",
    re: /(^|\.)(ddky\.com|smzdm\.com)$/i,
  },

  // 游戏与网易
  {
    id: "netease",
    name: tr("网易 / 网易游戏"),
    category: tr("游戏与服务"),
    iconHost: "netease.com",
    re: /(^|\.)(netease\.com|163\.com|126\.net|163yun\.com|ydstatic\.com)$/i,
  },
  {
    id: "steam",
    name: "Steam",
    category: tr("游戏与下载"),
    iconHost: "steampowered.com",
    re: /(^|\.)(steampowered|steamcommunity|steamstatic|steamcontent)\.(com|net)$/i,
  },
  {
    id: "gaming",
    name: tr("游戏平台"),
    category: tr("游戏与下载"),
    iconHost: "playstation.com",
    re: /(^|\.)(epicgames|nintendo|playstation|battle|blizzard|riotgames|mihoyo|hoyoverse)\.(com|net)$/i,
  },

  // 开发与基础设施（包管理 / 开源镜像优先于云大厂）
  {
    id: "github",
    name: "GitHub",
    category: tr("开发与代码"),
    iconHost: "github.com",
    re: /(^|\.)(github|githubusercontent|githubassets)\.(com|io)$|(^|\.)(ghcr\.io|fastgh\.lainbo\.com|gh-proxy\.org|ghproxy\.net|ghfast\.top)$/i,
  },
  {
    id: "python-pypi",
    name: "Python / PyPI",
    category: tr("开发与代码"),
    iconHost: "pypi.org",
    re: /(^|\.)(pythonhosted\.org|pypi\.org|pytorch\.org|anaconda\.org|conda\.io)$/i,
  },
  {
    id: "linux-repos",
    name: tr("Linux / PVE / 开源软件源"),
    category: tr("开发与代码"),
    iconHost: "debian.org",
    re: /(^|\.)(debian\.org|proxmox\.com|ubuntu\.com|alpinelinux\.org|openwrt\.org|immortalwrt\.org|mirrors\.aliyun\.com|mirrors\.tuna\.tsinghua\.edu\.cn|mirrors\.ustc\.edu\.cn|brew\.sh|crates\.io|pkg\.go\.dev|golang\.org)$/i,
  },
  {
    id: "docker",
    name: tr("Docker / 容器镜像"),
    category: tr("开发与代码"),
    iconHost: "docker.com",
    re: /(^|\.)(docker\.(com|io)|lscr\.io|gcr\.io|quay\.io)$/i,
  },
  {
    id: "npm-vercel",
    name: tr("npm / Vercel / 开发工具"),
    category: tr("开发与代码"),
    iconHost: "vercel.com",
    re: /(^|\.)(npmjs|yarnpkg|vercel|vercel-insights|vercel-dns|jsdelivr|sentry|split|termius|hapigo|getarcane)\.(org|com|net|app|sh|io)$/i,
  },
  {
    id: "cloudflare",
    name: "Cloudflare",
    category: tr("云服务与基础"),
    iconHost: "cloudflare.com",
    re: /(^|\.)(cloudflare|cloudflare-ech|cloudflareinsights|argotunnel|workers|pages)\.(com|net|dev)$/i,
  },
  {
    id: "fastly",
    name: "Fastly CDN",
    category: tr("云服务与基础"),
    iconHost: "fastly.com",
    re: /(^|\.)(fastly\.net|fastlylb\.net|fastly-edge\.com)$/i,
  },
  {
    id: "aws",
    name: "AWS / Amazon",
    category: tr("云服务与基础"),
    iconHost: "amazonaws.com",
    re: /(^|\.)(amazonaws|awsstatic|cloudfront|media-amazon|amazon)\.(com|net)$/i,
  },
  {
    id: "aliyun",
    name: tr("阿里云 / 阿里系基础"),
    category: tr("云服务与基础"),
    iconHost: "aliyun.com",
    re: /(^|\.)(alibaba|aliyun|aliyuncs|aliapp|cnzz|mmstat|alibabachengdun|uczzd)\.(com|cn|org)$/i,
  },
  {
    id: "huawei",
    name: tr("华为云 / 华为服务"),
    category: tr("云服务与基础"),
    iconHost: "huawei.com",
    re: /(^|\.)(huawei|huaweicloud|myhuaweicloud|hicloud|dbankcloud|dbankcdn|vmall)\.(com|cn)$/i,
  },
  {
    id: "tencent",
    name: tr("腾讯 / 腾讯云"),
    category: tr("云服务与基础"),
    iconHost: "tencent.com",
    re: /(^|\.)(tencent|tencentcos|cdn-go|qq|gtimg|myqcloud|tencent-cloud|tfogc|cfogc)\.(com|cn|net)$/i,
  },
  {
    id: "bytedance",
    name: tr("字节跳动"),
    category: tr("云服务与基础"),
    iconHost: "bytedance.com",
    re: /(^|\.)(bytedance|byteimg|bytedns|bytetos|snssdk|toutiao|pstatp|zijieapi)\.(com|cn)$/i,
  },
  {
    id: "baidu",
    name: tr("百度服务"),
    category: tr("云服务与搜索"),
    iconHost: "baidu.com",
    re: /(^|\.)(baidu|bdstatic|bcebos|bdimg)\.(com|cn)$/i,
  },
  {
    id: "security",
    name: tr("安全防护 / 推送与规则"),
    category: tr("网络基础设施"),
    iconHost: "cloudflare.com",
    re: /(^|\.)(crowdsec\.net|adblockplus\.org|pushplus\.plus|cisa\.gov)$/i,
  },
  {
    id: "meizu",
    name: tr("魅族服务"),
    category: tr("终端厂商服务"),
    iconHost: "meizu.com",
    re: /(^|\.)meizu\.com$/i,
  },

  // 智能家居 / IoT
  {
    id: "xiaomi",
    name: tr("小米 / 米家"),
    category: tr("智能家居 / IoT"),
    iconHost: "xiaomi.com",
    re: /(^|\.)(xiaomi|mi|miui|miwifi|mijia|miot|miot-spec|xiaomiyoupin|duokan)\.(com|net|io|cn|tech|org)$/i,
  },
  {
    id: "midea",
    name: tr("美的美居 / 智能家电"),
    category: tr("智能家居 / IoT"),
    iconHost: "midea.com",
    re: /(^|\.)(midea\.(com|com\.cn)|smartmidea\.net|msmartlife\.com)$/i,
  },
  {
    id: "smarthome",
    name: tr("智能家居与穿戴 (涂鸦/小天才/绿米)"),
    category: tr("智能家居 / IoT"),
    iconHost: "tuya.com",
    re: /(^|\.)(tuya|tuyacn|tuyaus|okii|aqara|roborock|yeelight|home-assistant)\.(com|cn|io)$/i,
  },

  // 自建 / 内网
  {
    id: "tailscale",
    name: "Tailscale / Headscale",
    category: tr("自建与内网"),
    iconHost: "tailscale.com",
    re: /(^|\.)tailscale\.(com|io)$/i,
  },
];

const BROAD_PARENT_IDS = new Set([
  "google",
  "apple",
  "microsoft",
  "tencent",
  "aliyun",
  "bytedance",
  "baidu",
]);

function classifyBuiltin(host: string): ServiceIdentity | null {
  for (const r of SERVICE_RULES) {
    if (r.re.test(host)) {
      return { id: r.id, name: r.name, category: r.category, iconHost: r.iconHost, source: "builtin" };
    }
  }
  return null;
}

export function classifyService(
  rawHost: string,
  serverMap?: Record<string, LiveServiceIdentity>,
): ServiceIdentity {
  const trimmed = (rawHost || "").trim();
  const host = trimmed.toLowerCase().replace(/:\d+$/, "");
  if (!host || host === "(other)") {
    return { id: "other", name: tr("其他低频域名"), category: tr("其他流量"), iconHost: "" };
  }

  const srv = serverMap?.[trimmed] ?? serverMap?.[host];
  // 1. User custom override always wins
  if (srv && srv.source === "custom") {
    return {
      id: srv.id,
      name: srv.name,
      category: srv.category,
      iconHost: srv.iconHost || "",
      source: "custom",
    };
  }

  if (isPrivateDomain(host) || /(^|\.)(lan|local)$/.test(host)) {
    return { id: "homelab", name: tr("自建与内网服务"), category: tr("自建与内网"), iconHost: "homelab.lan", source: "builtin" };
  }
  if (isPublicDnsIp(host)) {
    return { id: "public-dns", name: tr("公共 DNS / NTP / 网络基础"), category: tr("网络基础设施"), iconHost: "cloudflare.com", source: "builtin" };
  }

  // 2. Backend GeoSite.dat / ASN.mmdb resolution (allow built-in fine-grained sub-service to refine broad parent)
  if (srv) {
    if (srv.source === "geosite" && BROAD_PARENT_IDS.has(srv.id)) {
      const refined = classifyBuiltin(host);
      if (refined && !BROAD_PARENT_IDS.has(refined.id)) {
        return refined;
      }
    }
    return {
      id: srv.id,
      name: srv.name,
      category: srv.category,
      iconHost: srv.iconHost || "",
      source: srv.source,
    };
  }

  // 3. Built-in IP & domain fallbacks
  if (isTelegramIp(host)) {
    return { id: "telegram", name: "Telegram", category: tr("社交与通讯"), iconHost: "telegram.org", source: "builtin" };
  }
  if (isCloudflareIp(host)) {
    return { id: "cloudflare", name: "Cloudflare", category: tr("云服务与基础"), iconHost: "cloudflare.com", source: "builtin" };
  }
  if (isFastlyIp(host)) {
    return { id: "fastly", name: "Fastly CDN", category: tr("云服务与基础"), iconHost: "fastly.com", source: "builtin" };
  }
  if (isAppleIp(host)) {
    return { id: "apple", name: "Apple / iCloud", category: "Apple / iCloud", iconHost: "apple.com", source: "builtin" };
  }
  const builtin = classifyBuiltin(host);
  if (builtin) return builtin;
  if (isIpOrCidr(host)) {
    return { id: "ip-direct", name: tr("纯 IP / P2P 直连"), category: tr("直连与下载"), iconHost: "", source: "builtin" };
  }
  return { id: "other", name: tr("其他域名"), category: tr("其他流量"), iconHost: "", source: "builtin" };
}

export function aggregateClientServices(
  domains: AggDomainRow[],
  serverMap?: Record<string, LiveServiceIdentity>,
): AggServiceRow[] {
  const byService = new Map<string, AggServiceRow>();
  for (const dom of domains) {
    const svc = classifyService(dom.host, serverMap);
    const cur = byService.get(svc.id);
    if (!cur) {
      byService.set(svc.id, {
        id: svc.id,
        name: svc.name,
        category: svc.category,
        iconHost: svc.iconHost || dom.host,
        source: svc.source,
        downBytes: dom.downBytes,
        upBytes: dom.upBytes,
        totalBytes: dom.totalBytes,
        conns: dom.conns,
        proxyBytes: dom.isProxy ? dom.totalBytes : 0,
        directBytes: dom.isProxy ? 0 : dom.totalBytes,
        domains: [dom],
        lastSeenLabel: dom.lastSeenLabel,
      });
    } else {
      cur.downBytes += dom.downBytes;
      cur.upBytes += dom.upBytes;
      cur.totalBytes += dom.totalBytes;
      cur.conns += dom.conns;
      if (dom.isProxy) cur.proxyBytes += dom.totalBytes;
      else cur.directBytes += dom.totalBytes;
      cur.domains.push(dom);
      if (svc.source === "custom") cur.source = "custom";
    }
  }
  const rows = Array.from(byService.values());
  for (const r of rows) {
    r.domains.sort((a, b) => b.totalBytes - a.totalBytes || b.conns - a.conns);
  }
  return rows.sort((a, b) => b.totalBytes - a.totalBytes || b.conns - a.conns);
}
