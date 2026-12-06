import { spawn, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const WEB_DIR = path.resolve(__dirname, '../..');
const REPO_ROOT = path.resolve(WEB_DIR, '..');
const PORT = Number(process.env.E2E_PORT || 4173);

const E2E_UPSTREAM_NODES = [
  'vless://11111111-1111-1111-1111-111111111111@hk.e2e.example:443?encryption=none&security=tls&sni=hk.e2e.example#HK-VIP-01',
  'trojan://password123@us.e2e.example:443?sni=us.e2e.example#US-Pro-01',
  `ss://${Buffer.from('aes-256-gcm:password').toString('base64')}@jp.e2e.example:8388#${encodeURIComponent('JP-Trial-官网')}`,
  'vless://22222222-2222-2222-2222-222222222222@sg.e2e.example:443?encryption=none&security=tls&sni=sg.e2e.example#SG-Speed-01',
].join('\n');

function hasRealFrontendDist() {
  const indexPath = path.join(WEB_DIR, 'dist', 'index.html');
  const assetsDir = path.join(WEB_DIR, 'dist', 'assets');
  if (!fs.existsSync(indexPath) || !fs.existsSync(assetsDir)) {
    return false;
  }
  const html = fs.readFileSync(indexPath, 'utf8');
  return !html.includes('MiHub WebUI Placeholder');
}

function resolveMasterBinary() {
  const envBin = process.env.MIHUB_E2E_BIN;
  if (envBin) {
    const p = path.isAbsolute(envBin) ? envBin : path.resolve(REPO_ROOT, envBin);
    if (fs.existsSync(p)) return p;
    const cwdPath = path.resolve(process.cwd(), envBin);
    if (fs.existsSync(cwdPath)) return cwdPath;
  }
  const ext = process.platform === 'win32' ? '.exe' : '';
  const defaultBin = path.join(REPO_ROOT, 'bin', `mihub-master${ext}`);
  if (!fs.existsSync(defaultBin)) {
    const buildArgs = ['run', './scripts/build.go', '-target', 'master', '-out-dir', 'bin'];
    if (hasRealFrontendDist()) {
      buildArgs.push('-skip-frontend');
    }
    const res = spawnSync('go', buildArgs, { cwd: REPO_ROOT, stdio: 'inherit' });
    if (res.status !== 0 || !fs.existsSync(defaultBin)) {
      throw new Error(`Failed to locate or build mihub-master binary at ${defaultBin}`);
    }
  }
  return defaultBin;
}

function getFreePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.unref();
    srv.on('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      const port = typeof addr === 'object' && addr ? addr.port : 0;
      srv.close(() => resolve(port));
    });
  });
}

function startUpstreamMockServer() {
  const srv = http.createServer((req, res) => {
    res.writeHead(200, {
      'Content-Type': 'text/plain; charset=utf-8',
      'Subscription-Userinfo': 'upload=1073741824; download=2147483648; total=107374182400; expire=4102444800',
    });
    res.end(Buffer.from(E2E_UPSTREAM_NODES, 'utf8').toString('base64'));
  });
  return new Promise((resolve, reject) => {
    srv.on('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      const port = typeof addr === 'object' && addr ? addr.port : 0;
      resolve({ server: srv, url: `http://127.0.0.1:${port}/sub` });
    });
  });
}

async function waitForHealth(baseUrl, child) {
  const deadline = Date.now() + 20_000;
  while (Date.now() < deadline) {
    if (child.exitCode !== null) {
      throw new Error(`mihub-master exited early with code ${child.exitCode}`);
    }
    try {
      const resp = await fetch(`${baseUrl}/api/public/config`);
      if (resp.ok) return;
    } catch {
      // retry until ready
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`Timed out waiting for mihub-master at ${baseUrl}`);
}

async function seedInitialSettings(baseUrl) {
  const loginRes = await fetch(`${baseUrl}/api/login`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Origin: baseUrl,
    },
    body: JSON.stringify({ password: 'e2e-admin-password' }),
  });
  if (!loginRes.ok) {
    throw new Error(`E2E seed login failed: ${loginRes.status} ${await loginRes.text()}`);
  }
  const setCookie =
    typeof loginRes.headers.getSetCookie === 'function'
      ? loginRes.headers.getSetCookie()[0] || ''
      : loginRes.headers.get('set-cookie') || '';
  const sessionCookie = setCookie.split(';')[0];
  if (!sessionCookie) {
    throw new Error('E2E seed login returned no session cookie');
  }

  const settingsRes = await fetch(`${baseUrl}/api/settings`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Origin: baseUrl,
      Cookie: sessionCookie,
    },
    body: JSON.stringify({
      myToken: 'e2e-default-token',
      profileToken: 'sub',
      fileName: 'MiHub-E2E',
      enablePublicPage: true,
      allowBrowserSub: true,
      enableAccessLog: false,
      enableTrafficNode: false,
    }),
  });
  if (!settingsRes.ok) {
    throw new Error(`E2E seed settings failed: ${settingsRes.status} ${await settingsRes.text()}`);
  }
}

const masterBin = resolveMasterBinary();
let upstreamMock = null;
let masterState = null;

async function stopMaster() {
  const cur = masterState;
  masterState = null;
  if (!cur) return;
  const { child, dataDir } = cur;
  if (child && child.exitCode === null) {
    await new Promise((resolve) => {
      const timer = setTimeout(() => {
        try {
          child.kill('SIGKILL');
        } catch {
          // ignore
        }
        resolve();
      }, 4000);
      child.once('exit', () => {
        clearTimeout(timer);
        resolve();
      });
      try {
        child.kill('SIGTERM');
      } catch {
        clearTimeout(timer);
        resolve();
      }
    });
  }
  if (dataDir) {
    fs.rmSync(dataDir, { recursive: true, force: true });
  }
}

async function startFreshMaster() {
  await stopMaster();
  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'mihub-e2e-'));
  const port = await getFreePort();
  const listenAddr = `127.0.0.1:${port}`;
  const baseUrl = `http://${listenAddr}`;

  const child = spawn(
    masterBin,
    [
      `--listen=${listenAddr}`,
      `--data-dir=${dataDir}`,
      '--allow-private-fetch',
      '--auth-mode=cookie',
    ],
    {
      cwd: REPO_ROOT,
      stdio: ['ignore', 'pipe', 'pipe'],
      env: {
        ...process.env,
        ADMIN_PASSWORD: 'e2e-admin-password',
        COOKIE_SECRET: 'e2e-cookie-secret-key',
        DISABLE_LOGIN_TURNSTILE: 'true',
        DISABLE_LOGIN_2FA: 'true',
        CORS_ORIGINS: `http://127.0.0.1:${PORT},http://localhost:${PORT},${baseUrl}`,
      },
    },
  );
  child.stderr.on('data', (chunk) => {
    if (process.env.E2E_DEBUG === '1') process.stderr.write(chunk);
  });
  child.stdout.on('data', (chunk) => {
    if (process.env.E2E_DEBUG === '1') process.stdout.write(chunk);
  });

  masterState = { child, dataDir, baseUrl };
  await waitForHealth(baseUrl, child);
  await seedInitialSettings(baseUrl);
}

function readNodeBody(req) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    req.on('data', (chunk) => chunks.push(chunk));
    req.on('end', () => resolve(Buffer.concat(chunks)));
    req.on('error', reject);
  });
}

upstreamMock = await startUpstreamMockServer();
await startFreshMaster();

const server = http.createServer(async (req, res) => {
  try {
    const fullUrl = new URL(req.url || '/', `http://127.0.0.1:${PORT}`);
    if (req.method === 'POST' && fullUrl.pathname === '/__e2e__/reset') {
      await startFreshMaster();
      res.writeHead(200, { 'Content-Type': 'application/json; charset=utf-8' });
      res.end(JSON.stringify({ ok: true, upstreamUrl: upstreamMock.url }));
      return;
    }
    if (req.method === 'GET' && fullUrl.pathname === '/__e2e__/upstream-url') {
      res.writeHead(200, { 'Content-Type': 'application/json; charset=utf-8' });
      res.end(JSON.stringify({ url: upstreamMock.url }));
      return;
    }

    if (!masterState) {
      res.writeHead(503, { 'Content-Type': 'text/plain; charset=utf-8' });
      res.end('Master server not running');
      return;
    }

    const targetUrl = new URL(`${masterState.baseUrl}${fullUrl.pathname}${fullUrl.search}`);
    const reqHeaders = {};
    for (const [k, v] of Object.entries(req.headers)) {
      const lk = k.toLowerCase();
      if (v === undefined || lk === 'host' || lk === 'connection') continue;
      reqHeaders[k] = v;
    }
    reqHeaders.host = targetUrl.host;
    reqHeaders.connection = 'close';

    const method = (req.method || 'GET').toUpperCase();
    const body = method === 'GET' || method === 'HEAD' ? undefined : await readNodeBody(req);
    if (body !== undefined) {
      reqHeaders['content-length'] = String(body.length);
    }

    await new Promise((resolve, reject) => {
      const proxyReq = http.request(
        {
          protocol: targetUrl.protocol,
          hostname: targetUrl.hostname,
          port: targetUrl.port,
          path: `${targetUrl.pathname}${targetUrl.search}`,
          method,
          headers: reqHeaders,
        },
        (upstreamRes) => {
          const outHeaders = {};
          for (const [key, value] of Object.entries(upstreamRes.headers)) {
            const lk = key.toLowerCase();
            if (value === undefined || lk === 'connection' || lk === 'transfer-encoding') continue;
            outHeaders[key] = value;
          }
          res.writeHead(upstreamRes.statusCode || 502, outHeaders);
          upstreamRes.pipe(res);
          upstreamRes.on('end', resolve);
          upstreamRes.on('error', reject);
        },
      );
      proxyReq.on('error', reject);
      if (body && body.length > 0) {
        proxyReq.write(body);
      }
      proxyReq.end();
    });
  } catch (error) {
    console.error('[E2E Server] Error:', error);
    if (!res.headersSent) {
      res.writeHead(500, { 'Content-Type': 'text/plain; charset=utf-8' });
    }
    res.end(error?.stack || String(error));
  }
});

let shuttingDown = false;
async function cleanupAndExit(code = 0) {
  if (shuttingDown) return;
  shuttingDown = true;
  try {
    server.close();
    if (upstreamMock?.server) upstreamMock.server.close();
    await stopMaster();
  } finally {
    process.exit(code);
  }
}

process.on('SIGINT', () => cleanupAndExit(0));
process.on('SIGTERM', () => cleanupAndExit(0));
process.on('exit', () => {
  if (masterState?.child && masterState.child.exitCode === null) {
    try {
      masterState.child.kill('SIGKILL');
    } catch {
      // ignore
    }
  }
  if (masterState?.dataDir) {
    try {
      fs.rmSync(masterState.dataDir, { recursive: true, force: true });
    } catch {
      // ignore
    }
  }
});

server.listen(PORT, '127.0.0.1', () => {
  console.log(`[E2E Server] Proxying http://127.0.0.1:${PORT} -> Go Master (${masterBin})`);
});
