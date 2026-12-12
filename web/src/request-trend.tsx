import { useState } from "react";
import type { LogOverview } from "./contracts";
import { logDate } from "./log-presentation";

const series = [
  { key: "total", label: "总请求", value: (requests: number, _success: number) => requests },
  { key: "success", label: "成功", value: (_requests: number, success: number) => success },
  { key: "failed", label: "未成功", value: (requests: number, success: number) => requests - success },
];

/** Each point represents one API time bucket, including buckets with no requests. */
export function RequestTrend({ data }: { data: LogOverview }) {
  const [hovered, setHovered] = useState<number | null>(null);
  const [focused, setFocused] = useState<number | null>(null);
  const max = Math.max(0, ...data.minutes.map((m) => m.requests));
  const unit = 10 ** Math.floor(Math.log10(Math.max(1, max / 4)));
  const step = Math.ceil([1, 2, 2.5, 5, 10].map((n) => n * unit).find((n) => n >= max / 4) || unit);
  const ceiling = step * 4;
  const x = (i: number) => ((i + 0.5) / data.minutes.length) * 1000;
  const y = (n: number) => 180 - (n / ceiling) * 180;
  const index = hovered ?? focused;
  const active = index === null ? undefined : data.minutes[index];
  const interval = data.window_seconds * 1000;
  const period = (minute: string) => `${logDate(minute)} — ${logDate(new Date(new Date(minute).getTime() + interval).toISOString())}`;
  const labelEvery = Math.max(1, Math.ceil(data.minutes.length / 6));
  return (
    <>
      <div className="request-trend-chart" role="group" aria-label="请求趋势折线图，悬停或聚焦时段查看数量">
        <div className="request-trend-plot" onPointerLeave={() => setHovered(null)}>
          <span className="trend-unit">次</span>
          {[0, 1, 2, 3, 4].map((n) => (
            <span className="trend-y-tick" key={n} style={{ top: `${n * 25}%` }}>{new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 }).format(ceiling - n * step)}</span>
          ))}
          <svg viewBox="0 0 1000 180" preserveAspectRatio="none" aria-hidden="true">
            {[0, 1, 2, 3, 4].map((n) => <line className="trend-grid" key={n} x1="0" x2="1000" y1={n * 45} y2={n * 45} />)}
            {series.map((s) => (
              <polyline className={`trend-line trend-${s.key}`} key={s.key}
                points={data.minutes.map((m, i) => `${x(i)},${y(s.value(m.requests, m.success))}`).join(" ")} />
            ))}
            {active && index !== null && <>
              <line className="trend-crosshair" x1={x(index)} x2={x(index)} y1="0" y2="180" />
              {series.map((s) => <ellipse className={`trend-point trend-${s.key}`} key={s.key}
                cx={x(index)} cy={y(s.value(active.requests, active.success))} rx="5" ry="3" />)}
            </>}
          </svg>
          {data.minutes.map((m, i) => (
            <button key={m.minute} type="button" className="trend-bucket"
              style={{ left: `${(i / data.minutes.length) * 100}%`, width: `${100 / data.minutes.length}%` }}
              aria-label={`${period(m.minute)}，总请求 ${m.requests} 次，成功 ${m.success} 次，未成功 ${m.requests - m.success} 次`}
              onPointerEnter={() => setHovered(i)} onFocus={() => setFocused(i)} onBlur={() => setFocused(null)}
              onKeyDown={(e) => { if (e.key === "Escape") { setHovered(null); e.currentTarget.blur(); } }}>
              {i % labelEvery === 0 && <span className={`trend-x-tick${(i / labelEvery) % 2 ? " trend-x-tick-secondary" : ""}`}>{new Date(m.minute).toLocaleString("zh-CN", data.window_seconds === 3600
                ? { hour: "2-digit", minute: "2-digit", hour12: false }
                : { month: "numeric", day: "numeric", hour: "2-digit", hour12: false })}</span>}
            </button>
          ))}
          {active && index !== null && <div className="trend-tooltip" role="tooltip"
            style={{ left: `clamp(0px, calc(${x(index) / 10}% - 110px), calc(100% - 220px))` }}>
            <strong>{logDate(active.minute)}</strong>
            <small>至 {logDate(new Date(new Date(active.minute).getTime() + interval).toISOString())}</small>
            {series.map((s) => <div key={s.key}><span><i className={`trend-swatch trend-${s.key}`} />{s.label}</span><b>{s.value(active.requests, active.success)} 次</b></div>)}
          </div>}
        </div>
      </div>
      <div className="chart-legend trend-legend">
        {series.map((s) => <span key={s.key} title={s.key === "failed" ? "未成功包含失败、拒绝、取消和超时" : undefined}><i className={`trend-swatch trend-${s.key}`} />{s.label}</span>)}
        <small>峰值 {max} 次 / 时段</small>
      </div>
    </>
  );
}
