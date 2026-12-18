import assert from 'node:assert/strict';
import http from 'node:http';
import { once } from 'node:events';
import worker from './src/index.mjs';

const results = [];

function check(name, fn) {
  try {
    fn();
    results.push({ name, ok: true });
  } catch (err) {
    results.push({ name, ok: false, error: err.message });
  }
}

function startOrigin(handler) {
  const server = http.createServer(handler);
  return new Promise((resolve) => {
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address();
      resolve({ server, origin: `http://127.0.0.1:${port}` });
    });
  });
}

async function callWorker(request, env) {
  return worker.fetch(request, env);
}

async function run() {
  const hits = [];
  const quotaOrigin = await startOrigin((req, res) => {
    hits.push(`quota${req.url}`);
    res.writeHead(200, { 'content-type': 'text/html' });
    res.end('<html><title>今日访问额度已用完</title></html>');
  });
  const webOrigin = await startOrigin((req, res) => {
    hits.push(`web${req.url}`);
    res.writeHead(200, { 'content-type': 'text/html; charset=utf-8' });
    res.end(`<html>teacher page for ${req.url}</html>`);
  });
  const apiOrigin = await startOrigin((req, res) => {
    hits.push(`api${req.url}`);
    if (req.url.startsWith('/gpa')) {
      res.writeHead(200, { 'content-type': 'text/html' });
      res.end('<table><tr><td class="course_name">张三</td><td>3.9</td><td>20</td></tr></table>');
      return;
    }
    res.writeHead(200, { 'content-type': 'text/html' });
    res.end('<div id="comment-page"></div>');
  });
  const downOrigin = await startOrigin((req, res) => {
    hits.push(`down${req.url}`);
    res.writeHead(503, { 'content-type': 'text/plain' });
    res.end('unavailable');
  });

  const baseEnv = {
    ORIGIN_WEB: quotaOrigin.origin,
    ORIGIN_WEB_FALLBACKS: webOrigin.origin,
    ORIGIN_API: apiOrigin.origin,
    ORIGIN_API_FALLBACKS: downOrigin.origin,
    ORIGIN_TIMEOUT_MS: '3000',
  };

  // 1. /__health is public and lists origins.
  {
    const res = await callWorker(new Request('https://worker.test/__health'), baseEnv);
    const body = await res.json();
    check('health returns 200 without token', () => assert.equal(res.status, 200));
    check('health exposes origins', () => {
      assert.deepEqual(body.webOrigins, [quotaOrigin.origin, webOrigin.origin]);
      assert.deepEqual(body.apiOrigins, [apiOrigin.origin, downOrigin.origin]);
    });
  }

  // 2. Quota page on primary web origin falls back to secondary.
  {
    const res = await callWorker(new Request('https://worker.test/t/1902/'), baseEnv);
    const text = await res.text();
    check('quota page triggers fallback', () => assert.match(text, /teacher page for \/t\/1902\//));
    check('fallback response marks origin', () =>
      assert.equal(res.headers.get('x-upstream-origin'), webOrigin.origin));
    check('fallback records two attempts', () => assert.equal(res.headers.get('x-upstream-attempts'), '2'));
  }

  // 3. API routes go to API origins.
  {
    const res = await callWorker(
      new Request('https://worker.test/gpa?course=Python'),
      baseEnv,
    );
    const text = await res.text();
    check('gpa routed to api origin', () => assert.match(text, /course_name/));
    check('api response served by api origin', () =>
      assert.equal(res.headers.get('x-upstream-origin'), apiOrigin.origin));
  }

  // 4. Token is enforced when configured.
  {
    const env = { ...baseEnv, PROXY_TOKEN: 's3cret' };
    const missing = await callWorker(new Request('https://worker.test/t/1902/'), env);
    const wrong = await callWorker(
      new Request('https://worker.test/t/1902/', { headers: { 'x-upstream-token': 'nope' } }),
      env,
    );
    const ok = await callWorker(
      new Request('https://worker.test/t/1902/', { headers: { 'x-upstream-token': 's3cret' } }),
      env,
    );
    check('missing token rejected', () => assert.equal(missing.status, 401));
    check('wrong token rejected', () => assert.equal(wrong.status, 401));
    check('correct token accepted', () => assert.equal(ok.status, 200));
  }

  // 5. Token never leaks upstream, cookies never forwarded.
  {
    let receivedToken = null;
    let receivedCookie = null;
    const echo = await startOrigin((req, res) => {
      receivedToken = req.headers['x-upstream-token'] ?? null;
      receivedCookie = req.headers.cookie ?? null;
      res.writeHead(200, { 'content-type': 'text/html', 'set-cookie': 'a=b' });
      res.end('<html>echo</html>');
    });
    const env = { ...baseEnv, ORIGIN_WEB: echo.origin, PROXY_TOKEN: 's3cret' };
    const res = await callWorker(
      new Request('https://worker.test/t/1/', {
        headers: { 'x-upstream-token': 's3cret', cookie: 'session=abc' },
      }),
      env,
    );
    check('token stripped before upstream', () => assert.equal(receivedToken, null));
    check('cookie stripped before upstream', () => assert.equal(receivedCookie, null));
    check('set-cookie stripped from response', () => assert.equal(res.headers.get('set-cookie'), null));
    echo.server.close();
  }

  // 6. Write methods are refused.
  {
    const res = await callWorker(
      new Request('https://worker.test/t/1902/', { method: 'POST' }),
      baseEnv,
    );
    check('POST rejected', () => assert.equal(res.status, 405));
  }

  // 7. 404 passes through (no fallback) unless explicitly enabled.
  {
    const notFound = await startOrigin((req, res) => {
      res.writeHead(404, { 'content-type': 'text/html' });
      res.end('<html>404</html>');
    });
    const env = { ...baseEnv, ORIGIN_WEB: notFound.origin };
    const plain = await callWorker(new Request('https://worker.test/t/999999/'), env);
    const withFallback = await callWorker(
      new Request('https://worker.test/t/999999/'),
      { ...env, FALLBACK_ON_404: 'true' },
    );
    check('404 passed through by default', () => assert.equal(plain.status, 404));
    check('404 can fall back when enabled', () => assert.equal(withFallback.status, 200));
    notFound.server.close();
  }

  // 8. All origins down returns 502 with attempts.
  {
    const res = await callWorker(new Request('https://worker.test/t/1902/'), {
      ORIGIN_WEB: downOrigin.origin,
      ORIGIN_WEB_FALLBACKS: downOrigin.origin,
    });
    const body = await res.json();
    check('all origins failed returns 502', () => assert.equal(res.status, 502));
    check('failure payload lists attempts', () => assert.equal(body.error, 'all_origins_failed'));
  }

  // 9. Origin timeout falls back.
  {
    const slow = await startOrigin((req, res) => {
      setTimeout(() => {
        res.writeHead(200, { 'content-type': 'text/html' });
        res.end('<html>slow</html>');
      }, 1500);
    });
    const env = {
      ORIGIN_WEB: slow.origin,
      ORIGIN_WEB_FALLBACKS: webOrigin.origin,
      ORIGIN_TIMEOUT_MS: '200',
    };
    const res = await callWorker(new Request('https://worker.test/t/1902/'), env);
    const text = await res.text();
    check('timeout falls back to healthy origin', () => assert.match(text, /teacher page/));
    slow.server.close();
  }

  for (const origin of [quotaOrigin, webOrigin, apiOrigin, downOrigin]) {
    origin.server.close();
    await once(origin.server, 'close');
  }

  const failed = results.filter((r) => !r.ok);
  for (const r of results) {
    console.log(`${r.ok ? 'PASS' : 'FAIL'} ${r.name}${r.ok ? '' : ` -> ${r.error}`}`);
  }
  console.log(`SUMMARY ${results.length - failed.length}/${results.length} passed`);
  if (failed.length) process.exit(1);
}

run().catch((err) => {
  console.error(err);
  process.exit(1);
});
