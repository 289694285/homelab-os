package traffic

import "strings"

// Mihomo outbounds that are not remote proxies: the built-in DIRECT / REJECT
// outbounds and user-renamed equivalents (this installation renames DIRECT to
// "直连" and REJECT to "拒绝").
func isDirectEgress(name string) bool {
	n := strings.TrimSpace(name)
	if n == "" {
		return true
	}
	switch strings.ToLower(n) {
	case "direct", "直连", "直接连接", "直出", "本地直连", "local":
		return true
	}
	return false
}

func isRejectEgress(name string) bool {
	n := strings.TrimSpace(name)
	if n == "" {
		return false
	}
	u := strings.ToUpper(n)
	if u == "REJECT" || u == "REJECT-DROP" || u == "REJECT-TINYGIF" || n == "拒绝" || n == "拒绝连接" {
		return true
	}
	return strings.HasPrefix(u, "REJECT")
}

// isMihomoProxyEgress reports whether an outbound chain head is an actual remote
// proxy (as opposed to DIRECT / REJECT aliases).
func isMihomoProxyEgress(name string) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	return !isDirectEgress(name) && !isRejectEgress(name)
}
