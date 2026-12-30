# 硬件温度与散热采集路径

本文记录 HomeLab OS 前端「硬件规格 / 散热与风扇」卡片中各项指标的**真实采集路径**。
原则：只读内核 sysfs 暴露的真实传感器，读不到就显示「—」，**不用无关传感器或估算值冒充，也不伪造 0**。

## 数据链路

```
Linux sysfs (/sys/class/...)
   → agent 采集函数（agent/collect_host.go、agent/internal/hardware/*）
   → GET /api/v1/telemetry（system.tempC / system.fan / disks；前端规范化后为 snap.router.*）
   → 前端 src/features/hardware/HardwareSpecsCard.tsx、src/components/FanControlCard.tsx
```

## 逐项采集路径

| 前端项目 | JSON 字段 | 采集路径（按顺序） | 源码位置 | 无数据显示条件 |
| --- | --- | --- | --- | --- |
| CPU 封装 | `system.tempC` | ① `/sys/class/thermal/thermal_zone*/type` 为 `x86_pkg_temp` 或 `cpu-thermal` 时读同目录 `temp`（m°C ÷ 1000）<br>② 否则扫描 `/sys/class/hwmon/hwmon*/name` 为 `coretemp` 的设备，读 `temp*_input` 取**最高核心温度**（m°C ÷ 1000） | `agent/collect_host.go`：`readCPUTempCPtr`、`readCoreTempCPtr` | 上述两类 CPU 传感器都不存在或读数无效 → `null` → 显示「—」；`acpitz`、`soc_dts0/1` 等非 CPU 传感器**不会被当作 CPU 封装温度** |
| CPU PECI | `system.fan.cpuPeciC` | `/sys/class/hwmon/hwmon*/temp3_input`（仅在 `name` 以 `it87` 开头且 `fan1_input`、`pwm1` 均存在时） | `agent/internal/hardware/fan.go`：`resolveDirLocked`、`readLocked` | 无 IT87 Super I/O 芯片或未加载 `it87` 驱动 → 0 → 显示「—」 |
| 主板温度 | `system.fan.boardTempC` | ① IT87 `hwmon*/temp1_input`；② 无 IT87 时由 `readACPITempC()` 读 `acpitz` 的 `hwmon*/temp1_input` 或 `/sys/class/thermal/thermal_zone*/temp`（`type=acpitz`） | `agent/internal/hardware/fan.go`：`readLocked`、`readACPITempC` | 既无 IT87 又无 `acpitz` → 0 → 显示「—」 |
| VRM 供电 | `system.fan.vrmTempC` | IT87 `hwmon*/temp2_input` | `agent/internal/hardware/fan.go`：`readLocked` | 无 IT87 → 0 → 显示「—」 |
| 风扇转速 | `system.fan.rpm` | IT87 `hwmon*/fan1_input` | `agent/internal/hardware/fan.go`：`readLocked` | 无 `fan1_input` / `pwm1` → `available=false` → 显示「—」 |
| PWM 占空比 | `system.fan.dutyPct`、`system.fan.mode` | IT87 `hwmon*/pwm1`、`pwm1_enable`（0=full、1=manual/按 `pwm1/255` 换算、2=auto；auto 且有转速时按 `pwm1/255` 换算） | `agent/internal/hardware/fan.go`：`readLocked` | `available=false` → 显示「—」；auto 模式下转速为 0 时显示「自动停转」，不从温度反推占空比 |
| 温控曲线阈值 | `system.fan.autoStartC/AutoStopC/AutoRampC/AutoFullC` | IT87 `pwm1_auto_point1_temp`、`pwm1_auto_point1_temp_hyst`、`pwm1_auto_point2_temp`、`pwm1_auto_point3_temp`（÷1000），起步占空比来自 `pwm1_auto_start × 100 / 255` | `agent/internal/hardware/fan.go`：`readLocked`；前端 `src/features/hardware/HardwareThermalSection.tsx` | 无 IT87 时前端曲线显示的是兜底默认值（25°C / 37°C / 40°C / 75°C），**不是实测寄存器值** |
| NVMe 固态 | `disks[].tempC`（主应用盘 / Overlay 盘的 `nvmeDrive`） | `/sys/class/nvme/<控制器>/hwmon*/temp1_input`，控制器名由主块设备名（如 `nvme0n1` → `nvme0`）推导 | `agent/internal/hardware/collect_storage.go`：`ReadNVMeTempC` | 无 `/dev/nvme*` 或控制器无 hwmon 温度节点 → 0 → 显示「—」 |
| SATA 硬盘（辅助） | `disks[].tempC` | `/sys/class/hwmon/hwmon*/name` 为 `drivetemp` 且 `device/block/<盘名>` 匹配时的 `temp1_input` | `agent/internal/hardware/collect_storage.go`：`ReadSataDriveTempC` | 无 `drivetemp` 驱动/传感器 → 0 |
| CPU 功耗 | `system.cpuPowerW` | `/sys/class/powercap/intel-rapl:0/energy_uj`，按两次采样的能量差 ÷ 时间差换算为 W | `agent/collect_host.go`、`agent/internal/hardware/cpu_power.go` | 无 Intel RAPL 计数器 → 0 |

## 为什么某些机器会显示「—」

- **风扇 / PWM / CPU PECI / VRM**：需要主板 Super I/O（IT87 系列，例如 `it8728`）并加载 `it87` 内核模块，且该 hwmon 目录同时具备 `fan1_input` 与 `pwm1`。缺少任一文件即认为风扇控制不可用。
- **CPU 封装**：r19 起在原有 `x86_pkg_temp` / `cpu-thermal` 之外增加 `coretemp` 兜底（取最高核温）。若内核既无 CPU thermal zone 也未加载 `coretemp`，保持「—」，不拿 `acpitz` / `soc_dts*` 冒充。
- **NVMe 固态**：系统盘不是 NVMe 时没有 `/sys/class/nvme/<ctrl>/hwmon*/temp1_input`， 自然显示「—」；SATA 盘另走 `drivetemp` 路径。
- **自动统计**：所有字段均由 agent 定时采集，无需手工填写；显示「—」表示对应传感器在本机不存在，而不是采集失败或配置错误。

## 相关测试

- `agent/telemetry_honesty_test.go`：`TestReadCPUTempCPtrNilWhenUnavailable`、`TestReadCoreTempCPtrHottestCoreOnly`
- `agent/p0_security_test.go`、`agent/root_hotspots_coverage_test.go`：thermal zone 采集回归
- `agent/fan_test.go`：IT87 hwmon 风扇与温度传感器回归
