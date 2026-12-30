package main

import "testing"

func TestAcctRuleBytesCombinesForwardAndLocalChains(t *testing.T) {
	raw := []byte(`{"nftables":[
		{"metainfo":{"version":"1.1.6"}},
		{"rule":{"family":"inet","table":"homelab_acct","chain":"acct","expr":[
			{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"saddr"}},"right":"192.168.100.108"}},
			{"counter":{"packets":3,"bytes":1000}}
		]}},
		{"rule":{"family":"inet","table":"homelab_acct","chain":"acct","expr":[
			{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"daddr"}},"right":"192.168.100.108"}},
			{"counter":{"packets":3,"bytes":2000}}
		]}},
		{"rule":{"family":"inet","table":"homelab_acct","chain":"acct_in","expr":[
			{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"saddr"}},"right":"192.168.100.108"}},
			{"counter":{"packets":2,"bytes":500}}
		]}},
		{"rule":{"family":"inet","table":"homelab_acct","chain":"acct_out","expr":[
			{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"daddr"}},"right":"192.168.100.108"}},
			{"counter":{"packets":2,"bytes":7000}}
		]}}
	]}`)
	got := acctRuleBytes(raw)
	v := got["192.168.100.108"]
	if v.Up != 1500 || v.Down != 9000 {
		t.Fatalf("acctRuleBytes = %+v, want up=1500 down=9000", v)
	}
}
