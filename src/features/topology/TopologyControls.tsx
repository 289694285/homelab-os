import { tr } from "../../i18n/index.ts";
import {
  IconArrowDown as ArrowDown,
  IconArrowRight as ArrowRight,
  IconLocateFixed as LocateFixed,
  IconMinus as Minus,
  IconPlus as Plus,
} from "../../components/v5/KubaiIcons";

export function TopologyControls({
  zoom,
  orientation,
  onOrientationChange,
  onZoomByButton,
  onFitView,
}: {
  zoom: number;
  orientation: "horizontal" | "vertical";
  onOrientationChange: (next: "horizontal" | "vertical") => void;
  onZoomByButton: (next: number) => void;
  onFitView: () => void;
}) {
  const button = "grid size-8 place-items-center text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)] disabled:opacity-35";
  const card = "overflow-hidden rounded-[var(--u5-r-sm)] border border-[var(--u5-border)] bg-[var(--u5-surface)]";
  const vertical = orientation === "vertical";
  const switchLabel = vertical ? tr("切换为横向") : tr("切换为竖向");
  return (
    <div role="group" aria-label={tr("画布控制")} className="flex flex-col gap-2">
      <div className={`divide-y divide-[var(--u5-border)] ${card}`}>
        <button
          type="button"
          className={button}
          onClick={() => onOrientationChange(vertical ? "horizontal" : "vertical")}
          aria-label={switchLabel}
          title={switchLabel}
        >
          {vertical ? <ArrowRight size={15} /> : <ArrowDown size={15} />}
        </button>
        <button type="button" className={button} onClick={onFitView} aria-label={tr("适应当前屏幕")} title={tr("适应当前屏幕")}>
          <LocateFixed size={15} />
        </button>
      </div>
      <div className={`divide-y divide-[var(--u5-border)] ${card}`}>
        <button
          type="button"
          className={button}
          aria-label={tr("放大")}
          title={tr("放大")}
          disabled={zoom >= 3.999}
          onClick={() => onZoomByButton(Math.min(4, +(zoom * 1.25).toFixed(3)))}
        >
          <Plus size={15} />
        </button>
        <button
          type="button"
          className="u5-mono grid h-7 min-w-8 place-items-center px-1 text-[length:var(--u5-fs-xs)] tabular-nums text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
          onClick={() => onZoomByButton(1)}
          aria-label={tr("重置缩放")}
          title={tr("重置缩放")}
        >
          {Math.round(zoom * 100)}%
        </button>
        <button
          type="button"
          className={button}
          aria-label={tr("缩小")}
          title={tr("缩小")}
          disabled={zoom <= 0.241}
          onClick={() => onZoomByButton(Math.max(0.24, +(zoom / 1.25).toFixed(3)))}
        >
          <Minus size={15} />
        </button>
      </div>
    </div>
  );
}
