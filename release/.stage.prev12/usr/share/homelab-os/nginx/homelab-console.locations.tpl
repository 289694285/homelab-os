location ~ ^/(api|assets|hl|overview|topology|clients|hardware|timeline|proxy|policy|console|speed|docker|drive|settings|manifest\.json|favicon\.svg|apple-touch-icon\.png|sw\.js|pwa-[^/]+\.png|china-[a-z0-9-]+\.svg)(/|$) {
    proxy_pass http://127.0.0.1:4180;
    proxy_http_version 1.1;
    proxy_set_header Host $http_host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-HL-Proxy __HL_PROXY_SECRET__;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_buffering off;
    proxy_read_timeout 300s;
    proxy_hide_header Cache-Control;
    add_header Cache-Control "no-cache" always;
}
