import { memo } from 'react';
import { scoreColor } from '../lib/colorScale';
import { useTheme } from '../lib/theme';

function ScoreBadge({
  score,
  size = 'md',
}: {
  score: string;
  size?: 'sm' | 'md' | 'lg';
}) {
  const { dark } = useTheme();
  const bg = scoreColor(score, dark);
  const dims =
    size === 'sm'
      ? { minWidth: 42, height: 26, fontSize: 13, borderRadius: 7 }
      : size === 'lg'
        ? { minWidth: 56, height: 34, fontSize: 16, borderRadius: 10 }
        : {};

  return (
    <span
      className="score-pill"
      style={{
        ...dims,
        ...(bg ? { background: bg } : {}),
      }}
      title={score === 'N/A' ? '暂无足够评分' : `综合评分 ${score}`}
    >
      {score}
    </span>
  );
}

export default memo(ScoreBadge);
