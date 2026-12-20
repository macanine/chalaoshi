/** Shared skeletons: the Suspense fallback and the page's own loading state must look identical. */

export function TeacherDetailSkeleton() {
  return (
    <div className="container" aria-busy="true" aria-label="正在加载">
      <div className="teacher-actions">
        <div className="skeleton" style={{ width: 68, height: 34, borderRadius: 9999 }} />
        <div className="skeleton" style={{ width: 88, height: 34, borderRadius: 9999 }} />
      </div>
      <div className="detail-grid">
        <div className="panel" style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div className="skeleton" style={{ width: 112, height: 28 }} />
          <div className="skeleton" style={{ width: 168, height: 14 }} />
          <div className="skeleton" style={{ width: '100%', height: 68 }} />
          <div className="skeleton" style={{ width: '100%', height: 96 }} />
        </div>
        <div className="panel" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div className="skeleton" style={{ width: 120, height: 20 }} />
          <div className="skeleton" style={{ width: '100%', height: 52 }} />
          <CommentListSkeleton />
        </div>
      </div>
    </div>
  );
}

export function CommentListSkeleton({ rows = 3 }: { rows?: number }) {
  return (
    <div>
      {Array.from({ length: rows }, (_, i) => (
        <div className="comment-card" key={i}>
          <div className="skeleton" style={{ width: '92%', height: 15, marginBottom: 8 }} />
          <div className="skeleton" style={{ width: '65%', height: 15 }} />
        </div>
      ))}
    </div>
  );
}

export function CardGridSkeleton({ count = 6 }: { count?: number }) {
  return (
    <div className="card-grid" aria-busy="true">
      {Array.from({ length: count }, (_, i) => (
        <div className="teacher-card" key={i}>
          <div className="skeleton" style={{ width: 92, height: 20 }} />
          <div className="skeleton" style={{ width: 140, height: 14 }} />
          <div className="skeleton" style={{ width: '100%', height: 24, marginTop: 8 }} />
        </div>
      ))}
    </div>
  );
}

export function CourseGridSkeleton({ count = 12 }: { count?: number }) {
  return (
    <div className="course-grid" aria-busy="true">
      {Array.from({ length: count }, (_, i) => (
        <div className="skeleton" key={i} style={{ height: 64, borderRadius: 14 }} />
      ))}
    </div>
  );
}

export function DocsSkeleton() {
  return (
    <div className="container container-narrow docs-page" aria-busy="true">
      <div className="docs-header">
        <div className="skeleton" style={{ width: 220, height: 28 }} />
      </div>
      <div className="panel" style={{ display: 'flex', flexDirection: 'column', gap: 12, marginBottom: 16 }}>
        <div className="skeleton" style={{ width: 180, height: 16 }} />
        <div className="skeleton" style={{ width: '72%', height: 22 }} />
        <div className="skeleton" style={{ width: '100%', height: 76 }} />
      </div>
    </div>
  );
}

export function GenericPageSkeleton() {
  return (
    <div className="container" style={{ paddingTop: 24 }} aria-busy="true">
      <div className="panel" style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        <div className="skeleton" style={{ width: 140, height: 22 }} />
        <div className="skeleton" style={{ width: '65%', height: 14 }} />
        <div className="skeleton" style={{ width: '100%', height: 64, marginTop: 4 }} />
      </div>
    </div>
  );
}
