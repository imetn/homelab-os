package svcdb

import (
	"fmt"
	"net/netip"
	"strings"

	mmdb "github.com/oschwald/maxminddb-golang/v2"
)

type asnRecord struct {
	Number uint   `maxminddb:"autonomous_system_number"`
	Org    string `maxminddb:"autonomous_system_organization"`
}

type asnDB struct {
	reader *mmdb.Reader
}

func openASNFile(path string) (*asnDB, error) {
	r, err := mmdb.Open(path)
	if err != nil {
		return nil, err
	}
	return &asnDB{reader: r}, nil
}

func (db *asnDB) close() {
	if db != nil && db.reader != nil {
		_ = db.reader.Close()
	}
}

func (db *asnDB) lookup(ip netip.Addr) (ServiceInfo, bool) {
	if db == nil || db.reader == nil || !ip.IsValid() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return ServiceInfo{}, false
	}
	var rec asnRecord
	if err := db.reader.Lookup(ip).Decode(&rec); err != nil || (rec.Number == 0 && rec.Org == "") {
		return ServiceInfo{}, false
	}
	return mapASNToService(rec.Number, rec.Org), true
}

func mapASNToService(num uint, rawOrg string) ServiceInfo {
	org := strings.TrimSpace(rawOrg)
	lower := strings.ToLower(org)

	switch num {
	case 13335, 209242:
		return ServiceInfo{ID: "cloudflare", Name: "Cloudflare", Category: "云服务与基础", IconHost: "cloudflare.com", Source: "asn"}
	case 54113:
		return ServiceInfo{ID: "fastly", Name: "Fastly CDN", Category: "云服务与基础", IconHost: "fastly.com", Source: "asn"}
	case 16509, 14618:
		return ServiceInfo{ID: "aws", Name: "AWS / Amazon", Category: "云服务与基础", IconHost: "amazonaws.com", Source: "asn"}
	case 62041, 62014, 59930, 44907, 211157:
		return ServiceInfo{ID: "telegram", Name: "Telegram", Category: "社交与通讯", IconHost: "telegram.org", Source: "asn"}
	case 714:
		return ServiceInfo{ID: "apple", Name: "Apple / iCloud", Category: "Apple / iCloud", IconHost: "apple.com", Source: "asn"}
	case 15169, 396982, 139190:
		return ServiceInfo{ID: "google", Name: "Google 服务", Category: "云服务与搜索", IconHost: "google.com", Source: "asn"}
	case 8075, 8068:
		return ServiceInfo{ID: "microsoft", Name: "Microsoft / Azure", Category: "云服务与办公", IconHost: "microsoft.com", Source: "asn"}
	case 32934:
		return ServiceInfo{ID: "meta", Name: "Instagram / Meta", Category: "社交与通讯", IconHost: "instagram.com", Source: "asn"}
	case 45090, 132203:
		return ServiceInfo{ID: "tencent", Name: "腾讯 / 腾讯云", Category: "云服务与基础", IconHost: "tencent.com", Source: "asn"}
	case 37963, 45102:
		return ServiceInfo{ID: "aliyun", Name: "阿里云 / 阿里系基础", Category: "云服务与基础", IconHost: "aliyun.com", Source: "asn"}
	case 20940, 16625:
		return ServiceInfo{ID: "akamai", Name: "Akamai CDN", Category: "云服务与基础", IconHost: "akamai.com", Source: "asn"}
	case 36459:
		return ServiceInfo{ID: "github", Name: "GitHub", Category: "开发与代码", IconHost: "github.com", Source: "asn"}
	case 2906:
		return ServiceInfo{ID: "netflix", Name: "Netflix / 海外流媒体", Category: "视频与流媒体", IconHost: "netflix.com", Source: "asn"}
	case 4134, 4809, 4812, 4816:
		return ServiceInfo{ID: "isp-telecom", Name: "中国电信直连 / P2P", Category: "直连与下载", IconHost: "189.cn", Source: "asn"}
	case 4837, 9929, 17621, 17623:
		return ServiceInfo{ID: "isp-unicom", Name: "中国联通直连 / P2P", Category: "直连与下载", IconHost: "10010.com", Source: "asn"}
	case 9808, 56040, 56041, 56042, 56044, 56046, 56048, 24400:
		return ServiceInfo{ID: "isp-mobile", Name: "中国移动直连 / P2P", Category: "直连与下载", IconHost: "10086.cn", Source: "asn"}
	}

	// Keyword fallback on ASN organization name
	switch {
	case strings.Contains(lower, "cloudflare"):
		return ServiceInfo{ID: "cloudflare", Name: "Cloudflare", Category: "云服务与基础", IconHost: "cloudflare.com", Source: "asn"}
	case strings.Contains(lower, "amazon"):
		return ServiceInfo{ID: "aws", Name: "AWS / Amazon", Category: "云服务与基础", IconHost: "amazonaws.com", Source: "asn"}
	case strings.Contains(lower, "google"):
		return ServiceInfo{ID: "google", Name: "Google 服务", Category: "云服务与搜索", IconHost: "google.com", Source: "asn"}
	case strings.Contains(lower, "microsoft"):
		return ServiceInfo{ID: "microsoft", Name: "Microsoft / Azure", Category: "云服务与办公", IconHost: "microsoft.com", Source: "asn"}
	case strings.Contains(lower, "tencent"):
		return ServiceInfo{ID: "tencent", Name: "腾讯 / 腾讯云", Category: "云服务与基础", IconHost: "tencent.com", Source: "asn"}
	case strings.Contains(lower, "alibaba") || strings.Contains(lower, "aliyun"):
		return ServiceInfo{ID: "aliyun", Name: "阿里云 / 阿里系基础", Category: "云服务与基础", IconHost: "aliyun.com", Source: "asn"}
	case strings.Contains(lower, "huawei"):
		return ServiceInfo{ID: "huawei", Name: "华为云 / 华为服务", Category: "云服务与基础", IconHost: "huawei.com", Source: "asn"}
	case strings.Contains(lower, "bytedance"):
		return ServiceInfo{ID: "bytedance", Name: "字节跳动", Category: "云服务与基础", IconHost: "bytedance.com", Source: "asn"}
	case strings.Contains(lower, "chinanet") || strings.Contains(lower, "china telecom"):
		return ServiceInfo{ID: "isp-telecom", Name: "中国电信直连 / P2P", Category: "直连与下载", IconHost: "189.cn", Source: "asn"}
	case strings.Contains(lower, "china unicom") || strings.Contains(lower, "china169"):
		return ServiceInfo{ID: "isp-unicom", Name: "中国联通直连 / P2P", Category: "直连与下载", IconHost: "10010.com", Source: "asn"}
	case strings.Contains(lower, "china mobile") || strings.Contains(lower, "cmnet"):
		return ServiceInfo{ID: "isp-mobile", Name: "中国移动直连 / P2P", Category: "直连与下载", IconHost: "10086.cn", Source: "asn"}
	}

	if org == "" {
		org = fmt.Sprintf("AS%d", num)
	}
	if len(org) > 36 {
		org = org[:36] + "…"
	}
	return ServiceInfo{
		ID:       fmt.Sprintf("asn-%d", num),
		Name:     fmt.Sprintf("%s (AS%d)", org, num),
		Category: "云与网络 (ASN)",
		IconHost: "",
		Source:   "asn",
	}
}
