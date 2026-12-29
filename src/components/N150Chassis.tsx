import { tr } from "../i18n/index.ts";
import { memo, useEffect, useState, type ReactNode } from "react";
import { ChassisLead } from "./ChassisLead";
import { FanRotor } from "./FanRotor";
import type { EthernetPort, HardwareIOTelemetry } from "../types/network";

import { framePose, panelScaleY, presetPose, shell, useChassisOrbit, type Perspective } from "./useChassisOrbit";
export type { Perspective } from "./useChassisOrbit";
export { N150Defs } from "./N150Defs";

// Generic front panel for a compact x86 gateway: power, storage LED and two USB 3.0 ports.
export const frontKeys = ["Power", "HDD", "USB 3.0 #1", "USB 3.0 #2"];
export const rearKeys = ["DC-12V", "ETH0", "ETH1", "ETH2", "ETH3", "ETH4", "ETH5"];
// Socket centres in the rear panel's viewBox, shared by the artwork, lights and plugs.
const jackY = 334;

/** Ethernet port ids actually present on the gateway, in panel order. */
export function chassisEthernetIds(ports?: EthernetPort[]): string[] {
  const ids = (ports ?? [])
    .map((p) => p.id.toUpperCase())
    .filter((id) => /^ETH\d+$/.test(id));
  const unique = Array.from(new Set(ids)).slice(0, 6);
  return unique.length ? unique : ["ETH0", "ETH1"];
}

type RearSlot = { id: string; x: number };
// The rear panel adapts to the physical port count: dual-NIC boxes get a centred,
// roomier layout instead of six cramped sockets.
function rearLayout(ids: string[]): { powerX: number; jacks: RearSlot[] } {
  const n = ids.length;
  if (n === 1) return { powerX: 330, jacks: [{ id: ids[0], x: 520 }] };
  if (n === 2) return { powerX: 292, jacks: [{ id: ids[0], x: 472 }, { id: ids[1], x: 596 }] };
  if (n >= 6) return { powerX: 204, jacks: rearKeys.slice(1).map((id, i) => ({ id, x: 280 + i * 92 })) };
  const left = 356, right = 792, step = (right - left) / (n - 1);
  return { powerX: 242, jacks: ids.map((id, i) => ({ id, x: Math.round(left + i * step) })) };
}
const repeat = (n: number, draw: (i: number) => ReactNode) => Array.from({ length: n }, (_, i) => draw(i));

// Precompute the 20 curved vent cutouts as rotated subpaths so the cover plate punches real
// evenodd holes over the fan well — zero SVG <clipPath> and zero CSS filter inside 3D WebKit layers.
const ventBase: Array<[string, number[]]> = [
  ["M", [-5, -47]],
  ["C", [18, -76, 27, -111, 20, -145]],
  ["Q", [18, -155, 29, -156]],
  ["L", [39, -154]],
  ["Q", [47, -153, 47, -144]],
  ["C", [45, -101, 28, -69, 3, -44]],
  ["Q", [-4, -39, -5, -47]],
];
const ventCutoutsPath = Array.from({ length: 20 }, (_, i) => {
  const a = (i * 18 * Math.PI) / 180;
  const c = Math.cos(a), s = Math.sin(a);
  const segs = ventBase.map(([cmd, coords]) => {
    const rot: string[] = [];
    for (let j = 0; j < coords.length; j += 2) {
      const rx = coords[j] * c - coords[j + 1] * s;
      const ry = coords[j] * s + coords[j + 1] * c;
      rot.push(`${rx.toFixed(2)} ${ry.toFixed(2)}`);
    }
    return cmd + rot.join(" ");
  });
  return segs.join("") + "Z";
}).join(" ");
const roundedSquarePath = (half: number, r: number) =>
  `M${-half + r} ${-half}H${half - r}Q${half} ${-half} ${half} ${-half + r}V${half - r}Q${half} ${half} ${half - r} ${half}H${-half + r}Q${-half} ${half} ${-half} ${half - r}V${-half + r}Q${-half} ${-half} ${-half + r} ${-half}Z`;
const boardOuterPath = `${roundedSquarePath(206, 5)} ${ventCutoutsPath}`;
const boardInnerPath = `${roundedSquarePath(204, 4)} ${ventCutoutsPath}`;

const BoardPlate = memo(function BoardPlate() {
  return (
    <g>
      <path fillRule="evenodd" d={boardOuterPath} fill="url(#bk-top)" stroke="#0c0d0e" strokeWidth="2.5" />
      <path fillRule="evenodd" d={boardInnerPath} fill="url(#bk-grain)" stroke="#707174" strokeWidth="1" />
      {[-184, 184].flatMap((x) =>
        [-184, 184].map((y) => (
          <use
            key={x + ":" + y}
            href="#bk-screw"
            transform={`translate(${x} ${y}) rotate(${x + y + 22}) scale(.82)`}
          />
        )),
      )}
    </g>
  );
});

function Rotor({ rpm, still }: { rpm?: number; still?: boolean }) {
  const blades = repeat(7, (i) => (
    <path
      key={i}
      transform={`rotate(${(360 * i) / 7})`}
      d="M-21 -32C-55 -81 -33 -152 28 -170Q82 -170 97 -141C37 -135 53 -62 20 -35Z"
      fill="url(#bk-blade)"
      stroke="#3f464f"
      strokeWidth="1.8"
    />
  ));
  return (
    <g transform="translate(480 253) scale(1.18)">
      <circle r="180" fill="#030405" />
      {still ? blades : <FanRotor rpm={rpm} radius={172}>{blades}</FanRotor>}
      <circle r="45" fill="url(#bk-head)" />
      <circle
        r="168"
        fill="url(#bk-fan-glow)"
        opacity={rpm ? 0.72 : 0}
        style={{ transition: "opacity 750ms ease" }}
      />
      <circle r="160" stroke="#020406" strokeWidth="9" fill="none" opacity=".72" />
      <BoardPlate />
    </g>
  );
}

// Six raised ribs with thin recessed fins between them, continuous across the lid.
const ribs = Array.from({length: 6}, (_, i) => 210 + i * 108);
const Lid = memo(function Lid() {
  return (
    <g>
      <rect x="76" y="-52" width="808" height="610" fill="#08090b" />
      {repeat(35, i => (
        <rect key={i} x={121 + i * 21} y="-52" width="5" height="610" fill="url(#bk-fin)" />
      ))}
      {ribs.map(x => (
        <g key={x} transform={`translate(${x - 26} -52)`}>
          <rect width="52" height="610" fill="url(#bk-top)" />
          {repeat(4, i => <path key={i} d={`M${6+i*12} 0v610`} stroke="#151618" strokeWidth="5" />)}
          <path d="M0 0v610M51 0v610" stroke="#6e7073" strokeWidth="1.5" />
        </g>
      ))}
      {[76, 848].map(x => <rect key={x} x={x} y="-52" width="36" height="610" fill="url(#bk-rail)" />)}
    </g>
  );
});

// The reference face measures 966 x 280 with a 31px D-shaped vent at each end.
const leftVent = "M88 210H81Q59 210 59 232V374Q59 396 81 396H88Z";
const rightVent = "M872 210H879Q901 210 901 232V374Q901 396 879 396H872Z";
const Bezel = memo(function Bezel() {
  return (
    <g>
      <rect x="110" y="185" width="740" height="61" fill="#08090b" />
      {repeat(35, i => (
        <path key={i} d={`M${123+i*21} 212v30`} stroke="#494a4e" strokeWidth="5" />
      ))}
      {ribs.map(x => (
        <g key={x} transform={`translate(${x} 185)`}>
          <path d="M-26 0H26V8H6V58H-6V8H-26Z" fill="#414246" />
          {repeat(4, i => <path key={i} d={`M${-20+i*12} 0v4`} stroke="#121315" strokeWidth="5" />)}
        </g>
      ))}
      <path
        fillRule="evenodd"
        d={`M113 185V237Q113 244 120 244H840Q847 244 847 237V185H882Q929 185 929 233V373Q929 421 880 421H80Q31 421 31 373V233Q31 185 78 185Z
          ${leftVent} ${rightVent}`}
        fill="url(#bk-body)"
        stroke="#0a0b0c"
        strokeWidth="3"
      />
      <path
        d="M32 234Q32 186 78 186H112M848 186H882Q928 186 928 234M115 245H845"
        stroke="#888a8c"
        strokeWidth="1.7"
        fill="none"
      />
      {[1, -1].map((sign) => (
        <g key={sign} transform={sign === 1 ? "" : "translate(960 0) scale(-1 1)"}>
          <path d={leftVent} fill="none" stroke="#101114" strokeWidth="3" />
          <path d="M58 374Q58 397 81 397H89V210" fill="none" stroke="#696c70" strokeWidth="1.6" />
        </g>
      ))}
      <rect x="123" y="249" width="714" height="164" rx="7" fill="url(#bk-face)" stroke="#151618" />
      <rect x="123" y="249" width="714" height="164" rx="7" fill="url(#bk-grain)" />
      <path
        d="M137 254H823V260a16 16 0 0 0 0 32V372a16 16 0 0 0 0 32V408H137V404a16 16 0 0 0 0 -32V292a16 16 0 0 0 0 -32Z"
        stroke="#dedfe1"
        strokeWidth="1.7"
        fill="none"
      />
      {[137, 823].flatMap((x) =>
        [276, 388].map((y) => (
          <use key={x + ":" + y} href="#bk-screw" transform={`translate(${x} ${y}) rotate(${(x * y) % 60})`} />
        )),
      )}
    </g>
  );
});

function linked(port?: EthernetPort) {
  return !!port && port.status.startsWith("up");
}

// The samples report throughput, not electrical LED pulses. Compress the range
// logarithmically and cap the visual cadence at 2.5 cycles / second.
export function activityInterval(port?: EthernetPort) {
  if (!linked(port) || !port?.ratesValid) return;
  if (typeof port.rxMbps !== "number" || typeof port.txMbps !== "number") return;
  const rate = port.rxMbps + port.txMbps;
  if (!Number.isFinite(rate) || rate <= 0 || port.rxMbps < 0 || port.txMbps < 0) return;
  return Math.max(400, Math.round(1500 / (1 + .85 * Math.log10(1 + 20 * rate))));
}

function LED({x, y, color, interval, delay}: {
  x: number; y: number; color?: string; interval?: number; delay?: number;
}) {
  return (
    <g transform={`translate(${x} ${y})`}>
      <rect x="-8" y="-6" width="16" height="12" rx="2" fill="#070809" />
      <g className={interval ? "bk-activity" : undefined} style={interval ? {
        animationDuration: `${interval}ms`, animationDelay: `-${delay}ms`,
      } : undefined}>
        {color && <circle r="15" fill={color} opacity=".24" />}
        <rect x="-6.7" y="-4.8" width="13.4" height="9.6" rx="2" fill={color || "#3b3b2c"} />
        <path d="M-5 -3H2" stroke="#fff" strokeOpacity=".6" strokeWidth="1.5" />
      </g>
    </g>
  );
}

function PortLights({port, still = false}: {port?: EthernetPort; still?: boolean}) {
  const up = linked(port);
  const fast = (port?.speedMbps ?? 0) >= 2500;
  const interval = still ? undefined : activityInterval(port);
  const colors = fast ? ["#5bf683", "#46e3fc"] : ["#ffbe46", "#5bf683"];
  return (
    <>
      <LED x={-30} y={20} color={up ? colors[0] : undefined} interval={interval} delay={Number(port?.id.slice(-1) || 0) * 137} />
      <LED x={30} y={20} color={up ? colors[1] : undefined} />
    </>
  );
}

function Jack({ port, serial = false, still = false }: { port?: EthernetPort; serial?: boolean; still?: boolean }) {
  return (
    <g>
      <rect x="-43" y="-32" width="86" height="64" fill="#08090b" rx="3" stroke="#0c0d0f" strokeWidth="3" />
      <rect x="-41" y="-31" width="82" height="62" rx="1.4" fill="url(#bk-jack)" />
      <path
        d="M-33 -22H33V-10H30V7H23V15H15V25H-15V15H-23V7H-30V-10H-33Z"
        fill="url(#bk-cavity)"
        stroke="#050608"
        strokeWidth="2"
      />
      <path d="M-39 -28H39M-39 29H39" stroke="#fff" strokeOpacity=".75" />
      {repeat(8, (i) => (
        <rect key={i} x={-21 + i * 5.7} y="-20" width="2.3" height="12" rx=".8" fill="url(#bk-gold)" />
      ))}
      <path d="M-29 -5H29L23 6H-23Z" fill="#07080a" />
      {!serial && <PortLights port={port} still={still} />}
    </g>
  );
}

function USB({ blue, active }: { blue: boolean; active?: boolean }) {
  return (
    <g>
      <rect x="-37" y="-16" width="74" height="32" rx="4" fill="url(#bk-jack)" stroke="#0b0d0f" strokeWidth="2" />
      <rect x="-32" y="-12" width="64" height="24" rx="2" fill="url(#bk-cavity)" />
      <path d="M-29 -10H29V3H-29Z" fill={blue ? "#0874d5" : "#1c1d1f"} stroke={blue ? "#42b3ff" : "#44474b"} />
      {repeat(4, (i) => (
        <rect key={i} x={-21 + i * 12} y="-9" width="6" height="6" rx="1" fill="url(#bk-gold)" opacity=".8" />
      ))}
      {blue && repeat(5, (i) => <path key={i} d={`M${-25 + i * 11} -3l5 5`} stroke="#69c4ff" strokeWidth="2.3" />)}
      {active && (
        <rect
          x="-37"
          y="-16"
          width="74"
          height="32"
          rx="4"
          fill="none"
          stroke="#52e6ff"
          strokeWidth="3"
          style={{ filter: "drop-shadow(0 0 6px #04bfff)" }}
        />
      )}
    </g>
  );
}

type PanelProps = {
  ports: EthernetPort[];
  io?: HardwareIOTelemetry;
  online: boolean;
  artPrefix?: string;
};
function Face({ front, ports, io, online, still, artPrefix }: PanelProps & { front: boolean; still?: boolean }) {
  const hit = (id: string, x: number, y: number, w: number, h: number, art: ReactNode) => (
    <g key={id} transform={`translate(${x} ${y})`} className={still ? undefined : "bk-hit"}>
      {front && artPrefix ? <g id={`${artPrefix}-${frontKeys.indexOf(id)}`}>{art}</g> : art}
      {!still && <rect
        x={-w / 2}
        y={-h / 2}
        width={w}
        height={h}
        fill="transparent"
        data-port={id}
      />}
    </g>
  );
  return (
    <g
      fill="#f4f5f6"
      fontFamily="Arial, sans-serif"
      fontWeight="bold"
      fontSize="15"
      letterSpacing="1.2"
      textAnchor="middle"
    >
      {front ? (
        <>
          {hit(
            "Power",
            240,
            317,
            47,
            88,
            <>
              <text y="-35" fontSize="20">
                ⏻
              </text>
              <circle r="19" fill="#0e0f10" stroke="#565759" />
              <circle
                r="16"
                fill="url(#bk-head)"
                stroke={online ? "#93e4ff" : "#64686b"}
                strokeWidth="1.8"
                style={online ? { filter: "drop-shadow(0 0 4px #51caff)" } : undefined}
              />
              <path
                d="M0 -10V0M-5 -6A8 8 0 1 0 5 -6"
                stroke="#fff"
                fill="none"
                strokeWidth="2.5"
                strokeLinecap="round"
              />
            </>,
          )}
          {hit(
            "HDD",
            296,
            312,
            41,
            79,
            <>
              <text y="-27" fontSize="12">
                HDD
              </text>
              <circle r="9" fill="#0a100c" />
              <circle r="6.6" fill={(io?.diskActiveMBs ?? 0) > 0 ? "#33fa69" : "#134327"} />
              {!!io?.diskActiveMBs && (
                <circle
                  r="11"
                  fill="#41fb72"
                  className="bk-pulse"
                  style={{ animationDuration: `${1.7 / (1 + Math.log10(1 + io.diskActiveMBs * 100))}s` }}
                />
              )}
              <circle r="2.2" cx="-2" cy="-2" opacity=".6" />
            </>,
          )}
          {/* Plain louvre grille keeps the faceplate balanced without inventing ports. */}
          {repeat(5, (i) => (
            <rect key={i} x={384 + i * 27} y="298" width="11" height="66" rx="5.5" fill="#111214" stroke="#2c2e31" />
          ))}
          <path
            d="M613 284h25l-4 -3m4 3l-4 3m-12 -3l5 -5h5m-6 5l5 5h5"
            fill="none"
            stroke="#f3f4f6"
            strokeWidth="1.8"
          />
          <circle cx="600" cy="284" r="3" fill="#f4f5f6" />
          {[0, 1].map((i) =>
            hit(
              `USB 3.0 #${i + 1}`,
              648,
              316 + i * 36,
              82,
              36,
              <USB blue active={io?.usb3Slots?.[i]?.state === "connected"} />,
            ),
          )}
        </>
      ) : (
        (() => {
          const { powerX, jacks } = rearLayout(chassisEthernetIds(ports));
          return (
            <>
              {hit(
                "DC-12V",
                powerX,
                326,
                65,
                88,
                <>
                  <text y="-40">DC-12V</text>
                  <circle r="22" fill="url(#bk-jack)" stroke="#121316" strokeWidth="3" />
                  <circle r="17" fill="url(#bk-cavity)" />
                  <circle r="5" fill="url(#bk-gold)" />
                  <path d="M-12 9L-6 15M10 11L13 7" stroke="#bcbfc4" strokeWidth="3" />
                </>,
              )}
              {jacks.map(({ id, x }) =>
                hit(
                  id,
                  x,
                  jackY,
                  91,
                  83,
                  <>
                    <text y="-46">{id}</text>
                    <Jack port={ports.find((p) => p.id.toUpperCase() === id)} still={still} />
                  </>,
                ),
              )}
              <use href="#bk-screw" transform="translate(682 387) rotate(-13) scale(1.14)" />
            </>
          );
        })()
      )}
      {[front ? 247 : 190, front ? 680 : 777].map((x, i) => (
        <g key={x}>
          <use x={x} y="386" href="#bk-plug" />
          <use x={x + (i ? -42 : 42)} y="382" href="#bk-wifi" />
        </g>
      ))}
    </g>
  );
}

// The aluminium side rails are extruded along the depth of the chassis.
// Short tangent surfaces join them to the lid and follow the rounded end caps.
const SideRails = memo(function SideRails() {
  const {width, height, depth, corner} = shell;
  const steps = 5;
  const arc = Math.PI / (2 * steps);
  const span = 2 * corner * Math.tan(arc / 2);
  return (
    <>
      {[-1, 1].map(sign => (
        <div key={sign} className="bk-side" style={{
          width: depth, height: height - corner * 2 + 1,
          transform: `translate(-50%, -50%) rotateY(${90 * sign}deg) translateZ(${width / 2}px)`,
        }} />
      ))}
      {/* Inward-facing walls surround the opening, leaving an unobstructed sightline. */}
      {[-1, 1].map(side => (
        <div key={side} className="bk-vent" style={{transform: `translateX(${side * 406.5}px)`}}>
          {[-1, 1].map(sign => (
            <div key={sign} style={{width: depth, height: 186 * panelScaleY,
              transform: `translate(-50%,-50%) translate3d(${sign * 14.5}px,0px,0) rotateY(${-90 * sign}deg)`}} />
          ))}
          {[-1, 1].map(sign => (
            <div key={sign} style={{width: 29, height: depth,
              transform: `translate(-50%,-50%) translateY(${sign * 93 * panelScaleY}px) rotateX(${90 * sign}deg)`}} />
          ))}
        </div>
      ))}
      {[-1, 1].flatMap(side => [-1, 1].map(vertical => repeat(steps, i => {
        const a = (i + 0.5) * arc;
        const x = side * (width / 2 - corner + corner * Math.cos(a));
        const y = vertical * (height / 2 - corner + corner * Math.sin(a));
        const light = vertical < 0 ? [33, 42, 54, 67, 49][i] : [29, 24, 21, 18, 16][i];
        return (
          <div key={side + "/" + vertical + "/" + i} className="bk-edge" style={{
            width: depth, height: span + 1,
            background: `rgb(${light} ${light + 1} ${light + 4})`,
            transform: `translate(-50%, -50%) translate(${x}px, ${y}px) rotateZ(${side * vertical * a}rad) rotateY(${side * 90}deg)`,
          }} />
        );
      })))}
    </>
  );
});

const {width, height, depth, corner} = shell;
const shadowStyle = {
  width: width - 2 * corner,
  height: depth,
  transform: `translate(-50%, -50%) rotateX(90deg) translateZ(-${height / 2 + 3}px)`,
};
const lidStyle = {width: width - 2 * corner, height: depth,
  transform: `translate(-50%, -50%) rotateX(90deg) translateZ(${height / 2}px)`};
const panelStyle = (front: boolean) => ({width, height,
  transform: `translate(-50%, -50%) rotateY(${front ? 180 : 0}deg) translateZ(${depth / 2}px)`});

type InteractiveChassisProps = PanelProps & {
  size?: undefined;
  view: Perspective;
  manual?: boolean;
  onCamera: (view: Perspective, manual: boolean) => void;
  select: (id: string) => void;
  rpm?: number;
};

type StaticChassisProps = {
  size: number;
  ports?: EthernetPort[];
  leads?: boolean;
};

export type ChassisProps = InteractiveChassisProps | StaticChassisProps;

function N150InteractiveChassis({ view, rpm, manual = false, onCamera, select, ...props }: InteractiveChassisProps) {
  const { stage, body, controls } = useChassisOrbit(view, manual, onCamera, select);
  const interactiveLayout = rearLayout(chassisEthernetIds(props.ports));
  const [visible, setVisible] = useState(true);
  useEffect(() => {
    const el = stage.current!;
    let inView = true;
    const update = () => setVisible(inView && !document.hidden);
    const observer = new IntersectionObserver(([entry]) => {
      inView = entry.isIntersecting;
      update();
    });
    observer.observe(el);
    document.addEventListener("visibilitychange", update);
    update();
    return () => {
      document.removeEventListener("visibilitychange", update);
      observer.disconnect();
    };
  }, [stage]);
  return (
    <div className="bk-drawing" data-visible={visible} role="group" tabIndex={0} ref={stage} {...controls}
      aria-label={tr("机箱，拖动或用方向键旋转，轻点顶盖俯视，回车切换正背面，Home 键回正")}>
      <div className="bk-orbit" ref={body} aria-hidden="true">
        <div className="bk-shadow" style={shadowStyle} />
        <SideRails />
        <ChassisLead id="DC-12V" kind="dc" x={interactiveLayout.powerX} y={326} spread={-37} plugged={props.online} />
        {interactiveLayout.jacks.map(({ id, x }, index) => {
          const port = props.ports.find(p => p.id.toUpperCase() === id);
          const up = props.online && linked(port);
          return (
            <ChassisLead
              key={id}
              id={id}
              kind="rj45"
              x={x}
              y={jackY - 4}
              spread={(index - (interactiveLayout.jacks.length - 1) / 2) * (interactiveLayout.jacks.length > 2 ? 10 : 16)}
              plugged={up}
              isWan={port?.role === "WAN1"}
              rxMbps={up && port?.ratesValid ? port.rxMbps : undefined}
              txMbps={up && port?.ratesValid ? port.txMbps : undefined}
            />
          );
        })}
        <svg viewBox="76 -52 808 610" className="bk-lid" data-face="top" style={lidStyle}>
          <Lid />
          <Rotor rpm={visible ? rpm : undefined} />
        </svg>
        {[false, true].map(front => (
          <svg key={String(front)} viewBox="32 185 896 236" preserveAspectRatio="none" data-face={front ? "front" : "rear"}
            style={panelStyle(front)}>
            <Bezel />
            <Face {...props} front={front} />
          </svg>
        ))}
      </div>
    </div>
  );
}

export function N150Chassis(props: ChassisProps) {
  if (typeof props.size === "number") {
    const { size, ports, leads = false } = props;
    const pose = presetPose("rear", 0);
    const boxH = leads ? Math.round(size * 0.58) : size / 2;
    const { transform, project } = framePose(pose, size, boxH, leads);
    const staticProject = leads ? { project, yaw: pose.yaw, pitch: pose.pitch } : undefined;
    const online = Boolean(ports && ports.length > 0);
    return (
      <div className="bk-mini" style={{ width: size, height: boxH }} aria-hidden="true">
        <div className="bk-orbit" style={{ transform }}>
          <div className="bk-shadow" style={shadowStyle} />
          <SideRails />
          {leads && (() => {
            const layout = rearLayout(chassisEthernetIds(ports));
            return (
              <>
                <ChassisLead id="DC-12V" kind="dc" x={layout.powerX} y={326} spread={-37} plugged={online} staticProject={staticProject} />
                {layout.jacks.map(({ id, x }, index) => {
                  const port = ports?.find(p => p.id.toUpperCase() === id);
                  const up = online && linked(port);
                  return (
                    <ChassisLead
                      key={id}
                      id={id}
                      kind="rj45"
                      x={x}
                      y={jackY - 4}
                      spread={(index - (layout.jacks.length - 1) / 2) * (layout.jacks.length > 2 ? 10 : 16)}
                      plugged={up}
                      isWan={id === "ETH0"}
                      rxMbps={up && port?.ratesValid ? port.rxMbps : undefined}
                      txMbps={up && port?.ratesValid ? port.txMbps : undefined}
                      staticProject={staticProject}
                    />
                  );
                })}
              </>
            );
          })()}
          <svg viewBox="76 -52 808 610" className="bk-lid" data-face="top" style={lidStyle}>
            <Lid />
            <Rotor still />
          </svg>
          <svg viewBox="32 185 896 236" preserveAspectRatio="none" data-face="rear" style={panelStyle(false)}>
            <Bezel />
            <Face front={false} ports={ports ?? []} online={online} still />
          </svg>
        </div>
      </div>
    );
  }
  return <N150InteractiveChassis {...props} />;
}
