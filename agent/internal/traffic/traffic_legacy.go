package traffic

// normalizeLegacyMinuteBucket repairs minute buckets persisted before named
// DIRECT outbounds (e.g. the user-renamed "直连" outbound) were recognised as
// direct traffic. Such buckets counted direct bytes under the proxy column and
// left most destinations without a country, which showed up as a huge
// "未识别" row. The repair only runs when the legacy marker is present, so it is
// idempotent and never touches freshly recorded buckets.
func NormalizeHydratedMinuteBuckets(byMin map[int64]*TrafficMinuteBucket) {
	var resolver *countryResolver
	if path := findCountryDBPath(); path != "" {
		resolver = readCountryDB(path)
	}
	for _, bk := range byMin {
		normalizeLegacyMinuteBucket(bk, resolver)
	}
}

func normalizeLegacyMinuteBucket(bk *TrafficMinuteBucket, resolver *countryResolver) {
	if bk == nil {
		return
	}
	legacy := false
	for eg, ps := range bk.Proxies {
		if ps == nil || !isDirectEgress(eg) {
			continue
		}
		if ps.IsProxy {
			legacy = true
			d, u := ps.Down, ps.Up
			if bk.ProxyDown >= d {
				bk.ProxyDown -= d
			} else {
				bk.ProxyDown = 0
			}
			if bk.ProxyUp >= u {
				bk.ProxyUp -= u
			} else {
				bk.ProxyUp = 0
			}
			bk.DirectDown += d
			bk.DirectUp += u
			ps.IsProxy = false
		}
	}
	if !legacy {
		return
	}

	fixDomainFlags := func(m map[string]*DomainBucketStat) {
		for _, ds := range m {
			if ds == nil {
				continue
			}
			if isDirectEgress(ds.Egress) || isRejectEgress(ds.Egress) {
				ds.IsProxy = isMihomoProxyEgress(ds.Egress)
			}
		}
	}
	fixDomainFlags(bk.Domains)
	for _, m := range bk.ClientDomains {
		fixDomainFlags(m)
	}
	for _, m := range bk.ProxyDomains {
		fixDomainFlags(m)
	}
	for _, rs := range bk.Rules {
		if rs != nil && (isDirectEgress(rs.Egress) || isRejectEgress(rs.Egress)) {
			rs.IsProxy = isMihomoProxyEgress(rs.Egress)
		}
	}
	for _, is := range bk.DstIPs {
		if is != nil && (isDirectEgress(is.Egress) || isRejectEgress(is.Egress)) {
			is.IsProxy = isMihomoProxyEgress(is.Egress)
		}
	}

	// Clients: move bytes of direct-egress flows from the proxy column.
	for clientKey, cs := range bk.Clients {
		if cs == nil {
			continue
		}
		var d, u uint64
		if pm, ok := bk.ClientProxies[clientKey]; ok {
			for eg, ps := range pm {
				if ps != nil && isDirectEgress(eg) && ps.IsProxy {
					d += ps.Down
					u += ps.Up
					ps.IsProxy = false
				}
			}
		} else if dm, ok := bk.ClientDomains[clientKey]; ok {
			for _, ds := range dm {
				if ds != nil && isDirectEgress(ds.Egress) && ds.IsProxy {
					d += ds.Down
					u += ds.Up
				}
			}
		}
		if d > 0 || u > 0 {
			if cs.ProxyDown >= d {
				cs.ProxyDown -= d
			} else {
				cs.ProxyDown = 0
			}
			if cs.ProxyUp >= u {
				cs.ProxyUp -= u
			} else {
				cs.ProxyUp = 0
			}
			cs.DirectDown += d
			cs.DirectUp += u
		}
	}

	// Rebuild country totals from the per-domain facts (host, rule, egress)
	// using the same inference rules as live traffic.
	rebuilt := make(CountryStats, 8)
	for host, ds := range bk.Domains {
		if ds == nil {
			continue
		}
		tot := ds.Down + ds.Up
		if tot == 0 && ds.Conns == 0 {
			continue
		}
		cc := ds.Country
		if len(cc) != 2 {
			cc = inferDomainCountry(host, ds.Rule, resolver)
		}
		if cc == "" {
			continue
		}
		st := CountryStat{Down: ds.Down, Up: ds.Up, Conns: uint64(ds.Conns)}
		if isMihomoProxyEgress(ds.Egress) {
			st.Proxy = tot
		} else {
			st.Direct = tot
		}
		rebuilt.add(cc, st)
	}
	if len(rebuilt) > 0 {
		bk.Countries = rebuilt
	}
}

// normalizeLegacyHourRollup repairs hourly rollups saved before named DIRECT
// outbounds were classified as direct. Detection and the repair are idempotent.
func normalizeLegacyHourRollup(hr *HourlyTrafficRollup, resolver *countryResolver) {
	if hr == nil {
		return
	}
	legacy := false
	for _, d := range hr.TopDomains {
		if isDirectEgress(d.Egress) && d.IsProxy {
			legacy = true
			break
		}
	}
	if !legacy {
		for _, cl := range hr.Clients {
			for _, d := range cl.TopDomains {
				if isDirectEgress(d.Egress) && d.IsProxy {
					legacy = true
					break
				}
			}
			if legacy {
				break
			}
		}
	}
	if !legacy {
		return
	}

	// Move direct-egress bytes recorded under the proxy column.
	var movedDown, movedUp uint64
	for ck, cl := range hr.Clients {
		var cd, cu uint64
		for eg, ps := range cl.ProxyStats {
			if isDirectEgress(eg) {
				cd += ps.Down
				cu += ps.Up
			}
		}
		if cd > 0 || cu > 0 {
			if cl.ProxyDown >= cd {
				cl.ProxyDown -= cd
			} else {
				cl.ProxyDown = 0
			}
			if cl.ProxyUp >= cu {
				cl.ProxyUp -= cu
			} else {
				cl.ProxyUp = 0
			}
			cl.DirectDown += cd
			cl.DirectUp += cu
			movedDown += cd
			movedUp += cu
			hr.Clients[ck] = cl
		}
		for i := range cl.TopDomains {
			d := &cl.TopDomains[i]
			if isDirectEgress(d.Egress) || isRejectEgress(d.Egress) {
				d.IsProxy = isMihomoProxyEgress(d.Egress)
			}
		}
	}
	if movedDown > hr.ProxyDown {
		movedDown = hr.ProxyDown
	}
	if movedUp > hr.ProxyUp {
		movedUp = hr.ProxyUp
	}
	hr.ProxyDown -= movedDown
	hr.ProxyUp -= movedUp
	hr.DirectDown += movedDown
	hr.DirectUp += movedUp

	rebuilt := make(CountryStats, 8)
	for i := range hr.TopDomains {
		d := &hr.TopDomains[i]
		if isDirectEgress(d.Egress) || isRejectEgress(d.Egress) {
			d.IsProxy = isMihomoProxyEgress(d.Egress)
		}
		tot := d.Down + d.Up
		if tot == 0 && d.Conns == 0 {
			continue
		}
		cc := inferDomainCountry(d.Host, d.Rule, resolver)
		if cc == "" {
			continue
		}
		st := CountryStat{Down: d.Down, Up: d.Up, Conns: uint64(d.Conns)}
		if isMihomoProxyEgress(d.Egress) {
			st.Proxy = tot
		} else {
			st.Direct = tot
		}
		rebuilt.add(cc, st)
	}
	if len(rebuilt) > 0 {
		hr.Countries = rebuilt
	}
}
