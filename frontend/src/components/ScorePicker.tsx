import { useRef, useState } from 'react';
import { scaleColor } from '../lib/colorScale';
import { useTheme } from '../lib/theme';

export function scoreLabel(val: number): string {
  if (val <= 2) return '避雷';
  if (val <= 4) return '偏低';
  if (val <= 6) return '一般';
  if (val <= 8) return '推荐';
  if (val === 9) return '很棒';
  return '极佳';
}

interface Props {
  value: number | null;
  onChange: (score: number | null) => void;
  disabled?: boolean;
  allowClear?: boolean;
  size?: 'md' | 'sm';
  onHoverChange?: (val: number | null) => void;
}

export default function ScorePicker({
  value,
  onChange,
  disabled = false,
  allowClear = false,
  size = 'md',
  onHoverChange,
}: Props) {
  const { dark } = useTheme();
  const [hoverVal, setHoverVal] = useState<number | null>(null);
  const draggingRef = useRef(false);
  const touchHandled = useRef(false);
  const trackRef = useRef<HTMLDivElement>(null);

  const activeVal = hoverVal ?? value ?? 0;
  const fillColor = activeVal > 0 ? scaleColor((activeVal - 1) / 9, dark) : undefined;

  function setHover(v: number | null) {
    setHoverVal(v);
    onHoverChange?.(v);
  }

  function scoreFromClientX(clientX: number): number {
    const rect = trackRef.current?.getBoundingClientRect();
    if (!rect || !rect.width) return 1;
    const ratio = Math.min(0.9999, Math.max(0, (clientX - rect.left) / rect.width));
    return Math.min(10, Math.max(1, Math.floor(ratio * 10) + 1));
  }

  function handleSelect(val: number) {
    if (disabled) return;
    if (allowClear && value === val) {
      onChange(null);
    } else {
      onChange(val);
    }
  }

  return (
    <div
      ref={trackRef}
      className={`score-track score-track-${size} ${disabled ? 'is-disabled' : ''}`}
      role="radiogroup"
      aria-label="1 到 10 分评分"
      onMouseLeave={() => {
        draggingRef.current = false;
        setHover(null);
      }}
      onPointerMove={(e) => {
        if (!draggingRef.current || disabled) return;
        setHover(scoreFromClientX(e.clientX));
      }}
      onPointerUp={(e) => {
        if (!draggingRef.current || disabled) return;
        draggingRef.current = false;
        const picked = scoreFromClientX(e.clientX);
        touchHandled.current = true;
        setHover(null);
        handleSelect(picked);
      }}
      onPointerCancel={() => {
        draggingRef.current = false;
        setHover(null);
      }}
    >
      {/* Continuous fluid fill bar */}
      <div
        className="score-track-fill"
        style={{
          width: `${activeVal * 10}%`,
          background: fillColor,
          opacity: activeVal > 0 ? (hoverVal !== null && hoverVal !== value ? 0.86 : 1) : 0,
        }}
        aria-hidden="true"
      />

      {/* 10 precision evenly-spaced interactive cells */}
      <div className="score-track-cells">
        {[1, 2, 3, 4, 5, 6, 7, 8, 9, 10].map((val) => {
          const isLit = val <= activeVal;
          const isHead = val === activeVal;
          return (
            <button
              key={val}
              type="button"
              role="radio"
              aria-checked={value === val}
              aria-label={`打 ${val} 分`}
              disabled={disabled}
              className={`score-track-cell ${isLit ? 'is-lit' : ''} ${isHead ? 'is-head' : ''}`}
              onPointerEnter={(event) => event.pointerType === 'mouse' && !disabled && setHover(val)}
              onFocus={(event) => event.currentTarget.matches(':focus-visible') && !disabled && setHover(val)}
              onBlur={() => setHover(null)}
              onPointerDown={(e) => {
                if (disabled) return;
                touchHandled.current = false;
                if (e.pointerType === 'touch') {
                  draggingRef.current = true;
                  setHover(val);
                }
              }}
              onClick={(e) => {
                if (e.detail === 0 || !touchHandled.current) {
                  handleSelect(val);
                }
                touchHandled.current = false;
              }}
            >
              {val}
            </button>
          );
        })}
      </div>
    </div>
  );
}
