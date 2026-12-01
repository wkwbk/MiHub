import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const ROOT_DIR = path.resolve(__dirname, '..');
const DIST_DIR = path.join(ROOT_DIR, 'dist');
const EMBED_DIR = path.join(ROOT_DIR, 'internal', 'webui', 'dist');
const PLACEHOLDER_PATH = path.join(EMBED_DIR, 'index.html');

const DEFAULT_PLACEHOLDER_HTML = `<!doctype html>
<html lang="zh-CN">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <title>MiSub</title>
  </head>
  <body>
    <div id="app">MiSub WebUI Placeholder (run pnpm build & sync dist before release)</div>
  </body>
</html>
`;

function parseArgs(argv) {
  const pkg = JSON.parse(fs.readFileSync(path.join(ROOT_DIR, 'package.json'), 'utf8'));
  const opts = {
    target: 'master',
    os: '',
    arch: '',
    outDir: 'build',
    version: pkg.version || 'dev',
    skipFrontend: false,
  };
  for (const arg of argv) {
    if (arg.startsWith('--target=')) opts.target = arg.slice('--target='.length).trim();
    else if (arg.startsWith('--os=')) opts.os = arg.slice('--os='.length).trim();
    else if (arg.startsWith('--arch=')) opts.arch = arg.slice('--arch='.length).trim();
    else if (arg.startsWith('--out-dir=')) opts.outDir = arg.slice('--out-dir='.length).trim();
    else if (arg.startsWith('--version=')) opts.version = arg.slice('--version='.length).trim();
    else if (arg === '--skip-frontend') opts.skipFrontend = true;
  }
  if (opts.target !== 'master' && opts.target !== 'all') {
    throw new Error(`Invalid --target=${opts.target} (expected master or all)`);
  }
  return opts;
}

function runCommand(cmd, args, envExtra = {}) {
  const isWin = process.platform === 'win32';
  const result = spawnSync(cmd, args, {
    cwd: ROOT_DIR,
    stdio: 'inherit',
    shell: isWin && cmd === 'pnpm',
    env: { ...process.env, ...envExtra },
  });
  if (result.error) {
    throw result.error;
  }
  if (result.status !== 0) {
    throw new Error(`Command failed (${result.status}): ${cmd} ${args.join(' ')}`);
  }
}

function emptyDirectory(dirPath) {
  if (!fs.existsSync(dirPath)) {
    fs.mkdirSync(dirPath, { recursive: true });
    return;
  }
  for (const entry of fs.readdirSync(dirPath)) {
    fs.rmSync(path.join(dirPath, entry), { recursive: true, force: true });
  }
}

function copyDirectory(srcDir, dstDir) {
  fs.mkdirSync(dstDir, { recursive: true });
  for (const entry of fs.readdirSync(srcDir, { withFileTypes: true })) {
    const srcPath = path.join(srcDir, entry.name);
    const dstPath = path.join(dstDir, entry.name);
    if (entry.isDirectory()) {
      copyDirectory(srcPath, dstPath);
    } else {
      fs.copyFileSync(srcPath, dstPath);
    }
  }
}

function resolveBinaryName(baseName, targetOS, targetArch, hasExplicitPlatform) {
  const effectiveOS = targetOS || (process.platform === 'win32' ? 'windows' : process.platform);
  const ext = effectiveOS === 'windows' ? '.exe' : '';
  if (!hasExplicitPlatform) {
    return `${baseName}${ext}`;
  }
  const resolvedArch = targetArch || (process.arch === 'x64' ? 'amd64' : process.arch);
  return `${baseName}-${effectiveOS}-${resolvedArch}${ext}`;
}

function main() {
  const opts = parseArgs(process.argv.slice(2));
  const outDir = path.resolve(ROOT_DIR, opts.outDir);
  fs.mkdirSync(outDir, { recursive: true });

  const originalPlaceholder = fs.existsSync(PLACEHOLDER_PATH)
    ? fs.readFileSync(PLACEHOLDER_PATH)
    : Buffer.from(DEFAULT_PLACEHOLDER_HTML, 'utf8');

  const restorePlaceholder = () => {
    emptyDirectory(EMBED_DIR);
    fs.writeFileSync(PLACEHOLDER_PATH, originalPlaceholder);
  };

  try {
    if (!opts.skipFrontend) {
      console.log('[fullstack] Building Vite frontend bundle...');
      runCommand('pnpm', ['build']);
    }
    if (!fs.existsSync(path.join(DIST_DIR, 'index.html'))) {
      throw new Error(`Missing frontend build at ${DIST_DIR} (run pnpm build first)`);
    }

    console.log('[fullstack] Syncing dist/ -> internal/webui/dist/ ...');
    emptyDirectory(EMBED_DIR);
    copyDirectory(DIST_DIR, EMBED_DIR);

    const hasExplicitPlatform = Boolean(opts.os || opts.arch);
    const goEnv = { CGO_ENABLED: '0' };
    if (opts.os) goEnv.GOOS = opts.os;
    if (opts.arch) goEnv.GOARCH = opts.arch;

    const buildOne = (pkg, baseName, versionSym) => {
      const binName = resolveBinaryName(baseName, opts.os, opts.arch, hasExplicitPlatform);
      const outPath = path.join(outDir, binName);
      const ldflags = `-s -w -X ${versionSym}=${opts.version}`;
      console.log(`[fullstack] Building ${pkg} -> ${path.relative(ROOT_DIR, outPath)}`);
      runCommand('go', ['build', '-trimpath', `-ldflags=${ldflags}`, '-o', outPath, pkg], goEnv);
      const stat = fs.statSync(outPath);
      console.log(`[fullstack] Built ${binName}: ${stat.size} bytes (${(stat.size / (1024 * 1024)).toFixed(2)} MiB)`);
    };

    buildOne('./cmd/master', 'misub-master', 'main.masterVersion');
    if (opts.target === 'all') {
      buildOne('./cmd/worker', 'misub-worker', 'main.workerVersion');
    }
  } finally {
    restorePlaceholder();
    console.log('[fullstack] Restored internal/webui/dist/index.html placeholder.');
  }
}

main();
