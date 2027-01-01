HomeLab OS for OpenWrt (x86_64 APK)
====================================

包内只包含程序文件：homelab-agent、前端 dist、init 脚本、LuCI 控制台页面、nginx 配置模板。
不包含：管理员密码或 auth.json、session/proxy 密钥、agent.env、site.json、设备清单、
IP/端口/无线/测速等历史数据、SQLite 数据库、SSH 密钥、代理订阅、TLS 私钥。
所有凭据和站点配置都在安装后于本机生成或由管理员配置。

安装
----
  apk add --allow-untrusted ./luci-app-homelab-1.0-r13.apk

安装脚本会在本机完成：
  * 管理员初始密码固定为 password，保存至 /overlay/apps/hl-home/initial-password.txt
    （权限 0600，仅 root 可读）；每次开机由 /etc/init.d/homelab-bootstrap 幂等补齐
    dist、auth.json、site.json，并按 auth.json 渲染 nginx 反向代理配置；
  * 从本机 auth.json 的 proxySecretHex 渲染 nginx 反向代理配置（密钥不随包分发，
    不会覆盖已有的 /etc/nginx/conf.d/homelab*.conf/.locations）；
  * 启用并启动 homelab-cgroup、homelab-guardian、homelab-agent 服务。

首次登录后请修改管理员密码，并删除 initial-password.txt。
如果 /etc/nginx/conf.d/homelab.lan.crt 与 .key 已存在，安装脚本会同时生成 443 HTTPS
入口；否则只生成 80 端口的 HomeLab 路径配置，可自行准备证书后使用
/usr/share/homelab-os/nginx/homelab.conf.tpl。

控制台入口
----------
  HTTPS: https://<网关IP>/
  HTTP : http://<网关IP>/hl
  LuCI : HomeLab OS -> 网络控制台

可选的本机配置（包内不包含）
----------------------------
  /overlay/apps/hl-home/agent.env    MIHOMO_SECRET、RUIJIE_AP_PASSWORD 等环境变量（0600）
  /overlay/apps/hl-home/site.json    站点/代理测速等配置

卸载
----
  apk del luci-app-homelab
  卸载会停止并禁用服务、删除 nginx 配置片段与包内程序文件，但保留用户数据目录
  /overlay/apps/hl-home（auth.json、site.json、数据库与历史数据）。

1.0-r6 更新内容
--------------
  * 前端同步至 2026-12-26 最新版：乐橙/Imou 摄像机、蚊香液、HomePod、小米/Aqara
    等设备图标识别与 SVG，运营商 Logo，概览「近期动态与告警」，静态 IP 开关即时
    反馈与快速倒计时确认框，多 AP 与离线状态显示等；
  * agent 同步至 2026-12-25 最新版：mDNS 设备型号发现、解除永久管控后刷新
    conntrack 修复间歇断网、GitHub 线路健康探测备用代理组；
  * 安装脚本幂等补齐已有 site.json 中 GitHub 探测的备用代理组，不覆盖自定义配置。

1.0-r6（纯净分发版）
--------------------
  * 相对 r5，移除前端中针对特定设备的 MAC 规则与本机内网 IP 默认值，
    改用通用占位，便于对外安全分发；功能与 r5 一致。
  * 仍不包含任何账号、密码、密钥、设备清单或站点数据。


1.0-r9 更新内容
--------------
  * 移除 LuCI 菜单「HomeLab OS -> 管理密码」页面（管理员密码固定为 password 初始值）；
  * 默认管理员初始密码固定为 password（写入 initial-password.txt，首次登录后请修改）；
  * 新增 /etc/init.d/homelab-bootstrap：每次开机在 nginx/agent 启动前自动恢复
    dist、生成 auth.json 与最小 site.json（修复 site.json 缺失时 agent fail-closed
    导致控制台显示“异常”/局域网访问 403 的问题），并按 proxySecretHex 渲染 nginx locations。

1.0-r10 更新内容
--------------
  * 同步 HomeLab OS 上游至 2026-12-29（b2e461fa）：
    - 多语言：新增越南语、日语翻译，设置页语言切换改为下拉选择；
    - 无线：支持从 TP-Link Deco 读取 AP 数据；
    - 拓扑：支持在 site.json 中指定交换机；
    - 测速：内网上传测速改为 3 路并发 2MB 分片，支持超时中止与安全清理；
    - 流量/终端：修复 /24 网段 GeoIP 归属兜底、24h/6h 终端审计截断与窗口查询；
    - 流量：支持指定国家数据库位置并识别 OpenClash；
    - 修复端口范围核对、ARM CPU 温度、高速内网测速记录、WAN 状态采集/重拨、
      虚拟接口在线判断、未安装 Nikki 时直连设备实时速率显示为 0 等问题；
    - 部署/驱动：支持 arm64 网关部署与 linux/arm64 不覆盖重命名；许可证改为 MIT。
  * 前端 dist 与 agent 二进制按上游最新源码重新构建；
  * 安装、登录、bootstrap 与凭据处理方式与 r9 一致（初始密码仍为 password）。

1.0-r11 更新内容
--------------
  * 局域网设备识别增强（在上游 b2e461fa 上重新合并定制补丁）：
    - 设备名字：优先显示设备在局域网里广播的名字——mDNS（AirPlay / HomeKit /
      Google Cast / device-info 等）、UPnP/SSDP friendlyName、NetBIOS 计算机名；
      例如 HomePod 显示“卧室”、HomeKit 空调控制器显示“空调控制器”、
      Windows 主机显示 DESKTOP-XXXX / LAPTOP-XXXX；
    - 真实图标：内置 IEEE OUI 全表识别厂商（Apple、小米、Aqara、锐捷、ASUS、vivo、
      Espressif 等），并按设备广播的型号（AudioAccessory5,1、MacBook/iPhone/iPad、
      Chromecast、HomeKit / Matter 配件等）匹配对应设备图标与分类；
    - 离线设备红字提示；保留锐捷 AP eWeb 采集、obssUtilPct 同频邻居等定制能力。
  * 前端 dist 与 agent 二进制按合并后的源码重新构建。

1.0-r12 更新内容
--------------
  * 全球流量/代理页支持选择本机代理软件：
    - 新增「代理软件」选择器，可选 Open-Box（sing-box）或 OpenClash（mihomo），
      默认自动探测本机已安装内核并从 Clash API 读取状态、版本、分流规则与连接；
    - 页面上的代理内核名称、运行状态、内核版本、网络栈、代理分流提示改为显示当前
      实际使用的内核（例如 Open-Box / sing-box 1.14.4），不再固定写死 Nikki；
    - 新增 GET/POST /api/v1/proxy/core 接口，选择结果保存在数据目录 proxy-core.json。

1.0-r13 更新内容
--------------
  * 无线 AP 设备图标改为圆形吸顶 AP 造型（Ruijie/Reyee 圆盘），用于拓扑图、设备列表、
    客户端详情与链路条里的 AP 节点；Mesh 节点使用同款圆盘图标（标注 MESH）。
  * 修复「手动添加 / 扫描局域网」添加的锐捷 AP 后台采集问题：该 AP 的无线终端现在会
    自动归属到它（显示无线 SSID、频段、信号强度），无线终端、信号分布、拓扑与 AP 节点
    遥测不再显示为 0 或全部“主路由有线”；AP 上下行射频、信道与带机数同步进入遥测。

1.0-r14 更新内容
--------------
  * 设备详情页新增「修改设备图标」：可从 70 余种设备造型中手动指定，或恢复自动识别；
    按 MAC 保存到 client-icons.json，遥测新增 clients.icon，/api/v1/clients/alias 支持 icon。

1.0-r15 更新内容
--------------
  * 新增「电子围栏」设备类型与图标（围栏立柱 + 电波），支持关键词与已知 MAC
    CC:4D:75:9A:B5:23 固定识别，并加入手动图标选择器与中/英/越/日文案。

1.0-r16 更新内容
--------------
  * 新增「小米中枢网关」设备类型与专属图标（白色圆角机身 + 顶部状态光环 + 橙色 MI 徽标），
    加入手动图标选择器与中/英/越/日文案；按 MAC 94:F8:27:64:7D:25 与主机名
    xiaomi-gateway-hub1 固定识别为「小米中枢网关」。
  * 「蓝牙终端」页在读取不到 bt_service.log 时也会展示已发现的小米中枢网关条目
    （名称 / IP / 图标），并说明独立中枢网关未接入蓝牙子设备日志；不伪造子设备数据。

1.0-r17 更新内容
--------------
  * 修复已知小米中枢网关（MAC 94:F8:27:64:7D:25）仍显示 DHCP 主机名的问题：
    无自定义别名时在设备列表与「蓝牙终端」页统一显示「小米中枢网关」。

1.0-r18 更新内容
--------------
  * 按实物 / 米家设备图重绘设备图标：小米中枢网关（黑色磨砂圆角方盒 + 小号 Xiaomi 字标）、
    Aqara Hub M1S（白色圆形穿孔格栅）、iPhone（白背板单摄 + 黑苹果标 + 彩色壁纸与圆形 Home 键）、
    Apple HomePod（黑编织球 + 彩色触控圆盘）、智能电热毯（菱格毯 + 线控）、
    电子围栏（定位图钉）、电热蚊香液（横置加热器 + 琥珀药液瓶）、
    智能电饭煲（纯白圆角机身 + 上盖横缝）、智能电表（线框六位数字窗 + 闪电圆标 + 三插脚）。
  * 新增「智能通断器」（circuit-breaker）设备类型与图标，加入手动图标选择器和四语文案。
  * 「智能空调」恢复原挂式空调 + 蓝色气流图标。

1.0-r19 更新内容
--------------
  * 「CPU 封装」温度采集补齐 coretemp 兜底：优先 thermal_zone 的
    x86_pkg_temp / cpu-thermal，其次取内核 coretemp 驱动的最高核心温度；
    仍只认真实 CPU 传感器，读不到保持「—」，不拿主板或 SoC 传感器冒充。
  * 仓库新增 docs/HARDWARE_SENSORS.md，逐项记录 CPU 封装、CPU PECI、
    主板温度、VRM 供电、NVMe 固态、风扇转速、PWM 占空比与 CPU 功耗的
    sysfs 采集路径和显示「—」的条件。

1.0-r20 更新内容
--------------
  * 「蓝牙终端」页移除独立小米中枢网关卡片与网关筛选按钮，仅展示蓝牙网关
    日志中的真实 Mesh / BLE 子设备；无日志时显示「蓝牙网关日志不可用」。
  * 网络终端列表中「小米中枢网关」的设备识别与图标保持不变。

1.0-r21 更新内容
--------------
  * 「诊断与终端档案」主机名自动带上采集到的设备名称（mDNS / SSDP /
    NetBIOS / OUI / 设备特征识别），不再显示「--」；已有 DHCP 主机名时
    在后面追加采集名并自动去重。
  * 网关安装/升级后自动开放设备管控写入（自动创建 ctl-armed 标记），
    不再需要手工演练标记；操作者校验、免控保护、确认票据、应急解除与
    救援保护均保留。
  * 终端「累计流量」自动采集：独立 nftables 表 inet homelab_acct
    （forward / input / output 三条链）按客户端 IP 统计上下行字节，
    覆盖直连转发与本机代理流量；按 MAC 累计保存到 client-traffic.json，
    重启与规则刷新不丢数，列表按 KB / MB / GB / TB 显示。
  * 射频「协商峰值」：RG-EAP262e 为 2x2 Wi-Fi 6，40 MHz 2.4G 574 Mbps、
    80 MHz 5G 1201 Mbps（理论 PHY 上限，不等于实测吞吐）。

1.0-r22 更新内容
--------------
  * 拓扑分类分组（如「智能家居 IoT 8」）不再显示 ↑/↓ Mbps 链路速率，
    只显示分组名称与终端台数；AP / 交换机 / 网关与终端仍显示真实速率，
    连线流量动效保持不变。
  * 新设备自动拓扑分组：按采集到的设备类型与名称（mDNS / SSDP /
    NetBIOS / DHCP / OUI）自动归入「个人终端」「影音与音箱」或
    「智能家居 IoT」，未知设备默认归入智能家居 IoT，无需手工配置。

1.0-r23 更新内容
--------------
  * 硬件「端口流量趋势」前台每 15 秒自动刷新当前 5 分钟桶，页面不可见时
    暂停轮询，切换端口或离开页面时中止请求并丢弃过期响应。
  * 窄屏缩略图表独立保留最右侧当前桶，不再与历史柱合并而被高峰值遮住。
  * 同步上游演示站更新：端口历史末桶按已过去时间实时累计，新增演示站自动
    部署工作流（仅上游仓库生效）及相关测试；fork 既有功能保持不变。

1.0-r24 更新内容
--------------
  * 新设备提醒：未信任的新设备离线超过 48 小时后不再提示，并清除其待确认、
    已知、角色与已提醒记录；重新上线会再次作为新设备提醒。
  * 已信任设备：离线超过 90 天自动遗忘，清除已知、角色与最后在线记录；
    重新上线会再次作为新设备提醒。在线期间持续刷新最后在线时间，旧版本
    升级上来的设备从首次观测到离线时开始计算。

1.0-r25 更新内容
--------------
  * 新设备提醒行在「高级管控」后新增上网状态开关：未暂停时显示绿色
    「正常有网」，点击并确认后暂停该设备上网，显示红色「不能上网」；
    再次点击恢复为绿色「正常有网」。

1.0-r26 更新内容
--------------
  * 移除新设备提醒行的「正常有网 / 不能上网」开关，仅保留「信任」「高级管控」。
  * mSATA 盘位图标改为 SSD 线框；流量地图「−」可缩小到完整世界地图。
  * 修复「更新规则」按钮：兼容新版 Mihomo 规则集数组格式并显示更新结果。

1.0-r30 更新内容
--------------
  * 前面板 USB 改为自动识别物理口：从 xHCI 根集线器热插拔端口枚举真实
    外接连接器，同一物理口的 USB 2 / USB 3 双通道合并为一个槽位；本机
    识别为 USB 3.0 #1–#6 共 6 个口，按实际插入的口显示，不再固定 4 个。
  * 板载 USB（removable=fixed 的内置器件）不再在界面上显示。

1.0-r29 更新内容
--------------
  * 板载 USB 器件单独标注：固件标记为不可拔插（removable=fixed）的内置
    USB 设备（如主板上的 CSCTEK USB Audio and HID）不再占用前面板
    USB 槽位，改为独立显示「板载 USB」并附控制器端口号。
  * 外接 USB 设备显示真实 root hub 端口号，不再只有猜测的槽位编号。
  * Console (ttyS0) 文案由「会话活跃 / 待机」改为「内核控制台已启用 /
    内核控制台未启用」，只表示内核控制台已配置，不代表存在串口会话。
