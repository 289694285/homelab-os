import { tr } from "../i18n/index.ts";
import type { DeviceKind } from "../types/network";

/** Every kind HardwareGlyph can draw for a client; mirrored by clientIconKinds on the agent. */
const ALL_DEVICE_ICON_KINDS: readonly DeviceKind[] = [
  "mac-mini", "macbook", "ipad", "watch", "iphone", "apple-tv", "homepod", "router-ap",
  "mesh-ap", "switch", "pc-tower", "laptop", "ethernet-adapter", "tv", "tv-box",
  "home-assistant", "smart-meter", "xiaomi-gateway", "xiaomi-central-hub", "aqara-hub", "rice-cooker",
  "circuit-breaker", "electric-blanket", "mosquito-liquid", "phone", "phone-xiaomi", "phone-huawei",
  "phone-samsung", "phone-oppo", "phone-vivo", "phone-pixel", "camera", "projector",
  "speaker", "speaker-screen", "ceiling-light", "ceiling-fan", "vacuum", "ac", "curtain",
  "kettle", "water-purifier", "range-hood", "clothes-airer", "towel-warmer", "smart-plug",
  "washer", "dryer", "refrigerator", "pedestal-fan", "air-purifier", "blender",
  "wall-switch", "wireless-switch", "light-strip", "downlight", "door-lock",
  "smart-toilet", "smart-scale", "window-sensor", "water-leak", "temp-sensor",
  "presence-sensor", "electronic-fence", "appliance", "smart-hub", "console", "iot",
];

const KIND_SET: ReadonlySet<string> = new Set(ALL_DEVICE_ICON_KINDS);

export function isDeviceIconKind(value: unknown): value is DeviceKind {
  return typeof value === "string" && KIND_SET.has(value);
}

export interface DeviceIconOption {
  kind: DeviceKind;
  label: string;
}

export interface DeviceIconGroup {
  title: string;
  options: DeviceIconOption[];
}

/** Icon catalogue offered by the per-device icon picker, grouped for browsing. */
export const DEVICE_ICON_GROUPS: readonly DeviceIconGroup[] = [
  {
    title: tr("手机与电脑"),
    options: [
      { kind: "iphone", label: "iPhone" },
      { kind: "ipad", label: "iPad" },
      { kind: "macbook", label: "MacBook" },
      { kind: "mac-mini", label: "Mac mini" },
      { kind: "watch", label: "Apple Watch" },
      { kind: "phone", label: tr("智能手机") },
      { kind: "phone-xiaomi", label: tr("小米 / Redmi 手机") },
      { kind: "phone-huawei", label: tr("华为 / 荣耀手机") },
      { kind: "phone-samsung", label: "Samsung Galaxy" },
      { kind: "phone-oppo", label: tr("OPPO / 一加手机") },
      { kind: "phone-vivo", label: tr("vivo / iQOO 手机") },
      { kind: "phone-pixel", label: "Google Pixel" },
      { kind: "pc-tower", label: tr("台式电脑") },
      { kind: "laptop", label: tr("笔记本电脑") },
    ],
  },
  {
    title: tr("网络与影音"),
    options: [
      { kind: "router-ap", label: tr("无线 AP") },
      { kind: "mesh-ap", label: tr("无线 Mesh 节点") },
      { kind: "switch", label: tr("交换机") },
      { kind: "tv", label: tr("电视") },
      { kind: "tv-box", label: tr("电视盒子") },
      { kind: "apple-tv", label: "Apple TV" },
      { kind: "speaker", label: tr("智能音箱") },
      { kind: "speaker-screen", label: tr("触屏音箱") },
      { kind: "homepod", label: "HomePod" },
      { kind: "projector", label: tr("投影仪") },
      { kind: "camera", label: tr("摄像机") },
      { kind: "console", label: tr("游戏主机") },
      { kind: "home-assistant", label: "Home Assistant" },
    ],
  },
  {
    title: tr("智能家居"),
    options: [
      { kind: "smart-hub", label: tr("智能家居网关") },
      { kind: "aqara-hub", label: tr("Aqara 网关") },
      { kind: "xiaomi-gateway", label: tr("小米网关") },
      { kind: "xiaomi-central-hub", label: tr("小米中枢网关") },
      { kind: "smart-meter", label: tr("智能电表") },
      { kind: "smart-plug", label: tr("智能插座") },
      { kind: "wall-switch", label: tr("智能开关") },
      { kind: "wireless-switch", label: tr("无线开关") },
      { kind: "ceiling-light", label: tr("吸顶灯") },
      { kind: "ceiling-fan", label: tr("吊扇灯") },
      { kind: "light-strip", label: tr("灯带") },
      { kind: "downlight", label: tr("筒灯") },
      { kind: "curtain", label: tr("窗帘") },
      { kind: "vacuum", label: tr("扫地机器人") },
      { kind: "air-purifier", label: tr("空气净化器") },
      { kind: "ac", label: tr("空调") },
      { kind: "refrigerator", label: tr("冰箱") },
      { kind: "washer", label: tr("洗衣机") },
      { kind: "dryer", label: tr("干衣机") },
      { kind: "kettle", label: tr("电水壶") },
      { kind: "rice-cooker", label: tr("电饭煲") },
      { kind: "circuit-breaker", label: tr("智能通断器") },
      { kind: "water-purifier", label: tr("净水器") },
      { kind: "range-hood", label: tr("油烟机") },
      { kind: "clothes-airer", label: tr("晾衣机") },
      { kind: "towel-warmer", label: tr("毛巾架") },
      { kind: "pedestal-fan", label: tr("风扇") },
      { kind: "blender", label: tr("破壁机") },
      { kind: "electric-blanket", label: tr("电热毯") },
      { kind: "mosquito-liquid", label: tr("电热蚊香液") },
      { kind: "door-lock", label: tr("智能门锁") },
      { kind: "smart-toilet", label: tr("智能马桶") },
      { kind: "smart-scale", label: tr("体脂秤") },
      { kind: "temp-sensor", label: tr("温湿度计") },
      { kind: "window-sensor", label: tr("门窗感应器") },
      { kind: "water-leak", label: tr("水浸卫士") },
      { kind: "presence-sensor", label: tr("人在传感器") },
      { kind: "electronic-fence", label: tr("电子围栏") },
      { kind: "appliance", label: tr("家电") },
      { kind: "iot", label: tr("其他智能设备") },
    ],
  },
];
