package main

import (
	"context"
	"fmt"
	"time"

	gw "homelab-agent/internal/gateway"
)

func main() {
	m := &gw.TrafficMeter{}
	client := gw.NewWANClient(8, m)
	server, err := client.CustomServer("https://speedtest.dukekunshan.edu.cn:8080")
	if err != nil { fmt.Println("parse", err); return }
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	err = server.PingTestContext(ctx, nil)
	cancel()
	fmt.Printf("ping err=%v lat=%v\n", err, server.Latency)
	if err != nil { return }
	ctx, cancel = context.WithTimeout(context.Background(), 8*time.Second)
	err = server.DownloadTestContext(ctx)
	cancel()
	fmt.Printf("down err=%v mbps=%.1f bytes=%d\n", err, float64(server.DLSpeed)*8/1e6, m.Received())
	ctx, cancel = context.WithTimeout(context.Background(), 8*time.Second)
	err = server.UploadTestContext(ctx)
	cancel()
	fmt.Printf("up err=%v mbps=%.1f bytes=%d\n", err, float64(server.ULSpeed)*8/1e6, m.Sent())
}
