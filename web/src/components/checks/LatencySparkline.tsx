import { cn } from "@/lib/utils";

export interface SparklineSample {
  timestamp: string;
  valueMs: number;
  passed: boolean;
}

interface LatencySparklineProps {
  points: SparklineSample[];
  width?: number;
  height?: number;
  className?: string;
  ariaLabel?: string;
  showArea?: boolean;
}

export function LatencySparkline({
  points,
  width = 112,
  height = 24,
  className,
  ariaLabel,
  showArea = false,
}: LatencySparklineProps) {
  if (points.length === 0) {
    return <span className="font-mono text-[12px] text-ink-faint">—</span>;
  }

  const padX = 2;
  const padY = 3;
  const innerW = Math.max(width - padX * 2, 1);
  const innerH = Math.max(height - padY * 2, 1);

  const values = points.map((p) => Math.max(0, p.valueMs));
  const minVal = Math.min(...values);
  const maxVal = Math.max(...values);
  const span = maxVal - minVal;

  const coords = points.map((pt, idx) => {
    const x = points.length === 1 ? padX + innerW / 2 : padX + (idx / (points.length - 1)) * innerW;
    const norm = span === 0 ? 0.5 : (Math.max(0, pt.valueMs) - minVal) / span;
    const y = padY + (1 - norm) * innerH;
    return { x, y, passed: pt.passed, valueMs: pt.valueMs };
  });

  const linePoints = coords.map((c) => `${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(" ");
  const baselineY = (padY + innerH).toFixed(1);
  const firstCoord = coords[0];
  const lastCoord = coords[coords.length - 1];
  const areaPoints =
    showArea && firstCoord && lastCoord
      ? `${firstCoord.x.toFixed(1)},${baselineY} ${linePoints} ${lastCoord.x.toFixed(1)},${baselineY}`
      : "";

  const latestMs = Math.round(points[points.length - 1]?.valueMs ?? 0);
  const computedLabel =
    ariaLabel ??
    `Response time sparkline: ${points.length} samples, latest ${latestMs} ms, range ${Math.round(minVal)} to ${Math.round(maxVal)} ms`;

  return (
    <svg
      role="img"
      aria-label={computedLabel}
      viewBox={`0 0 ${width} ${height}`}
      preserveAspectRatio="none"
      className={cn("block overflow-visible", className)}
      width={width}
      height={height}
    >
      {showArea && areaPoints && (
        <polygon points={areaPoints} fill="var(--color-accent)" fillOpacity="0.12" />
      )}
      {coords.length > 1 ? (
        <polyline
          fill="none"
          stroke="var(--color-accent)"
          strokeWidth="1.5"
          strokeLinejoin="miter"
          strokeLinecap="square"
          points={linePoints}
        />
      ) : null}
      {coords.map((c, idx) =>
        !c.passed || coords.length === 1 ? (
          <rect
            key={`${points[idx]?.timestamp ?? idx}-${idx}`}
            x={c.x - 1.5}
            y={c.y - 1.5}
            width="3"
            height="3"
            fill={c.passed ? "var(--color-accent)" : "var(--color-status-err)"}
          />
        ) : null,
      )}
    </svg>
  );
}
