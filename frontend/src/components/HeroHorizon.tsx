import { ChevronsDown } from 'lucide-react';
import { motion, useReducedMotion } from 'motion/react';

function formatMetric(value?: number): string | null {
  if (typeof value !== 'number' || !Number.isFinite(value)) return null;
  return Math.max(0, Math.round(value)).toLocaleString('zh-CN');
}

export default function HeroHorizon({
  label,
  visits,
  queries,
}: {
  label: string;
  visits?: number;
  queries?: number;
}) {
  const reduceMotion = useReducedMotion();
  const visitsText = formatMetric(visits);
  const queriesText = formatMetric(queries);
  const showStats = visitsText !== null && queriesText !== null;

  return (
    <div className="hero-horizon">
      <svg
        className="hero-horizon-svg"
        viewBox="0 0 1440 84"
        preserveAspectRatio="none"
        aria-hidden="true"
      >
        <defs>
          <linearGradient id="horizonFadePrimary" x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" stopColor="currentColor" stopOpacity="0" />
            <stop offset="18%" stopColor="currentColor" stopOpacity="0.16" />
            <stop offset="50%" stopColor="currentColor" stopOpacity="0.34" />
            <stop offset="82%" stopColor="currentColor" stopOpacity="0.16" />
            <stop offset="100%" stopColor="currentColor" stopOpacity="0" />
          </linearGradient>
          <linearGradient id="horizonFadeSoft" x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" stopColor="currentColor" stopOpacity="0" />
            <stop offset="25%" stopColor="currentColor" stopOpacity="0.09" />
            <stop offset="50%" stopColor="currentColor" stopOpacity="0.18" />
            <stop offset="75%" stopColor="currentColor" stopOpacity="0.09" />
            <stop offset="100%" stopColor="currentColor" stopOpacity="0" />
          </linearGradient>
          <linearGradient id="horizonGlow" x1="0%" y1="0%" x2="0%" y2="100%">
            <stop offset="0%" stopColor="currentColor" stopOpacity="0.055" />
            <stop offset="100%" stopColor="currentColor" stopOpacity="0" />
          </linearGradient>
        </defs>
        <path
          className="horizon-wave-fill"
          d="M0,44 C360,12 1080,12 1440,44 L1440,84 L0,84 Z"
          fill="url(#horizonGlow)"
        />
        <path
          className="horizon-wave-line horizon-wave-1"
          d="M0,48 C360,14 1080,14 1440,48"
          fill="none"
          stroke="url(#horizonFadePrimary)"
          strokeWidth="1"
          vectorEffect="non-scaling-stroke"
        />
        <path
          className="horizon-wave-line horizon-wave-2"
          d="M0,58 C390,26 1050,26 1440,58"
          fill="none"
          stroke="url(#horizonFadeSoft)"
          strokeWidth="1"
          vectorEffect="non-scaling-stroke"
        />
      </svg>
      <div className="discover-pull-row">
        <motion.a
          href="#discover"
          className="discover-pull-bar"
          initial={reduceMotion ? false : { opacity: 0, y: 5 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.44, delay: 0.18, ease: [0.22, 1, 0.36, 1] }}
          onClick={(event) => {
            event.preventDefault();
            document.getElementById('discover')?.scrollIntoView({ behavior: reduceMotion ? 'instant' : 'smooth' });
          }}
        >
          {label}
          <ChevronsDown size={14} className="discover-pull-chevron" aria-hidden="true" />
        </motion.a>
        {showStats && (
          <motion.div
            className="discover-stats tabular"
            initial={reduceMotion ? false : { opacity: 0 }}
            animate={{ opacity: 1 }}
            transition={{ duration: 0.4, delay: 0.24 }}
          >
            <span>访问数 <strong>{visitsText}</strong></span>
            <span className="discover-stats-sep" aria-hidden="true">·</span>
            <span>查询数 <strong>{queriesText}</strong></span>
          </motion.div>
        )}
      </div>
    </div>
  );
}
