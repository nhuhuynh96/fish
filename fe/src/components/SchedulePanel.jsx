import React, { useState, useEffect } from 'react';
import { api } from '../services/api';

// -1 không đo, 0 đo liên tục, > 0 số giây giữa hai lần đo.
function describeInterval(value) {
  const v = Number(value);
  if (Number.isNaN(v) || value === '') return '';
  if (v < 0) return 'Không đo';
  if (v === 0) return 'Đo liên tục';
  if (v < 60) return `Mỗi ${v} giây`;
  return `≈ ${Math.round((v / 60) * 10) / 10} phút`;
}

const asInterval = (value) => {
  const v = Math.trunc(Number(value));
  if (Number.isNaN(v)) return -1;
  return v < 0 ? -1 : v;
};

const clampSeconds = (value, fallback, max) => {
  const v = Math.trunc(Number(value));
  if (Number.isNaN(v) || v <= 0) return fallback;
  return Math.min(max, v);
};

export default function SchedulePanel({ deviceId, onSetSchedule, onToggleAuto }) {
  const [autoEnabled, setAutoEnabled] = useState(false);
  const [phInterval, setPhInterval] = useState(1800);
  const [doInterval, setDoInterval] = useState(1800);
  const [tdsInterval, setTdsInterval] = useState(3600);
  const [drainS, setDrainS] = useState(120);
  const [fillMaxS, setFillMaxS] = useState(120);
  const [settleS, setSettleS] = useState(45);
  const [saving, setSaving] = useState(false);
  const [saveSuccess, setSaveSuccess] = useState(false);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let active = true;
    async function load() {
      if (!deviceId) return;
      setLoading(true);
      try {
        const sched = await api.getSchedule(deviceId);
        if (!active || !sched) return;
        setAutoEnabled(!!sched.auto_enabled);
        if (typeof sched.ph_interval === 'number') setPhInterval(sched.ph_interval);
        if (typeof sched.do_interval === 'number') setDoInterval(sched.do_interval);
        if (typeof sched.tds_interval === 'number') setTdsInterval(sched.tds_interval);
        if (sched.drain_s > 0) setDrainS(sched.drain_s);
        if (sched.fill_max_s > 0) setFillMaxS(sched.fill_max_s);
        if (typeof sched.settle_s === 'number') setSettleS(sched.settle_s);
      } catch (e) {
        console.error('Load schedule error:', e);
      } finally {
        if (active) setLoading(false);
      }
    }
    load();
    return () => { active = false; };
  }, [deviceId]);

  const applyPreset = (ph, doSec, tds) => {
    setPhInterval(ph);
    setDoInterval(doSec);
    setTdsInterval(tds);
  };

  const handleSave = async (e) => {
    e.preventDefault();
    if (!deviceId) return;
    setSaving(true);
    try {
      await onSetSchedule({
        autoEnabled,
        // Nhiệt độ đo kèm pH trên cảm biến RS485, không có lịch riêng.
        tempInterval: -1,
        phInterval: asInterval(phInterval),
        turbInterval: -1,
        doInterval: asInterval(doInterval),
        tdsInterval: asInterval(tdsInterval),
        drainS: clampSeconds(drainS, 120, 300),
        fillMaxS: clampSeconds(fillMaxS, 120, 300),
        settleS: Math.max(0, Math.min(600, Math.trunc(Number(settleS)) || 0)),
      });
      setSaveSuccess(true);
      setTimeout(() => setSaveSuccess(false), 3000);
    } catch (err) {
      console.error(err);
    } finally {
      setSaving(false);
    }
  };

  const handleToggle = async () => {
    const next = !autoEnabled;
    const prev = autoEnabled;
    setAutoEnabled(next);
    if (!deviceId) return;
    try {
      await onToggleAuto(next);
    } catch (err) {
      console.error(err);
      setAutoEnabled(prev);
    }
  };

  return (
    <div className="glass-card">
      <div className="section-title" style={{ justifyContent: 'space-between', alignItems: 'center' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
          <svg width="18" height="18" fill="var(--primary)" viewBox="0 0 24 24">
            <path d="M11.99 2C6.47 2 2 6.48 2 12s4.47 10 9.99 10C17.52 22 22 17.52 22 12S17.52 2 11.99 2zM12 20c-4.42 0-8-3.58-8-8s3.58-8 8-8 8 3.58 8 8-3.58 8-8 8zm.5-13H11v6l5.25 3.15.75-1.23-4.5-2.67z" />
          </svg>
          Lịch Đo Tự Động Định Kỳ & Hàng Đợi
        </div>

        <button
          type="button"
          onClick={handleToggle}
          disabled={loading}
          style={{
            background: autoEnabled ? 'rgba(16, 185, 129, 0.2)' : 'rgba(239, 68, 68, 0.2)',
            border: `1px solid ${autoEnabled ? '#10b981' : '#ef4444'}`,
            color: autoEnabled ? '#10b981' : '#ef4444',
            padding: '4px 12px',
            borderRadius: '20px',
            cursor: loading ? 'wait' : 'pointer',
            fontSize: '12px',
            fontWeight: 700,
            display: 'flex',
            alignItems: 'center',
            gap: '6px',
            transition: 'all 0.2s ease',
            opacity: loading ? 0.6 : 1,
          }}
        >
          <span
            style={{
              width: '8px',
              height: '8px',
              borderRadius: '50%',
              background: autoEnabled ? '#10b981' : '#ef4444',
              boxShadow: autoEnabled ? '0 0 8px #10b981' : 'none',
            }}
          />
          {loading ? 'AUTO: ...' : autoEnabled ? 'AUTO: ĐANG BẬT' : 'AUTO: ĐANG TẮT'}
        </button>
      </div>

      <p style={{ fontSize: '12px', color: 'var(--text-muted)', marginBottom: '14px' }}>
        Auto: xả nước cũ theo thời gian, kiểm tra phao đã tắt, bơm tới khi phao đầy, chờ nước ổn định, đo pH, DO rồi TDS.
        Đo xong không xả để đầu dò pH luôn ngập nước.
      </p>
      <p style={{ fontSize: '12px', color: 'var(--text-muted)', marginBottom: '14px' }}>
        Khoảng đo lưu trong database: <b>-1</b> không đo, <b>0</b> đo liên tục (xong lượt này chạy lượt kế),
        số dương là số giây giữa hai lần đo.
      </p>

      <div style={{ marginBottom: '16px' }}>
        <div style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '6px' }}>Cấu hình mẫu:</div>
        <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
          <button
            type="button"
            className="btn btn-secondary"
            style={{ padding: '6px 12px', fontSize: '12px' }}
            onClick={() => applyPreset(1800, 1800, 3600)}
          >
            Tiêu chuẩn (pH/DO 30p - TDS 60p)
          </button>
          <button
            type="button"
            className="btn btn-secondary"
            style={{ padding: '6px 12px', fontSize: '12px' }}
            onClick={() => applyPreset(0, 0, -1)}
          >
            Chỉ pH + DO liên tục
          </button>
          <button
            type="button"
            className="btn btn-secondary"
            style={{ padding: '6px 12px', fontSize: '12px' }}
            onClick={() => applyPreset(3600, 3600, 7200)}
          >
            Tiết kiệm (pH/DO 1h - TDS 2h)
          </button>
        </div>
      </div>

      <form onSubmit={handleSave}>
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(auto-fit, minmax(130px, 1fr))',
            gap: '12px',
            marginBottom: '16px',
          }}
        >
          <div className="form-group" style={{ margin: 0 }}>
            <label style={{ fontSize: '12px', color: 'var(--text-muted)', display: 'block', marginBottom: '4px' }}>
              🧪 pH + nhiệt độ (giây)
            </label>
            <input
              type="number"
              min="-1"
              step="1"
              value={phInterval}
              onChange={(e) => setPhInterval(e.target.value)}
              className="form-input"
              style={{
                width: '100%',
                padding: '8px 10px',
                borderRadius: '8px',
                background: 'rgba(15, 23, 42, 0.6)',
                border: '1px solid rgba(255, 255, 255, 0.1)',
                color: '#fff',
                fontSize: '13px',
              }}
            />
            <span style={{ fontSize: '10px', color: 'var(--text-dim)' }}>{describeInterval(phInterval)}</span>
          </div>

          <div className="form-group" style={{ margin: 0 }}>
            <label style={{ fontSize: '12px', color: 'var(--text-muted)', display: 'block', marginBottom: '4px' }}>
              DO oxy (giây)
            </label>
            <input
              type="number"
              min="-1"
              step="1"
              value={doInterval}
              onChange={(e) => setDoInterval(e.target.value)}
              className="form-input"
              style={{
                width: '100%',
                padding: '8px 10px',
                borderRadius: '8px',
                background: 'rgba(15, 23, 42, 0.6)',
                border: '1px solid rgba(255, 255, 255, 0.1)',
                color: '#fff',
                fontSize: '13px',
              }}
            />
            <span style={{ fontSize: '10px', color: 'var(--text-dim)' }}>{describeInterval(doInterval)}</span>
          </div>

          <div className="form-group" style={{ margin: 0 }}>
            <label style={{ fontSize: '12px', color: 'var(--text-muted)', display: 'block', marginBottom: '4px' }}>
              TDS (giây)
            </label>
            <input
              type="number"
              min="-1"
              step="1"
              value={tdsInterval}
              onChange={(e) => setTdsInterval(e.target.value)}
              className="form-input"
              style={{
                width: '100%',
                padding: '8px 10px',
                borderRadius: '8px',
                background: 'rgba(15, 23, 42, 0.6)',
                border: '1px solid rgba(255, 255, 255, 0.1)',
                color: '#fff',
                fontSize: '13px',
              }}
            />
            <span style={{ fontSize: '10px', color: 'var(--text-dim)' }}>{describeInterval(tdsInterval)}</span>
          </div>
        </div>

        <div style={{ fontSize: '11px', color: 'var(--text-muted)', marginBottom: '6px' }}>
          Thời gian một lượt đo (giây):
        </div>
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(auto-fit, minmax(130px, 1fr))',
            gap: '12px',
            marginBottom: '16px',
          }}
        >
          {[
            { label: '💨 Xả (1–300)', value: drainS, set: setDrainS, min: 1, max: 300,
              hint: 'Bơm xả chạy đủ thời gian này' },
            { label: '🚰 Bơm tối đa (1–300)', value: fillMaxS, set: setFillMaxS, min: 1, max: 300,
              hint: 'Dừng sớm khi phao đầy' },
            { label: '⏳ Chờ ổn định (0–600)', value: settleS, set: setSettleS, min: 0, max: 600,
              hint: 'Sau khi bơm đầy, trước khi đo' },
          ].map((f) => (
            <div key={f.label} className="form-group" style={{ margin: 0 }}>
              <label style={{ fontSize: '12px', color: 'var(--text-muted)', display: 'block', marginBottom: '4px' }}>
                {f.label}
              </label>
              <input
                type="number"
                min={f.min}
                max={f.max}
                step="1"
                value={f.value}
                onChange={(e) => f.set(e.target.value)}
                className="form-input"
                style={{
                  width: '100%',
                  padding: '8px 10px',
                  borderRadius: '8px',
                  background: 'rgba(15, 23, 42, 0.6)',
                  border: '1px solid rgba(255, 255, 255, 0.1)',
                  color: '#fff',
                  fontSize: '13px',
                }}
              />
              <span style={{ fontSize: '10px', color: 'var(--text-dim)' }}>{f.hint}</span>
            </div>
          ))}
        </div>

        <div style={{ display: 'flex', gap: '10px', alignItems: 'center' }}>
          <button
            type="submit"
            className="btn btn-primary"
            style={{ flex: 1, justifyContent: 'center' }}
            disabled={saving}
          >
            {saving ? '⏳ Đang lưu cấu hình...' : '💾 Cập Nhật Lịch Đo'}
          </button>
          {saveSuccess && (
            <span style={{ color: '#10b981', fontSize: '12px', fontWeight: 600 }}>
              ✓ Đã lưu thành công!
            </span>
          )}
        </div>
      </form>
    </div>
  );
}
