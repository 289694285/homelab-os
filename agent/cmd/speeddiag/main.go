package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func ctl(network, address string, c syscall.RawConn) error {
	var se error
	c.Control(func(fd uintptr) {
		if e := unix.SetsockoptString(int(fd), unix.SOL_SOCKET, unix.SO_BINDTODEVICE, "pppoe-wan"); e != nil {
			se = e
		}
		if e := unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_MARK, 0x2000024); e != nil && se == nil {
			se = e
		}
	})
	return se
}

func main() {
	res := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, n, a string) (net.Conn, error) {
		d := &net.Dialer{Timeout: 4 * time.Second, Control: ctl}
		return d.DialContext(ctx, "udp", "223.5.5.5:53")
	}}
	d := &net.Dialer{Timeout: 10 * time.Second, Control: ctl}
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil { return d.DialContext(ctx, network, addr) }
		if ip := net.ParseIP(host); ip != nil { return d.DialContext(ctx, network, addr) }
		ips, err := res.LookupIPAddr(ctx, host)
		if err != nil { return nil, err }
		for _, it := range ips { if v4 := it.IP.To4(); v4 != nil { return d.DialContext(ctx, network, net.JoinHostPort(v4.String(), port)) } }
		return nil, fmt.Errorf("no ip")
	}}
	cl := &http.Client{Timeout: 15 * time.Second, Transport: tr}
	get := func(u string) string {
		resp, err := cl.Get(u)
		if err != nil { return "ERR " + err.Error() }
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	fmt.Println("CONFIG:", get("https://www.speedtest.net/speedtest-config.php"))
	if len(os.Args) > 1 && len(os.Args[1]) > 3 && os.Args[1][:3] == "dl=" {
		u := os.Args[1][3:]
		resp, err := cl.Get(u)
		if err != nil { fmt.Println("DL ERR", err); return }
		defer resp.Body.Close()
		buf := make([]byte, 64*1024)
		start := time.Now(); var total int64
		for time.Since(start) < 6*time.Second {
			n, err := resp.Body.Read(buf)
			total += int64(n)
			if err != nil { break }
		}
		el := time.Since(start).Seconds()
		fmt.Printf("DL url=%s bytes=%d sec=%.2f mbps=%.1f\n", u, total, el, float64(total)*8/1e6/el)
		return
	}
	target := "https://www.speedtest.net/api/js/servers?engine=js"
	if len(os.Args) > 1 { target += "&" + os.Args[1] }
	body := get(target)
	var servers []map[string]any
	if err := json.Unmarshal([]byte(body), &servers); err != nil {
		fmt.Println("SERVERS PARSE:", err, body[:min(len(body), 300)])
		return
	}
	fmt.Println("QUERY:", os.Args[1:])
	fmt.Println("SERVER COUNT:", len(servers))
	for i, s := range servers {
		if i >= 25 { break }
		fmt.Printf("%d id=%v name=%v sponsor=%v cc=%v dist=%v\n", i, s["id"], s["name"], s["sponsor"], s["country"], s["distance"])
	}
}
func min(a, b int) int { if a < b { return a }; return b }
