import { useEffect, useRef, useState } from 'react';
import { AnimatePresence, motion } from 'motion/react';
import { Check, Copy, ExternalLink, Play, Sparkles } from 'lucide-react';
import { usePageMeta } from '../lib/pageMeta';

interface EndpointItem {
  path: string;
  params?: string[];
  example: string;
  desc: string;
}

const READ_ENDPOINTS: EndpointItem[] = [
  {
    path: '/api/search',
    params: ['q'],
    example: '/api/search?q=陈建海',
    desc: '教师检索，支持中文姓名、多音字全拼/简拼、同音字、学院简称与课程名组合查询',
  },
  {
    path: '/api/teacher/:tid',
    example: '/api/teacher/1902',
    desc: '老师详情：综合评分、点名率、所授课程绩点与评论数',
  },
  {
    path: '/api/comments/:tid',
    params: ['sort=time|rate', 'limit', 'offset'],
    example: '/api/comments/1902?sort=time&limit=3&offset=0',
    desc: '评论显式分页列表，支持按最新或高赞排序',
  },
  {
    path: '/api/gpa',
    params: ['course'],
    example: '/api/gpa?course=Python程序设计',
    desc: '课程全体任课老师平均绩点 ± 标准差与样本人数',
  },
  {
    path: '/api/recent',
    example: '/api/recent',
    desc: '全站最近访问的老师与热门课程',
  },
  {
    path: '/api/health',
    example: '/api/health',
    desc: '服务健康与存活状态',
  },
  {
    path: '/api/v2/suggest',
    params: ['q', 'limit'],
    example: '/api/v2/suggest?q=cjh',
    desc: '毫秒级融合联想接口，同时返回老师、课程（支持微甲/毛概/ADS等简称）与学院',
  },
  {
    path: '/api/v2/teachers',
    params: ['q', 'college', 'sort', 'minScore', 'limit', 'offset'],
    example: '/api/v2/teachers?q=张丰+计院&limit=10',
    desc: '教师分页检索，返回 total、hasMore 与关联课程',
  },
  {
    path: '/api/v2/discover',
    example: '/api/v2/discover',
    desc: '首页发现流（高分口碑、热议老师、热门课程、学院目录）',
  },
  {
    path: '/api/v2/courses/:name',
    example: '/api/v2/courses/Python程序设计',
    desc: '关联老师 tid 与评分的课程绩点排行',
  },
  {
    path: '/api/v2/announcements',
    example: '/api/v2/announcements',
    desc: '全站最新通知列表',
  },
];

async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    document.execCommand('copy');
    document.body.removeChild(ta);
    return true;
  } catch {
    return false;
  }
}

export default function DocsPage() {
  usePageMeta('浙江大学教评与绩点查询 API 文档 · 查老师 Pro', '查老师 Pro 开放 API 文档，包含教师检索、评价、课程绩点等查询示例和选课规划 Agent Skill。');
  const [skillCopied, setSkillCopied] = useState(false);
  const [exampleCopied, setExampleCopied] = useState(false);
  const [copiedPath, setCopiedPath] = useState<string | null>(null);
  const [activeExample, setActiveExample] = useState<string | null>(null);
  const [previewJson, setPreviewJson] = useState<string>('');
  const [loadingEx, setLoadingEx] = useState(false);
  const tryAbortRef = useRef<AbortController | null>(null);

  useEffect(() => () => tryAbortRef.current?.abort(), []);

  const origin = typeof window !== 'undefined' ? window.location.origin : '';
  const skillUrl = `${origin}/skills/course-schedule-planner/SKILL.md`;
  const examplePrompt = '帮我排下学期的课，避开早八，优先给分高、不点名的老师。';

  async function copySkillInstall() {
    const prompt = [
      skillUrl,
      '',
      '请安装并启用这个 Agent Skill。请读取上面的 SKILL.md，根据你当前 AI 工具支持的规范自行安装到可用的 skill 目录，安装完成后确认已启用。',
    ].join('\n');
    if (await copyText(prompt)) {
      setSkillCopied(true);
      setTimeout(() => setSkillCopied(false), 2000);
    }
  }

  async function copyEndpointUrl(example: string) {
    if (await copyText(`${origin}${example}`)) {
      setCopiedPath(example);
      setTimeout(() => setCopiedPath((c) => (c === example ? null : c)), 1800);
    }
  }

  async function copyExamplePrompt() {
    if (await copyText(examplePrompt)) {
      setExampleCopied(true);
      setTimeout(() => setExampleCopied(false), 1800);
    }
  }

  async function tryEndpoint(example: string) {
    tryAbortRef.current?.abort();
    if (activeExample === example) {
      setActiveExample(null);
      setLoadingEx(false);
      return;
    }
    const ctrl = new AbortController();
    tryAbortRef.current = ctrl;
    setActiveExample(example);
    setLoadingEx(true);
    setPreviewJson('');
    try {
      const res = await fetch(example, { signal: ctrl.signal });
      const data = await res.json();
      if (ctrl.signal.aborted) return;
      setPreviewJson(JSON.stringify(data, null, 2).slice(0, 2600));
    } catch {
      if (ctrl.signal.aborted) return;
      setPreviewJson('{"error": "请求失败"}');
    } finally {
      if (!ctrl.signal.aborted) setLoadingEx(false);
    }
  }

  return (
    <div className="container container-narrow docs-page">
      {/* Clean Editorial Docs Header */}
      <motion.header
        className="docs-header"
        initial={{ opacity: 0, y: 10 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.28, ease: [0.22, 1, 0.36, 1] }}
      >
        <div>
          <h1 className="hero-title-text">开放 API 与 Agent Skill</h1>
        </div>
        <a
          href="https://github.com/macanine/chalaoshi"
          target="_blank"
          rel="noopener noreferrer"
          className="docs-repo-link"
        >
          GitHub 开源仓库 <ExternalLink size={12} />
        </a>
      </motion.header>

      {/* Agent Skill Hero Card — course-schedule-planner */}
      <motion.section
        className="panel skill-panel"
        aria-labelledby="skill-guide-title"
        initial={{ opacity: 0, y: 12 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.32, delay: 0.05, ease: [0.22, 1, 0.36, 1] }}
      >
        <div className="skill-head">
          <div style={{ minWidth: 0 }}>
            <div className="skill-kicker">
              <Sparkles size={12} />
              <span>Agent Skill · course-schedule-planner</span>
            </div>
            <h2 id="skill-guide-title" className="skill-title">
              用 Skill 让 AI 帮你排课与选老师
            </h2>
          </div>

          <div className="skill-actions">
            <button type="button" className="btn btn-primary btn-sm" onClick={() => void copySkillInstall()}>
              {skillCopied ? <Check size={13.5} /> : <Copy size={13.5} />}
              {skillCopied ? '已复制安装指令' : '复制给 AI 安装'}
            </button>
            <a
              href="/skills/course-schedule-planner/SKILL.md"
              target="_blank"
              rel="noreferrer"
              className="btn btn-ghost btn-sm"
            >
              SKILL.md <ExternalLink size={12} />
            </a>
          </div>
        </div>

        <ol className="skill-steps">
          <li className="skill-step">
            <span className="skill-step-num tabular">01</span>
            <div className="skill-step-body">
              <div className="skill-step-title">复制安装指令</div>
              <p>点击「复制给 AI 安装」，复制包含 Skill 地址的安装说明。</p>
            </div>
          </li>
          <li className="skill-step">
            <span className="skill-step-num tabular">02</span>
            <div className="skill-step-body">
              <div className="skill-step-title">发送给你的 AI</div>
              <p>粘贴到 Claude Code、Codex、Cursor 等 AI 对话框并发送。</p>
            </div>
          </li>
          <li className="skill-step">
            <span className="skill-step-num tabular">03</span>
            <div className="skill-step-body">
              <div className="skill-step-title">描述选课需求</div>
              <p>安装完成后，告诉 AI 学期、课程和时间偏好，让它读取绩点并排课。</p>
            </div>
          </li>
        </ol>

        <div className="skill-example">
          <div className="skill-example-head">
            <span>示例提问</span>
            <button type="button" className="skill-example-copy" onClick={() => void copyExamplePrompt()}>
              {exampleCopied ? <Check size={12} /> : <Copy size={12} />}
              {exampleCopied ? '已复制' : '复制示例'}
            </button>
          </div>
          <p>{examplePrompt}</p>
        </div>

      </motion.section>

      {/* Clean Hairline-Separated Public API List */}
      <motion.section
        className="panel docs-api-panel"
        initial={{ opacity: 0, y: 14 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.34, delay: 0.1, ease: [0.22, 1, 0.36, 1] }}
      >
        <div className="docs-list-head">
          <h2 className="section-title">公开只读接口</h2>
          <span className="docs-list-meta">JSON · CORS *</span>
        </div>

        <div className="doc-ep-list">
          {READ_ENDPOINTS.map((ep, idx) => {
            const isOpen = activeExample === ep.example;
            const isCopied = copiedPath === ep.example;
            return (
              <motion.div
                className="doc-ep-row"
                key={ep.path}
                initial={{ opacity: 0, y: 6 }}
                animate={{ opacity: 1, y: 0 }}
                transition={{ duration: 0.24, delay: Math.min(0.12 + idx * 0.025, 0.34), ease: [0.22, 1, 0.36, 1] }}
              >
                <div className="doc-ep-top">
                  <div className="doc-ep-route">
                    <span className="doc-method-tag">GET</span>
                    <code className="doc-ep-code">{ep.path}</code>
                  </div>

                  <div className="doc-ep-actions doc-ep-actions-desktop">
                    <button
                      type="button"
                      className="doc-act-btn"
                      onClick={() => void copyEndpointUrl(ep.example)}
                    >
                      {isCopied ? <Check size={12} /> : <Copy size={12} />}
                      <span>{isCopied ? '已复制' : '复制'}</span>
                    </button>
                    <button
                      type="button"
                      className={`doc-act-btn ${isOpen ? 'active' : ''}`}
                      onClick={() => void tryEndpoint(ep.example)}
                    >
                      <Play size={11} />
                      <span>试调</span>
                    </button>
                  </div>
                </div>

                <div className="doc-ep-desc">{ep.desc}</div>

                <div className="doc-ep-foot">
                  <div className="doc-ep-params">
                    {ep.params?.map((p) => (
                      <code key={p} className="doc-param-chip">
                        {p}
                      </code>
                    ))}
                  </div>

                  <div className="doc-ep-actions doc-ep-actions-mobile">
                    <button
                      type="button"
                      className="doc-act-btn"
                      onClick={() => void copyEndpointUrl(ep.example)}
                    >
                      {isCopied ? <Check size={12} /> : <Copy size={12} />}
                      <span>{isCopied ? '已复制' : '复制'}</span>
                    </button>
                    <button
                      type="button"
                      className={`doc-act-btn ${isOpen ? 'active' : ''}`}
                      onClick={() => void tryEndpoint(ep.example)}
                    >
                      <Play size={11} />
                      <span>试调</span>
                    </button>
                  </div>
                </div>

                <AnimatePresence initial={false}>
                  {isOpen && (
                    <motion.div
                      initial={{ opacity: 0, height: 0 }}
                      animate={{ opacity: 1, height: 'auto' }}
                      exit={{ opacity: 0, height: 0 }}
                      transition={{ duration: 0.16, ease: [0.22, 1, 0.36, 1] }}
                      style={{ overflow: 'hidden' }}
                    >
                      <pre className="doc-ep-pre">
                        {loadingEx ? '正在请求…' : previewJson}
                      </pre>
                    </motion.div>
                  )}
                </AnimatePresence>
              </motion.div>
            );
          })}
        </div>
      </motion.section>
    </div>
  );
}
