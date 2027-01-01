# release — HomeLab OS APK 打包与发布

本目录保存 HomeLab OS（`luci-app-homelab`）OpenWrt 安装包的**打包/发布脚本**与**包内静态文件**，
用于从本仓库源码重新打出 `luci-app-homelab-*.apk` 并上传到
[Releases](https://github.com/289694285/homelab-os/releases)。

仓库里**不包含**：签名私钥、GitHub token、编译产物与 APK。

## 目录结构

```
release/
├── prepare_stage.py        # 组装 stage：静态文件 + build/homelab-agent + dist/
├── build_apk.py            # 打成 apk-tools v3 格式（gzip + RSA 签名）的 .apk
├── upload_release.py       # 创建/更新 GitHub Release 并上传 APK
├── stage-files/            # 包内静态文件（按安装后的绝对路径存放）
│   ├── etc/init.d/         # homelab-agent / -bootstrap / -cgroup / -guardian
│   ├── usr/share/homelab-os/nginx/*.tpl
│   ├── usr/share/homelab-os/README.txt     # 路由器上的中文安装说明（{版本} 自动替换）
│   ├── usr/share/luci/menu.d/luci-app-homelab.json
│   ├── usr/share/rpcd/acl.d/luci-app-homelab.json
│   └── www/luci-static/resources/view/homelab/console_hl2.js
└── package/                # 包元数据脚本
    ├── .post-install       # 安装后：只生成路由器本机 auth.json / 配置，不带任何凭据
    └── .pre-deinstall      # 卸载前清理
```

以下内容在打包时自动生成、不入库：`build/homelab-agent`（Go 交叉编译产物）、`dist/`（前端 vite 构建产物）、
`release/.stage/`（临时暂存目录）、`luci-app-homelab-*.apk`。

## 依赖

- Go 1.2x（交叉编译 `linux/amd64`，`CGO_ENABLED=0`）
- Node.js ≥ 22 + pnpm（构建前端 `dist/`）
- Python 3.9+
- `openssl`（对 APK 控制段做 RSA-SHA1 签名）

## 构建步骤

```bash
# 1) 前端（仓库根目录，产物在 dist/）
pnpm install
pnpm run build

# 2) Agent（产物在 build/homelab-agent）
cd agent && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" -o ../build/homelab-agent . && cd ..

# 3) 组装 stage（复制静态文件 + 替换 README 里的版本号）
python release/prepare_stage.py --version 1.0-r14

# 4) 打包并签名（私钥放 release/bing-apk.rsa，或 --key / APK_SIGN_KEY 指定）
python release/build_apk.py --version 1.0-r14 --key /path/to/bing-apk.rsa

# 5) 上传到 GitHub Release（token 从环境变量读，不落盘）
GITHUB_TOKEN=ghp_xxx python release/upload_release.py \
  --tag 1.0-r14 --notes-file release/notes/1.0-r14.md
# 或手动写 notes：--notes "Release 说明，{size} / {sha} / {apk} 会被自动替换"
```

说明：

- 签名私钥 `bing-apk.rsa` 已被 `release/.gitignore` 忽略，**绝对不要提交**；公钥随包放在
  `usr/share/apk/keys/bing-apk.rsa.pub`（见 `.post-install` 的说明）。
- APK 的 `datahash` 与 `PKGINFO` / `post-install` 每轮都会重新生成；`builddate` 取当前时间，
  所以两次打包的 SHA256 不同属正常现象。
- 打包脚本会断言：包内含 `etc/init.d/homelab-agent`、`console_hl2.js`、`etc/init.d/homelab-bootstrap`，
  且不含 `view/homelab/password.js`（防止旧密码页被打进包里）。
- 包内说明文件 `usr/share/homelab-os/README.txt` 在路由器上位于 `/usr/share/homelab-os/README.txt`，
  安装命令里的版本号由 `prepare_stage.py` 自动替换；新增版本时请在那里追加「1.0-rN 更新内容」段落。

## 版本历史

| 版本 | 主要变更 |
| --- | --- |
| 1.0-r53 | 终端列表「已管控」不再计入静态 IP 绑定；筛选新增「固定IP」标签 |
| 1.0-r52 | 终端详情页新增「设备信任」行与取消信任确认弹窗（红盾牌 + 10 秒倒计时），后端新增 untrust 接口，允许在线设备 |
| 1.0-r51 | 修复 r50 的页面渲染异常（React #310）：倒计时钩子移到状态条提前返回之前 |
| 1.0-r50 | 确认弹窗「取消」按钮增加 10 秒倒计时，倒计时结束自动取消并关闭弹窗 |
| 1.0-r49 | 禁止联网弹窗改为设备信息版式（盾牌图标 + 设备名/MAC 信息条 + 分隔线）；点击「禁止联网」恢复时也弹确认框「恢复 xx 联网？」 |
| 1.0-r48 | 「禁止联网」确认改为居中弹窗（取消 / 确认禁止），不再使用行内确认条 |
| 1.0-r47 | 联网开关去掉「正常有网」：平时绿描边绿字「禁止联网」，禁止后为红底白字「禁止联网」 |
| 1.0-r46 | 新设备提醒行的「不能上网」开关改名为「禁止联网」 |
| 1.0-r45 | 新设备提醒行按钮顺序调整为「信任 / 高级管控 / 不能上网 / 删除设备」 |
| 1.0-r44 | 新设备提醒行「删除」按钮改名为「删除设备」，确认态为「确认删除设备」 |
| 1.0-r43 | 「删除」仅对离线的新设备生效：在线时按钮禁用并提示「设备在线，无法删除」，网关 `/api/v1/control/forget` 对在线设备返回 409；新设备提醒新增 `online` 字段 |
| 1.0-r41 | 新设备提醒行「删除」按钮改为红色描边圆角按钮，确认态为红底白字 |
| 1.0-r40 | 新设备提醒行在「信任」后新增「删除」按钮（二次确认），调用网关 `/api/v1/control/forget` 删除设备的新设备提醒及角色/已知/最后在线记录、解除该设备限制，并写入审计日志 |
| 1.0-r39 | Home Assistant 图标换新：Docker 容器与应用、设备拓扑/列表统一使用新的「彩虹电路屋」图标 |
| 1.0-r38 | 修复选中未挂载 USB 盘时在线文件读取报 `invalid drive root`：改为显示「该存储卷未挂载」，挂载后重新加载自动跟随到已挂载分区；切换器标注「未挂载」 |
| 1.0-r37 | 修复 USB 桥接 U 盘 S.M.A.R.T. 报「未读到属性」：回退 `smartctl -d sat,auto -a` 读取 SCSI SMART 健康状态/温度，无 SMART 的 USB 盘显示友好提示 |
| 1.0-r34 | 修复 sing-box 组测延迟超时（8s→120s）与规则集合列表恒为 0（原生 rule_set 回退解析）；兜底组（漏网之鱼）固定排末尾；流速粒子图例显示实时速率 |
| 1.0-r36 | SMART 页固定显示 NVMe/固态/机械三类（无盘显示空态），USB 存储仅在插盘时出现、拔盘自动隐藏；设备列表 10 秒自动刷新 |
| 1.0-r35 | SMART 健康页页签按真实磁盘动态生成（NVMe/固态/机械/USB），无 NVMe 设备不再显示 NVMe 页签；显示磁盘型号与设备节点；休眠保护仅对机械盘生效 |
| 1.0-r33 | 修复目录空间分析对 USB 存储报“无效路径”；U 盘线框图标加品牌蓝配色 |
| 1.0-r32 | 物理盘位自动识别 USB 存储：插入即显示型号/容量，挂载后显示用量并自动扩展空间分析与文件浏览根目录 |
| 1.0-r31 | 前面板 USB 槽位恢复为原来的 2+2（USB 2.0 #1/#2、USB 3.0 #1/#2，按协商速率归类）；不再枚举根端口 6 口；板载 USB 保持不显示 |
| 1.0-r30 | 前面板 USB 自动识别物理口：从 xHCI 根集线器 hotplug 端口合并 USB2/USB3 双通道，本机显示 6 个 USB 3.0 口并按真实端口映射设备；板载 USB（removable=fixed）不再在界面显示 |
| 1.0-r29 | 板载 USB 器件（`removable=fixed`）单独显示为「板载 USB」并附控制器端口号，不再占用前面板 USB 槽位；外接 USB 设备显示真实 root 端口；Console 文案改为「内核控制台已启用 / 未启用」 |
| 1.0-r26 | 移除新设备提醒行的上网状态开关（恢复仅「信任 / 高级管控」）；修复 mSATA 硬盘图标为 SSD 线框；修复流量地图「−」缩小按钮；修复「更新规则」兼容新版 Mihomo 规则集数组返回并显示执行结果 |
| 1.0-r25 | 新设备提醒行新增上网状态开关：绿色「正常有网」/ 红色「不能上网」，点击可暂停或恢复该设备上网 |
| 1.0-r24 | 新设备提醒离线 48 小时自动清除、已信任设备离线 90 天自动遗忘；重新上线均再次作为新设备提醒 |
| 1.0-r23 | 同步上游硬件端口流量趋势更新：前台每 15 秒自动刷新当前 5 分钟桶、页面隐藏暂停并丢弃过期响应；窄屏图表独立保留最右当前桶不被历史峰值遮蔽；demo 末桶实时累计并新增演示站自动部署工作流（fork 定制全部保留） |
| 1.0-r22 | 拓扑分类分组（如「智能家居 IoT 8」）不再显示 AP 风格的 ↑/↓ Mbps 速率，只显示分组名与台数；新设备按采集名与设备类型自动归入拓扑分组，无需手工配置 |
| 1.0-r21 | 主机名自动带上采集到的设备名；设备管控在网关上自动开放（保留全部安全校验）；终端累计流量由网关 nftables 独立计数表按 MAC 自动采集与持久化，覆盖直连与本机代理流量 |
| 1.0-r20 | 「蓝牙终端」页移除独立小米中枢网关卡片与筛选按钮，仅显示真实 Mesh / BLE 子设备；设备列表中的小米中枢网关识别与图标保留 |
| 1.0-r19 | 「CPU 封装」温度新增 `coretemp` 最高核温兜底采集路径；补充硬件温度/风扇/NVMe 逐项采集路径文档 `docs/HARDWARE_SENSORS.md` |
| 1.0-r18 | 按实物/米家设备图重绘 10 个设备图标（小米中枢网关、Aqara Hub M1S、iPhone、HomePod、电热毯、电子围栏、电热蚊香液、电饭煲、智能电表），并新增「智能通断器」设备类型与图标；空调恢复原挂机图标 |
| 1.0-r17 | 修复小米中枢网关 `94:F8:27:64:7D:25` 显示 DHCP 主机名的问题，无别名时统一显示「小米中枢网关」 |
| 1.0-r16 | 新增「小米中枢网关」设备类型与专属图标（按 MAC `94:F8:27:64:7D:25` / 主机名 `xiaomi-gateway-hub1` 固定识别），加入手动图标选择器与四语文案；「蓝牙终端」页展示独立中枢网关条目及说明，不伪造子设备 |
| 1.0-r15 | 新增「电子围栏」设备类型与图标（围栏立柱 + 无线电波纹），加入手动图标选择器；支持「电子围栏 / fence / geofence」关键词并按已知 MAC `CC:4D:75:9A:B5:23` 固定识别 |
| 1.0-r14 | 设备详情页新增「修改设备图标」：可手动指定 70 余种设备造型或选「自动识别」；按 MAC 保存到 `client-icons.json`，遥测新增 `clients.icon`，`/api/v1/clients/alias` 支持 icon 参数 |
| 1.0-r13 | 无线 AP 图标改为圆形吸顶 AP（Ruijie/Reyee 圆盘，含 Mesh 圆盘）；修复「手动添加 / 扫描局域网」锐捷 AP 的后台采集：其无线终端自动归属并带 SSID / 频段 / RSSI，`telemetry.apNodes` 与射频信息同步填充 |
| 1.0-r12 | 「全球流量」页新增代理软件选择器（Open-Box / OpenClash），自动探测本机已装内核（Open-Box、OpenClash、Nikki、mihomo）并读取各自配置中的控制地址与密钥；内核名 / 版本 / 网络栈 / 运行状态显示实际内核；新增 `GET/POST /api/v1/proxy/core`，选择持久化到 `proxy-core.json`；遥测新增 `mihomo.core` / `mihomo.coreLabel` |
| 1.0-r11 | 局域网设备识别增强：mDNS 服务发现扩展、NetBIOS 名称查询、UPnP/SSDP 探测、OUI 公司全表与设备分类，界面显示真实设备名与图标 |
| 1.0-r1 ~ r10 | 早期版本：从上游 HomeLab OS 合并定制补丁（设备/流量/AP/备份等），详情见各 Release 说明 |

## 相关仓库

- 本仓库（fork，含全部定制 + APK Releases）：https://github.com/289694285/homelab-os （`custom` 分支与 `main` 同步）
- 旧仓库 `289694285/luci-app-homelab` 已归档并删除，其 r10~r14 Release 资产已全部迁移到本仓库
- 上游：https://github.com/imetn/homelab-os
