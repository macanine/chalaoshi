import TeacherSearch from '@/components/TeacherSearch';
import ZjuLogo from '@/components/ZjuLogo';
import { firstParam } from '@/lib/params';

export default async function Home({
  searchParams,
}: {
  searchParams: Promise<{ q?: string | string[] }>;
}) {
  const q = firstParam((await searchParams).q);

  return (
    <>
      <section className="hero">
        <div className="hero-title">
          <ZjuLogo className="hero-zju-logo" />
          <h1 className="hero-brand">查老师</h1>
        </div>
      </section>
      <TeacherSearch initialQ={q} />
    </>
  );
}
