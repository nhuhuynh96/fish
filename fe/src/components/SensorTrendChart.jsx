import React, { useMemo } from 'react';
import {
  ResponsiveContainer,
  LineChart,
  Line,
  XAxis,
  YAxis,
  CartesianGrid,
  Tooltip,
} from 'recharts';
import { waterTemp } from '../utils/temperature';

const SERIES = [
  { key: 'ph', name: 'pH', color: '#34d399', unit: '', domain: [0, 14], digits: 2 },
  { key: 'do_mg_l', name: 'DO', color: '#38bdf8', unit: 'mg/L', domain: ['auto', 'auto'], digits: 2 },
  { key: 'tds', name: 'TDS', color: '#818cf8', unit: 'ppm', domain: ['auto', 'auto'], digits: 0 },
  { key: 'temperature', name: 'Nhiệt độ', color: '#f87171', unit: '°C', digits: 1, fixedRange: [25, 30], step: 0.5 },
];

// Trục cố định theo bước (ví dụ 25, 25.5, … 30); nới ra nếu dữ liệu vượt khoảng.
function steppedAxis(data, series) {
  const values = data.map((d) => d[series.key]).filter((v) => v != null);
  const [lo, hi] = series.fixedRange;
  const s = series.step;
  const min = Math.min(lo, Math.floor(Math.min(...values) / s) * s);
  const max = Math.max(hi, Math.ceil(Math.max(...values) / s) * s);
  const ticks = [];
  for (let v = min; v <= max + 1e-9; v += s) ticks.push(Number(v.toFixed(2)));
  return { domain: [min, max], ticks };
}

function formatTick(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString('vi-VN', { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

function buildChartRows(history) {
  if (!history?.length) return [];

  const chronological = [...history].reverse();
  const last = { ph: null, do_mg_l: null, tds: null, temperature: null };
  const rows = [];

  for (const m of chronological) {
    const t = m.created_at || null;
    if (m.ph != null) last.ph = m.ph;
    if (m.do_mg_l != null) last.do_mg_l = m.do_mg_l;
    if (m.tds != null) last.tds = m.tds;
    const temp = waterTemp(m);
    if (temp != null) last.temperature = temp;

    const hasAny = m.ph != null || m.do_mg_l != null || m.tds != null || temp != null;
    if (!hasAny) continue;

    rows.push({
      t,
      label: formatTick(t),
      ph: last.ph,
      do_mg_l: last.do_mg_l,
      tds: last.tds,
      temperature: last.temperature,
    });
  }

  return rows;
}

function ChartTooltip({ active, payload, label }) {
  if (!active || !payload?.length) return null;
  return (
    <div className="chart-tooltip">
      <div className="chart-tooltip-time">{label}</div>
      {payload.map((p) => {
        const meta = SERIES.find((s) => s.key === p.dataKey);
        if (p.value == null) return null;
        const digits = meta?.digits ?? 1;
        const unit = meta?.unit ? ` ${meta.unit}` : '';
        return (
          <div key={p.dataKey} style={{ color: p.color }}>
            {meta?.name || p.name}: {Number(p.value).toFixed(digits)}{unit}
          </div>
        );
      })}
    </div>
  );
}

function MiniChart({ data, series }) {
  const hasData = data.some((d) => d[series.key] != null);
  const axis = hasData && series.step ? steppedAxis(data, series) : { domain: series.domain };
  return (
    <div className="trend-chart-panel">
      <div className="trend-chart-label" style={{ color: series.color }}>
        {series.name}
        {series.unit ? ` (${series.unit})` : ''}
      </div>
      {!hasData ? (
        <div className="trend-chart-empty">Chưa có dữ liệu {series.name}</div>
      ) : (
        <ResponsiveContainer width="100%" height={220}>
          <LineChart data={data} margin={{ top: 8, right: 12, left: 0, bottom: 0 }}>
            <CartesianGrid stroke="rgba(255,255,255,0.06)" strokeDasharray="3 3" />
            <XAxis
              dataKey="label"
              tick={{ fill: '#64748b', fontSize: 10 }}
              minTickGap={28}
              axisLine={{ stroke: 'rgba(255,255,255,0.1)' }}
              tickLine={false}
            />
            <YAxis
              domain={axis.domain}
              ticks={axis.ticks}
              interval={0}
              tick={{ fill: '#64748b', fontSize: 10 }}
              width={42}
              axisLine={false}
              tickLine={false}
            />
            <Tooltip content={<ChartTooltip />} />
            <Line
              type="monotone"
              dataKey={series.key}
              name={series.name}
              stroke={series.color}
              strokeWidth={2}
              dot={false}
              activeDot={{ r: 4 }}
              connectNulls
              isAnimationActive={false}
            />
          </LineChart>
        </ResponsiveContainer>
      )}
    </div>
  );
}

export default function SensorTrendChart({ history }) {
  const rows = useMemo(() => buildChartRows(history), [history]);

  return (
    <div className="glass-card trend-chart-card">
      <div className="section-title">
        <svg width="18" height="18" fill="var(--primary)" viewBox="0 0 24 24">
          <path d="M3.5 18.49l6-6.01 4 4L22 6.92l-1.41-1.41-7.09 7.97-4-4L2 16.99z" />
        </svg>
        Biến Thiên Chỉ Số
        <span className="trend-chart-meta">
          {rows.length > 0 ? `${rows.length} điểm (pH · DO · TDS · nhiệt độ)` : 'Chưa có dữ liệu'}
        </span>
      </div>

      {rows.length === 0 ? (
        <p style={{ color: 'var(--text-dim)', fontSize: '0.9rem', padding: '24px 0', textAlign: 'center' }}>
          Chưa có lịch sử đo. Bấm Measure hoặc bật lịch tự động để thấy biểu đồ.
        </p>
      ) : (
        <div className="trend-chart-grid">
          {SERIES.map((s) => (
            <MiniChart key={s.key} data={rows} series={s} />
          ))}
        </div>
      )}
    </div>
  );
}
