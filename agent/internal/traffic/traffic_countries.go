package traffic

import (
	"context"
	"io"
	"net/netip"
	"os"
	"strings"
	"time"

	mmdb "github.com/oschwald/maxminddb-golang/v2"
)

var (
	cgnatPrefix  = netip.MustParsePrefix("100.64.0.0/10")
	fakeIPPrefix = netip.MustParsePrefix("198.18.0.0/15")
)

func isPrivateOrSpecialAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	if addr.Is4() {
		b := addr.As4()
		if b[0] >= 240 || b[0] == 0 {
			return true
		}
		if cgnatPrefix.Contains(addr) || fakeIPPrefix.Contains(addr) {
			return true
		}
	}
	return false
}

func isPrivateOrSpecialIP(ipStr string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return true
	}
	return isPrivateOrSpecialAddr(addr)
}

// Only aggregates are persisted. Direct/proxy and down/up byte totals plus observed
// new connections. No outbound DNS, remote geo service or reverse lookup.
type CountryStat struct {
	Direct uint64 `json:"direct"`
	Proxy  uint64 `json:"proxy"`
	Down   uint64 `json:"down,omitempty"`
	Up     uint64 `json:"up,omitempty"`
	Conns  uint64 `json:"conns"`
}
type CountryStats map[string]CountryStat

// CountryLiveRate holds the smoothed live throughput and active connection count
// for one destination ISO-2 country code.
type CountryLiveRate struct {
	DownBps     float64 `json:"downBps"`
	UpBps       float64 `json:"upBps"`
	ActiveConns int     `json:"activeConns"`
}

func (s *CountryStats) add(code string, value CountryStat) {
	if code == "" {
		return
	}
	if *s == nil {
		*s = make(CountryStats)
	}
	v := (*s)[code]
	v.Direct += value.Direct
	v.Proxy += value.Proxy
	v.Down += value.Down
	v.Up += value.Up
	v.Conns += value.Conns
	(*s)[code] = v
}

func (s *CountryStats) merge(other CountryStats) {
	for code, value := range other {
		s.add(code, value)
	}
}

const (
	countryCacheSize    = 4096
	countryLookupBudget = 256
)

// countryDBPaths lists the GeoIP databases used for destination attribution.
// OpenClash keeps Country.mmdb under /etc/openclash while nikki uses its own
// runtime directory; probe both and use whichever exists on this router.
var countryDBPaths = []string{
	"/etc/nikki/run/Country.mmdb",
	"/etc/openclash/Country.mmdb",
	"/etc/mihomo/Country.mmdb",
	"/etc/clash/Country.mmdb",
	"/usr/share/mihomo/Country.mmdb",
	"/usr/share/clash/Country.mmdb",
}

func findCountryDBPath() string {
	for _, p := range countryDBPaths {
		st, err := os.Stat(p)
		if err == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= 24<<20 {
			return p
		}
	}
	return ""
}

// Owned solely by the poll loop after publication. A bounded FIFO also caches
// misses. Once the lookup budget runs out, bytes remain unlocated this tick.
type countryResolver struct {
	lookup func(netip.Addr) string
	keys   [countryCacheSize]netip.Addr
	cache  map[netip.Addr]string
	next   int
	budget int
}

func (r *countryResolver) resolve(ip netip.Addr) string {
	ip = ip.Unmap()
	if r == nil || isPrivateOrSpecialAddr(ip) || ip.Zone() != "" {
		return ""
	}
	if c, ok := r.cache[ip]; ok {
		return c
	}
	if r.budget < 1 {
		return ""
	}
	r.budget--
	c := r.lookup(ip)
	if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' || c == "ZZ" || c == "XX" || c == "EU" || c == "AP" {
		c = ""
	}
	if r.cache == nil {
		r.cache = make(map[netip.Addr]string)
	}
	delete(r.cache, r.keys[r.next])
	r.keys[r.next] = ip
	r.next = (r.next + 1) % len(r.keys)
	r.cache[ip] = c
	return c
}

// lookupISO performs a concurrency-safe read-only GeoIP lookup without touching
// the poll-loop-owned FIFO cache or budget.
func (r *countryResolver) lookupISO(ip netip.Addr) string {
	ip = ip.Unmap()
	if r == nil || r.lookup == nil || isPrivateOrSpecialAddr(ip) || ip.Zone() != "" {
		return ""
	}
	c := r.lookup(ip)
	if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' || c == "ZZ" || c == "XX" || c == "EU" || c == "AP" {
		return ""
	}
	return c
}

// regionNameCountries maps city / country words commonly found in proxy names
// (e.g. "牛逼 | 香港-01", "日本-03") to ISO-3166-1 alpha-2 codes. Longest
// keywords are matched first so "印度尼西亚" never resolves as "印度".
var regionNameCountries = []struct {
	keyword string
	code    string
}{
	{"united kingdom", "GB"}, {"united states", "US"}, {"new zealand", "NZ"},
	{"south africa", "ZA"}, {"saudi arabia", "SA"}, {"costa rica", "CR"},
	{"puerto rico", "PR"}, {"dominican", "DO"}, {"netherlands", "NL"},
	{"indonesia", "ID"}, {"australia", "AU"}, {"argentina", "AR"},
	{"singapore", "SG"}, {"philippines", "PH"}, {"vietnam", "VN"},
	{"malaysia", "MY"}, {"thailand", "TH"}, {"pakistan", "PK"},
	{"bangladesh", "BD"}, {"kazakhstan", "KZ"}, {"uzbekistan", "UZ"},
	{"azerbaijan", "AZ"}, {"lithuania", "LT"}, {"latvia", "LV"},
	{"estonia", "EE"}, {"belarus", "BY"}, {"ukraine", "UA"},
	{"romania", "RO"}, {"bulgaria", "BG"}, {"slovakia", "SK"},
	{"slovenia", "SI"}, {"croatia", "HR"}, {"serbia", "RS"},
	{"hungary", "HU"}, {"portugal", "PT"}, {"belgium", "BE"},
	{"austria", "AT"}, {"denmark", "DK"}, {"norway", "NO"},
	{"finland", "FI"}, {"ireland", "IE"}, {"iceland", "IS"},
	{"spain", "ES"}, {"italy", "IT"}, {"switzerland", "CH"},
	{"sweden", "SE"}, {"poland", "PL"}, {"greece", "GR"},
	{"czech", "CZ"}, {"luxembourg", "LU"}, {"mexico", "MX"},
	{"colombia", "CO"}, {"venezuela", "VE"}, {"ecuador", "EC"},
	{"bolivia", "BO"}, {"paraguay", "PY"}, {"uruguay", "UY"},
	{"panama", "PA"}, {"guatemala", "GT"}, {"peru", "PE"},
	{"chile", "CL"}, {"brazil", "BR"}, {"canada", "CA"},
	{"germany", "DE"}, {"france", "FR"}, {"russia", "RU"},
	{"turkey", "TR"}, {"mexico", "MX"}, {"israel", "IL"},
	{"egypt", "EG"}, {"morocco", "MA"}, {"tunisia", "TN"},
	{"nigeria", "NG"}, {"kenya", "KE"}, {"ghana", "GH"},
	{"india", "IN"}, {"nepal", "NP"}, {"mongolia", "MN"},
	{"myanmar", "MM"}, {"cambodia", "KH"}, {"laos", "LA"},
	{"brunei", "BN"}, {"qatar", "QA"}, {"kuwait", "KW"},
	{"iraq", "IQ"}, {"iran", "IR"}, {"japan", "JP"},
	{"korea", "KR"}, {"china", "CN"}, {"taiwan", "TW"},
	{"hong kong", "HK"}, {"hongkong", "HK"}, {"macau", "MO"}, {"macao", "MO"},
	{"japan", "JP"}, {"tokyo", "JP"}, {"osaka", "JP"},
	{"amsterdam", "NL"}, {"frankfurt", "DE"}, {"london", "GB"},
	{"paris", "FR"}, {"sydney", "AU"}, {"mumbai", "IN"},
	{"dubai", "AE"}, {"seoul", "KR"}, {"dallas", "US"}, {"los angeles", "US"},
	{"san jose", "US"}, {"seattle", "US"}, {"new york", "US"}, {"chicago", "US"},
	{"香港", "HK"}, {"澳门", "MO"}, {"台湾", "TW"}, {"台北", "TW"},
	{"日本", "JP"}, {"东京", "JP"}, {"大阪", "JP"},
	{"新加坡", "SG"}, {"狮城", "SG"}, {"马来西亚", "MY"},
	{"美国", "US"}, {"洛杉矶", "US"}, {"硅谷", "US"}, {"西雅图", "US"}, {"纽约", "US"}, {"圣何塞", "US"},
	{"韩国", "KR"}, {"首尔", "KR"}, {"英国", "GB"}, {"伦敦", "GB"},
	{"德国", "DE"}, {"法国", "FR"}, {"荷兰", "NL"}, {"加拿大", "CA"},
	{"澳大利亚", "AU"}, {"澳洲", "AU"}, {"新西兰", "NZ"}, {"俄罗斯", "RU"},
	{"印度尼西亚", "ID"}, {"印尼", "ID"}, {"印度", "IN"}, {"泰国", "TH"},
	{"越南", "VN"}, {"菲律宾", "PH"}, {"土耳其", "TR"}, {"巴西", "BR"},
	{"阿根廷", "AR"}, {"乌克兰", "UA"}, {"以色列", "IL"}, {"阿联酋", "AE"},
	{"迪拜", "AE"}, {"沙特", "SA"}, {"南非", "ZA"}, {"埃及", "EG"},
	{"波兰", "PL"}, {"瑞典", "SE"}, {"瑞士", "CH"}, {"意大利", "IT"},
	{"西班牙", "ES"}, {"爱尔兰", "IE"}, {"芬兰", "FI"}, {"挪威", "NO"},
	{"丹麦", "DK"}, {"奥地利", "AT"}, {"比利时", "BE"}, {"墨西哥", "MX"},
	{"智利", "CL"}, {"葡萄牙", "PT"}, {"捷克", "CZ"}, {"希腊", "GR"},
	{"匈牙利", "HU"}, {"罗马尼亚", "RO"}, {"巴基斯坦", "PK"}, {"孟加拉", "BD"},
	{"哈萨克", "KZ"}, {"蒙古", "MN"}, {"尼泊尔", "NP"}, {"斯里兰卡", "LK"},
	{"缅甸", "MM"}, {"柬埔寨", "KH"}, {"老挝", "LA"}, {"文莱", "BN"},
	{"卡塔尔", "QA"}, {"科威特", "KW"}, {"伊朗", "IR"}, {"伊拉克", "IQ"},
	{"尼日利亚", "NG"}, {"肯尼亚", "KE"}, {"摩洛哥", "MA"}, {"哥伦比亚", "CO"},
	{"秘鲁", "PE"}, {"委内瑞拉", "VE"}, {"厄瓜多尔", "EC"}, {"乌拉圭", "UY"},
	{"巴拿马", "PA"}, {"保加利亚", "BG"}, {"塞尔维亚", "RS"}, {"克罗地亚", "HR"},
	{"斯洛伐克", "SK"}, {"斯洛文尼亚", "SI"}, {"立陶宛", "LT"}, {"拉脱维亚", "LV"},
	{"爱沙尼亚", "EE"}, {"白俄罗斯", "BY"}, {"卢森堡", "LU"}, {"冰岛", "IS"},
}

// countryFromLabel resolves an explicit flag first, then well-known region words
// embedded in proxy/outbound labels ("牛逼 | 香港-01" -> HK).
func countryFromLabel(label string) string {
	if cc := extractFlagCountry(label); cc != "" {
		return cc
	}
	low := strings.ToLower(label)
	if low == "" {
		return ""
	}
	for _, entry := range regionNameCountries {
		if strings.Contains(low, entry.keyword) {
			return entry.code
		}
	}
	return ""
}

// extractFlagCountry decodes an explicit Unicode Regional Indicator flag pair
// (e.g. "🇺🇸 US1 Reality" -> "US", "🇭🇰 香港 E0" -> "HK") into an ISO-3166-1 alpha-2 code.
func extractFlagCountry(label string) string {
	var prev rune
	for _, r := range label {
		if r >= 0x1F1E6 && r <= 0x1F1FF {
			if prev >= 0x1F1E6 && prev <= 0x1F1FF {
				c := string([]byte{byte('A' + (prev - 0x1F1E6)), byte('A' + (r - 0x1F1E6))})
				switch c {
				case "ZZ", "XX", "EU", "AP", "UN", "AC", "CP", "DG", "EA", "IC", "TA":
					prev = 0
					continue
				default:
					return c
				}
			}
			prev = r
		} else {
			prev = 0
		}
	}
	return ""
}

// inferDomainCountry resolves a factual destination ISO-2 country code from an
// IP literal target, an explicit GeoIP(xx) rule, or unambiguous .cn / domestic
// / regional POP metadata.
func inferDomainCountry(host, rule string, r *countryResolver) string {
	trimmed := strings.Trim(strings.TrimSpace(host), "[]")
	if ip, err := netip.ParseAddr(trimmed); err == nil {
		if c := r.lookupISO(ip); c != "" {
			return c
		}
	} else if pfx, err := netip.ParsePrefix(trimmed); err == nil {
		if c := r.lookupISO(pfx.Addr()); c != "" {
			return c
		}
	}
	if strings.HasPrefix(rule, "GeoIP (") && strings.HasSuffix(rule, ")") {
		inner := strings.ToUpper(strings.TrimSpace(rule[len("GeoIP (") : len(rule)-1]))
		if len(inner) == 2 && inner[0] >= 'A' && inner[0] <= 'Z' && inner[1] >= 'A' && inner[1] <= 'Z' && inner != "ZZ" && inner != "XX" && inner != "EU" && inner != "AP" {
			return inner
		}
	}
	lh := strings.ToLower(strings.TrimSpace(host))
	if strings.HasSuffix(lh, ".cn") {
		return "CN"
	}
	lr := strings.ToLower(strings.TrimSpace(rule))
	if strings.Contains(lr, "geosite-cn") || strings.Contains(lr, "geoip-cn") || strings.Contains(lr, "geosite:cn") || strings.Contains(lr, "geoip:cn") || strings.Contains(rule, "route(国内)") {
		return "CN"
	}
	if rule == "DomainSuffix (cn)" || rule == "RuleSet (domestic_non_ip)" || strings.HasPrefix(rule, "RuleSet (cn_") || strings.HasPrefix(rule, "RuleSet (geosite-cn") || strings.HasPrefix(rule, "RuleSet (geoip-cn") {
		return "CN"
	}
	if strings.Contains(lr, "domain-suffix=cn") || strings.Contains(lr, "domain_suffix=cn") || strings.Contains(lr, "geosite-cn") {
		return "CN"
	}
	if strings.Contains(lh, ".hkhkg") && strings.HasSuffix(lh, ".icloud-content.com") {
		return "HK"
	}
	return ""
}

// resolveConnectionCountry resolves the country for a live Mihomo connection when
// DestinationIP GeoIP is absent (e.g. Fake-IP / remote-DNS proxy flows).
// Priority: 1) real DestinationIP GeoIP, 2) explicit proxy exit flag ISO-2,
// 3) factual domain / GeoIP rule metadata.
func resolveConnectionCountry(conn LiveConnection, egress, host, ruleKey string, isProxy bool) string {
	if conn.country != "" {
		return conn.country
	}
	if isProxy {
		if c := countryFromLabel(egress); c != "" {
			return c
		}
		for _, ch := range conn.Chains {
			if c := countryFromLabel(ch); c != "" {
				return c
			}
		}
	}
	return inferDomainCountry(host, ruleKey, nil)
}

type regionBackfillBucket struct {
	down, up, total, conns uint64
}

func applyProportionalRegionBackfill(
	regions *CountryStats,
	budget uint64,
	byCC map[string]regionBackfillBucket,
	isProxy bool,
) {
	if budget == 0 || len(byCC) == 0 {
		return
	}
	var sumTotal uint64
	var topCC string
	var topBytes uint64
	for cc, b := range byCC {
		sumTotal += b.total
		if b.total > topBytes {
			topBytes = b.total
			topCC = cc
		}
	}
	if sumTotal == 0 {
		return
	}
	alloc := budget
	if alloc > sumTotal {
		alloc = sumTotal
	}
	scale := float64(alloc) / float64(sumTotal)
	var distributed uint64
	for cc, b := range byCC {
		part := uint64(float64(b.total) * scale)
		if part == 0 {
			continue
		}
		dPart := uint64(float64(b.down) * scale)
		uPart := uint64(float64(b.up) * scale)
		cPart := uint64(float64(b.conns) * scale)
		if cPart == 0 && b.conns > 0 {
			cPart = 1
		}
		st := CountryStat{Down: dPart, Up: uPart, Conns: cPart}
		if isProxy {
			st.Proxy = part
		} else {
			st.Direct = part
		}
		regions.add(cc, st)
		distributed += part
	}
	if alloc > distributed && topCC != "" {
		rem := alloc - distributed
		st := CountryStat{Down: rem}
		if isProxy {
			st.Proxy = rem
		} else {
			st.Direct = rem
		}
		regions.add(topCC, st)
	}
}

// backfillRegionStats attributes unlocated proxy bytes (recorded under Fake-IP
// before exit-flag attribution was enabled) from explicit exit-node flag codes,
// and unlocated direct domain bytes from factual domain/rule metadata.
func backfillRegionStats(
	regions *CountryStats,
	totalProxyBytes, totalDirectBytes uint64,
	proxies map[string]*ProxyBucketStat,
	unknownProxyDir map[string]uint64,
	domains map[string]*DomainBucketStat,
	resolver *countryResolver,
) {
	var knownProxy, knownDirect uint64
	for _, st := range *regions {
		knownProxy += st.Proxy
		knownDirect += st.Direct
	}
	if totalProxyBytes > knownProxy && len(proxies) > 0 {
		byCC := make(map[string]regionBackfillBucket, 8)
		for egress, ps := range proxies {
			if !ps.IsProxy {
				continue
			}
			cc := countryFromLabel(egress)
			if cc == "" {
				cc = countryFromLabel(ps.Chain)
			}
			if cc == "" {
				continue
			}
			extra := unknownProxyDir[egress]
			tot := ps.Down + ps.Up + extra
			if tot == 0 {
				continue
			}
			cur := byCC[cc]
			cur.down += ps.Down
			cur.up += ps.Up
			cur.total += tot
			cur.conns += uint64(ps.Conns)
			byCC[cc] = cur
		}
		applyProportionalRegionBackfill(regions, totalProxyBytes-knownProxy, byCC, true)
	}
	if totalDirectBytes > knownDirect && len(domains) > 0 {
		byCC := make(map[string]regionBackfillBucket, 8)
		for host, ds := range domains {
			if ds.IsProxy || ds.Country != "" {
				continue
			}
			cc := inferDomainCountry(host, ds.Rule, resolver)
			if cc == "" {
				continue
			}
			tot := ds.Down + ds.Up
			if tot == 0 {
				continue
			}
			cur := byCC[cc]
			cur.down += ds.Down
			cur.up += ds.Up
			cur.total += tot
			cur.conns += uint64(ds.Conns)
			byCC[cc] = cur
		}
		applyProportionalRegionBackfill(regions, totalDirectBytes-knownDirect, byCC, false)
	}
}

func readCountryDB(path string) *countryResolver {
	// The router may replace or truncate its DB. Keep an independent bounded
	// snapshot so a subscription refresh cannot invalidate a live mapping.
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > 24<<20 {
		return nil
	}
	data := make([]byte, st.Size())
	if _, err = io.ReadFull(f, data); err != nil {
		return nil
	}
	db, err := mmdb.OpenBytes(data)
	if err != nil {
		return nil
	}
	return &countryResolver{lookup: func(ip netip.Addr) string {
		row := db.Lookup(ip)
		if !row.Found() || row.Err() != nil {
			return ""
		}
		var iso string
		if row.DecodePath(&iso, "country", "iso_code") == nil && iso != "" {
			return iso
		}
		if row.DecodePath(&iso, "registered_country", "iso_code") == nil && iso != "" {
			return iso
		}
		// Compact rule databases sometimes use just a two-letter string.
		if row.Decode(&iso) == nil {
			return iso
		}
		return ""
	}}
}

// countryDBPaths lists the country databases in order of preference: the one named
// in site.json, then the ones that the Nikki and OpenClash packages keep.
func (tc *Collector) countryDBPaths() []string {
	paths := append([]string{"/etc/nikki/run/Country.mmdb"}, countryDBPaths...)
	if own := strings.TrimSpace(tc.siteConfig().CountryDB); own != "" {
		paths = append([]string{own}, paths...)
	}
	return paths
}

// refreshCountryDB loads the first usable database and returns the file in use.
// An unchanged file is not read again and a damaged one falls through to the next.
func (tc *Collector) refreshCountryDB(paths []string, last os.FileInfo) os.FileInfo {
	for _, path := range paths {
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		if last != nil && os.SameFile(st, last) && st.ModTime().Equal(last.ModTime()) && st.Size() == last.Size() {
			return last
		}
		if resolver := readCountryDB(path); resolver != nil {
			tc.countries.Store(resolver)
			return st
		}
	}
	return last
}

// Loading and retrying happen outside the telemetry, query and archive locks.
// A missing or malformed file must never stop normal traffic collection.
func (tc *Collector) WatchCountryDB(ctx context.Context) {
	var last os.FileInfo
	for {
		wait := 5 * time.Minute
		if last = tc.refreshCountryDB(tc.countryDBPaths(), last); last != nil {
			wait = time.Hour
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
