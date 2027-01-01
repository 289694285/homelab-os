server {
    listen 8443 ssl;
    listen [::]:8443 ssl;
    listen 443 ssl;
    listen [::]:443 ssl;
    server_name homelab.lan localhost;
    ssl_certificate /etc/nginx/conf.d/homelab.lan.crt;
    ssl_certificate_key /etc/nginx/conf.d/homelab.lan.key;
    ssl_protocols TLSv1.2 TLSv1.3;
    location / {
        proxy_pass http://127.0.0.1:4180;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-HL-Proxy __HL_PROXY_SECRET__;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_buffering off;
        proxy_read_timeout 300s;
        proxy_hide_header Cache-Control;
        add_header Cache-Control "no-cache" always;
    }
}
